package reporting

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/liveassistant/network-agent/internal/fleet"
)

// Exercise the real TLS endpoints without opening a socket on the test host.
type pipes struct {
	next chan net.Conn
	done chan struct{}
}

func (p *pipes) Accept() (net.Conn, error) {
	select {
	case c := <-p.next:
		return c, nil
	case <-p.done:
		return nil, net.ErrClosed
	}
}

func (p *pipes) Close() error { close(p.done); return nil }

func (p *pipes) Addr() net.Addr { return &net.TCPAddr{} }

func (p *pipes) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	a, b := net.Pipe()
	select {
	case p.next <- a:
		return b, nil
	case <-ctx.Done():
		a.Close()
		b.Close()
		return nil, ctx.Err()
	}
}

func TestMutualTLS(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	cfg := func(name string, v any) string {
		buf, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return write(name, buf)
	}
	now := time.Now().UTC()
	until := now.Add(time.Hour)
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: now.Add(-time.Minute), NotAfter: until}
	issue := func(name string, c *x509.Certificate, k ed25519.PublicKey) string {
		b, e := x509.CreateCertificate(rand.Reader, c, ca, k, key)
		if e != nil {
			t.Fatal(e)
		}
		return write(name+".pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b}))
	}
	root := issue("root", ca, pub)
	creds := func(n int64, name string) Credentials {
		p, k, e := ed25519.GenerateKey(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		leaf := &x509.Certificate{SerialNumber: big.NewInt(n), NotBefore: ca.NotBefore, NotAfter: until, DNSNames: []string{name}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
		der, e := x509.MarshalPKCS8PrivateKey(k)
		if e != nil {
			t.Fatal(e)
		}
		return Credentials{root, issue(name, leaf, p), write(name+".key", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))}
	}
	check := func(string) error { return nil }
	g := fleet.Grant{Identity: fleet.Identity{ID: "a", Session: "S1", Trial: "T1", Graph: "g"}, DNS: "a.field", Until: until, Sources: []string{"cam"}}
	addr := "127.0.0.1:17900"
	hub, e := NewHub(cfg("hub.json", HubConfig{creds(2, "hub"), addr, []fleet.Grant{g}}), check)
	if e != nil {
		t.Fatal(e)
	}
	p := &pipes{make(chan net.Conn), make(chan struct{})}
	go hub.Serve(p)
	defer hub.Close()
	v := fleet.Report{Identity: g.Identity, Mode: "LIVE", Purpose: "field", Phase: "running", Until: until, Sent: now, Heartbeat: now, Sources: []fleet.Observation{{ID: "cam", Kind: "bmd_camera", Point: "V1", Boundary: "input", Interval: 1, Observed: now, Status: "valid", Verified: true}}}
	for i, name := range []string{"other.field", "a.field"} {
		node, err := NewReporter(cfg("node.json", NodeConfig{creds(int64(i+3), name), addr}), check)
		if err != nil {
			t.Fatal(err)
		}
		tr := node.client.Transport.(*http.Transport)
		tr.DialContext = p.dial
		err = node.send(t.Context(), v)
		node.client.CloseIdleConnections()
		if (i == 1) != (err == nil) {
			t.Fatalf("peer %s: %v", name, err)
		}
	}
	if len(hub.Registry.Statuses()) != 1 {
		t.Fatal("missing status")
	}
	for _, route := range []string{path, "/api/v1/agents", "/api/v1/diagnoses"} {
		w := httptest.NewRecorder()
		hub.Handler.ServeHTTP(w, httptest.NewRequest("POST", route, nil))
		if w.Code != 403 && w.Code != 404 {
			t.Fatal(route, w.Code)
		}
	}
}
