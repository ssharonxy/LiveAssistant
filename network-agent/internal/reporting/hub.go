package reporting

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/liveassistant/network-agent/internal/fleet"
)

func handler(reg *fleet.Registry) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != path || r.URL.RawQuery != "" {
			w.WriteHeader(404)
			return
		}
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.VerifiedChains[0]) == 0 {
			w.WriteHeader(403)
			return
		}
		leaf := r.TLS.VerifiedChains[0][0]
		if len(leaf.DNSNames) != 1 || !time.Now().Before(leaf.NotAfter) {
			w.WriteHeader(403)
			return
		}
		var v fleet.Report
		if decode(http.MaxBytesReader(w, r.Body, limit), &v) != nil {
			w.WriteHeader(400)
			return
		}
		if v.Until.After(leaf.NotAfter) {
			v.Until = leaf.NotAfter
		}
		switch reg.Accept(leaf.DNSNames[0], v) {
		case nil:
			w.WriteHeader(204)
		case fleet.ErrInvalid:
			w.WriteHeader(400)
		case fleet.ErrStale:
			w.WriteHeader(409)
		default:
			w.WriteHeader(403)
		}
	})
}

type Hub struct {
	*http.Server
	Registry *fleet.Registry
}

func NewHub(file string, check func(string) error) (*Hub, error) {
	var c HubConfig
	if err := load(file, &c, check); err != nil {
		return nil, err
	}
	if !endpoint(c.Listen) {
		return nil, errors.New("invalid hub listener")
	}
	reg, err := fleet.New(c.Grants, time.Now)
	if err != nil {
		return nil, err
	}
	cfg, err := c.config(check, true)
	if err != nil {
		return nil, err
	}
	h := &http.Server{Addr: c.Listen, Handler: handler(reg), TLSConfig: cfg, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192}
	return &Hub{h, reg}, nil
}

func (h *Hub) Serve(l net.Listener) error { return h.Server.Serve(tls.NewListener(l, h.TLSConfig)) }
