// Package reporting gives the field registry a separate mTLS listener.
package reporting

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"

	"github.com/liveassistant/network-agent/internal/fleet"
)

const path = "/v1/field/status"
const limit = 256 << 10

type Credentials struct {
	CA   string `json:"ca"`
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

type HubConfig struct {
	Credentials
	Listen string        `json:"listen"`
	Grants []fleet.Grant `json:"grants"`
}

type NodeConfig struct {
	Credentials
	Hub string `json:"hub"`
}

func decode(r io.Reader, out any) error {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("invalid reporting JSON")
	}
	return nil
}

func load(file string, v any, check func(string) error) error {
	if !filepath.IsAbs(file) || check(file) != nil {
		return errors.New("private absolute config path required")
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return errors.New("invalid config size")
	}
	return decode(bytes.NewReader(data), v)
}

func (c Credentials) config(check func(string) error, server bool) (*tls.Config, error) {
	for _, p := range []string{c.CA, c.Cert, c.Key} {
		if !filepath.IsAbs(p) || check(p) != nil {
			return nil, errors.New("use private absolute certificate paths")
		}
	}
	key, err := os.Stat(c.Key)
	if err != nil || !key.Mode().IsRegular() || key.Mode().Perm()&0077 != 0 {
		return nil, errors.New("use a private key file with owner-only permissions")
	}
	pair, err := tls.LoadX509KeyPair(c.Cert, c.Key)
	if err != nil {
		return nil, err
	}
	pem, err := os.ReadFile(c.CA)
	pool := x509.NewCertPool()
	if err != nil || !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("invalid reporting CA")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair}, RootCAs: pool}
	if server {
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
		cfg.ClientCAs = pool
	}
	return cfg, nil
}

func endpoint(addr string) bool {
	p, e := netip.ParseAddrPort(addr)
	return e == nil && p.Port() != 0 && p.Addr().Is4() && (p.Addr().IsPrivate() || p.Addr().IsLoopback())
}
