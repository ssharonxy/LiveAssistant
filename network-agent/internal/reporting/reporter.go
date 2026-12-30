package reporting

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/liveassistant/network-agent/collector"
	"github.com/liveassistant/network-agent/internal/fleet"
)

type Reporter struct {
	client *http.Client
	url    string
}

func NewReporter(file string, check func(string) error) (*Reporter, error) {
	var c NodeConfig
	if err := load(file, &c, check); err != nil {
		return nil, err
	}
	if !endpoint(c.Hub) {
		return nil, errors.New("invalid hub endpoint")
	}
	cfg, err := c.config(check, false)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg, MaxResponseHeaderBytes: 8192, IdleConnTimeout: 15 * time.Second}, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Reporter{client, "https://" + c.Hub + path}, nil
}

func (p *Reporter) send(ctx context.Context, v fleet.Report) error {
	data, err := json.Marshal(v)
	if err != nil || len(data) > limit {
		return fleet.ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, "POST", p.url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 204 {
		return errors.New("hub rejected report: " + res.Status)
	}
	return nil
}

func (p *Reporter) Run(ctx context.Context, source interface{ Status() collector.Status }, warn func(error)) {
	defer p.client.CloseIdleConnections()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var last time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s := source.Status()
			if s.Phase != "running" && s.Phase != "degraded" {
				continue
			}
			if err := p.send(ctx, fleet.Project(s, time.Now().UTC())); err != nil && ctx.Err() == nil && time.Since(last) > 30*time.Second {
				warn(err)
				last = time.Now()
			}
		}
	}
}
