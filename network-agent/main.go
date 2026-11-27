package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/liveassistant/network-agent/api"
	"github.com/liveassistant/network-agent/network"
	"github.com/liveassistant/network-agent/storage"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:17890", "local listen address")
	staticDir := flag.String("static", "../frontend/src", "frontend static directory")
	settingsPath := flag.String("settings", "", "settings file path")
	interval := flag.Duration("poll-interval", 5*time.Second, "network snapshot polling interval")
	flag.Parse()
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
		logger.Error("create server", "error", err)
		os.Exit(1)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go watch(ctx, server, interfaces, routes, *interval, logger)
	logger.Info("network agent listening", "address", *addr, "static", staticPath, "settings", *settingsPath)
	if err := http.ListenAndServe(*addr, server.Handler()); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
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

func watch(ctx context.Context, server *api.Server, interfaces network.InterfaceManager, routes network.RouteManager, interval time.Duration, logger *slog.Logger) {
	manager := network.SnapshotManager{Interfaces: interfaces, Routes: routes, Selected: nil}
	var previous network.Snapshot
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	capture := func() {
		snap, err := manager.Capture(ctx)
		if err != nil {
			logger.Warn("network snapshot failed", "error", err)
			return
		}
		if previous.SnapshotID != "" {
			for _, event := range network.Diff(previous, snap) {
				server.Broadcast(event)
			}
		}
		previous = snap
		server.SetLast(snap)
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
