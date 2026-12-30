package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/liveassistant/network-agent/api"
	"github.com/liveassistant/network-agent/collector"
	"github.com/liveassistant/network-agent/internal/reporting"
	"github.com/liveassistant/network-agent/network"
	"github.com/liveassistant/network-agent/storage"
)

func main() {
	if err := run(); err != nil {
		slog.Error("agent stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	archive := flag.String("archives", "", "trusted read-only playback root")
	reviews := flag.String("reviews", "", "append-only review log, outside archives")
	lab := flag.String("lab", "", "optional local trial control profiles")
	config := flag.String("record", "", "local trial config; omit to run network UI only")
	duration := flag.Duration("duration", 0, "recording duration, zero until interrupted")
	headless := flag.Bool("headless", false, "disable local HTTP server while recording")
	addr := flag.String("addr", "127.0.0.1:17890", "local listen address")
	staticDir := flag.String("static", "../frontend/src", "frontend static directory")
	settingsPath := flag.String("settings", "", "settings file path")
	interval := flag.Duration("poll-interval", 5*time.Second, "network snapshot polling interval")
	hubFile := flag.String("hub-config", "", "private center mTLS configuration")
	reportFile := flag.String("report-config", "", "private headless field reporting configuration")
	flag.Parse()
	if *hubFile != "" && *headless || *reportFile != "" && !*headless {
		return errors.New("use -hub-config with the local UI or -report-config with -record and -headless")
	}
	ap, err := netip.ParseAddrPort(*addr)
	if err != nil || !ap.Addr().IsLoopback() {
		return errors.New("a loopback IP:port is required")
	}
	if *interval < time.Second || *duration < 0 || (*headless || *duration != 0) && *config == "" {
		return errors.New("invalid polling or recording options")
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	staticPath := resolveStaticPath(*staticDir)
	if *settingsPath == "" {
		home, _ := os.UserHomeDir()
		*settingsPath = filepath.Join(home, "Library", "Application Support", "LiveAssistant", "network-selection.json")
	}
	interfaces := network.SystemInterfaceManager{}
	routes := network.SystemRouteManager{Interfaces: interfaces}
	access := network.SocketManager{Interfaces: interfaces}
	static := http.FileServer(http.Dir(staticPath))
	server, err := api.NewServer(interfaces, routes, access, storage.Store{Path: *settingsPath}, static, logger)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *duration)
		defer cancel()
	}
	check := func(path string) error { return checkOutput(staticPath, collector.Config{Root: path}) }
	if *config != "" {
		cfg, err := collector.Load(*config)
		if err != nil {
			return err
		}
		if err := checkOutput(staticPath, cfg); err != nil {
			return err
		}
		server.Allowed = map[string]bool{}
		for _, target := range cfg.Allow {
			server.Allowed[target] = true
		}
		server.AuthorizedUntil = cfg.Expires
		server.Collector = collector.New(cfg, server.Selected)
		logger.Info("trial configured", "collector", cfg.ID, "trial", cfg.Trial, "mode", cfg.Mode)
	}
	if *headless {
		if *reportFile == "" {
			return server.Collector.Run(ctx)
		}
		st := server.Collector.Status()
		if st.Mode != "LIVE" || st.Purpose != "field" {
			return errors.New("reporting requires a LIVE field collector")
		}
		reporter, err := reporting.NewReporter(*reportFile, check)
		if err != nil {
			return err
		}
		child, cancel := context.WithCancel(ctx)
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			reporter.Run(child, server.Collector, func(e error) { logger.Warn("field reporting unavailable", "error", e) })
		}()
		err = server.Collector.Run(child)
		cancel()
		<-finished
		return err
	}

	activities := filepath.Join(filepath.Dir(*settingsPath), "activities.json")
	if settings := filepath.Clean(*settingsPath); settings == activities || settings == activities+".lock" || check(activities) != nil ||
		settings == server.IPAM.Path || settings == server.IPAM.Path+".lock" || check(server.IPAM.Path) != nil || check(*settingsPath) != nil {
		return errors.New("use a separate private directory for settings and IP planning")
	}
	for _, path := range []string{*archive, *reviews} {
		if path != "" && (!filepath.IsAbs(path) || check(path) != nil) {
			return errors.New("use private absolute archive and review paths")
		}
	}
	server.Workbench = api.NewWorkbench(*archive, *reviews)
	defer server.Workbench.Close()
	if *lab != "" {
		if *config != "" {
			return errors.New("use either -lab or -record")
		}
		if err = server.Workbench.Configure(*lab, server.Selected, check); err != nil {
			return err
		}
	}
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	done := make(chan error, 2)
	if *hubFile != "" {
		hub, e := reporting.NewHub(*hubFile, check)
		if e != nil {
			return e
		}
		inlet, e := net.Listen("tcp", hub.Addr)
		if e != nil {
			return e
		}
		defer inlet.Close()
		defer hub.Close()
		server.Remote = hub.Registry
		go func() { done <- hub.Serve(inlet) }()
		logger.Info("field status listener", "address", hub.Addr)
	}
	h := &http.Server{Handler: server.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}

	go func() { done <- h.Serve(listener) }()
	logger.Info("network agent listening", "address", listener.Addr())
	go watch(ctx, server, *interval, logger)
	var recorded chan error
	if server.Collector != nil {
		recorded = make(chan error, 1)
		go func() { recorded <- server.Collector.Run(ctx) }()
	}
	select {
	case <-ctx.Done():
	case err = <-recorded:
		recorded = nil
	case err = <-done:
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	}
	stop()
	shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err = errors.Join(err, h.Shutdown(shutdown))
	if recorded != nil {
		err = errors.Join(err, <-recorded)
	}
	return err
}

// Resolve existing ancestors too, since the trial directory does not exist yet.
func resolveDirectory(path string) (string, error) {
	full, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for parent := full; ; parent = filepath.Dir(parent) {
		real, err := filepath.EvalSymlinks(parent)
		if err == nil {
			tail, err := filepath.Rel(parent, full)
			return filepath.Join(real, tail), err
		}
		if !os.IsNotExist(err) || parent == filepath.Dir(parent) {
			return "", err
		}
	}
}

func checkOutput(static string, cfg collector.Config) error {
	web, err := resolveDirectory(static)
	if err != nil {
		return err
	}
	dest, err := resolveDirectory(filepath.Join(cfg.Root, cfg.Mode, cfg.Session, cfg.Trial, cfg.ID))
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(web, dest)
	if err != nil || filepath.IsLocal(rel) {
		return errors.New("record outside the frontend directory")
	}
	return nil
}

func resolveStaticPath(requested string) string {
	if _, err := os.Stat(requested); err == nil {
		return requested
	}
	for _, candidate := range []string{"frontend/src", "../frontend/src"} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return requested
}

func watch(ctx context.Context, server *api.Server, interval time.Duration, logger *slog.Logger) {
	manager := server.Snapshot
	var previous network.Snapshot
	var previousRev uint64
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	capture := func() {
		child, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		rev := server.Scope.Revision()
		snap, err := manager.Capture(child)
		if err != nil {
			logger.Warn("network snapshot failed", "error", err)
			return
		}
		if !server.Scope.Publish(rev, snap) {
			return
		}
		if previous.SnapshotID != "" && previousRev == rev {
			for _, event := range network.Diff(previous, snap) {
				server.Broadcast(event)
			}
		}
		previous = snap
		previousRev = rev
	}
	capture()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			capture()
		}
	}
}
