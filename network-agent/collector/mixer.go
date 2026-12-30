package collector

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"time"
)

// The DM3 OSC specification only authorizes sscurrent_ex for these scene reads.
// Do not derive audio, mute, or routing state from a scene identifier.
type mixer struct {
	base
	src  Source
	read func(context.Context, string, string) (int, bool)
}

func newMixer(s Source) *mixer {
	return &mixer{base{map[string]string{"scene_a": "index", "scene_b": "index"}}, s, readScene}
}

func (m *mixer) Poll(ctx context.Context) Reading {
	if !m.src.Verified || ctx.Err() != nil {
		return failure("unknown")
	}
	if validateDevice(m.src) != nil {
		return failure("invalid")
	}
	r := Reading{Status: "valid", Values: map[string]any{}}
	for _, name := range []string{"scene_a", "scene_b"} {
		if v, ok := m.read(ctx, m.src.Target, name); ok {
			r.Values[name] = v
		}
	}
	if len(r.Values) == 0 {
		return failure("unavailable")
	}
	return r
}

func oscString(s string) []byte {
	data := make([]byte, (len(s)+4)&^3)
	copy(data, s)
	return data
}
func sceneRequest(name string) []byte {
	if name != "scene_a" && name != "scene_b" {
		return nil
	}
	p := append(oscString("/yosc:req/sscurrent_ex"), oscString(",s")...)
	return append(p, oscString(name)...)
}
func parseScene(packet []byte, name string) (int, bool) {
	if name != "scene_a" && name != "scene_b" {
		return 0, false
	}
	p, ok := bytes.CutPrefix(packet, oscString("/yosc:ok/sscurrent_ex"))
	if !ok {
		return 0, false
	}
	tail, extra := bytes.CutPrefix(p, oscString(",sis"))
	if !extra {
		tail, ok = bytes.CutPrefix(p, oscString(",si"))
		if !ok {
			return 0, false
		}
	}
	tail, ok = bytes.CutPrefix(tail, oscString(name))
	if !ok || len(tail) < 4 {
		return 0, false
	}
	value := binary.BigEndian.Uint32(tail)
	rest := tail[4:]
	if extra {
		end := bytes.IndexByte(rest, 0)
		if end < 0 || !bytes.Equal(rest, oscString(string(rest[:end]))) {
			return 0, false
		}
	} else if len(rest) != 0 {
		return 0, false
	}
	if value > 99 {
		return 0, false
	}
	return int(value), true
}

func readScene(ctx context.Context, ip, name string) (int, bool) {
	packet := sceneRequest(name)
	if packet == nil || !deviceIP(ip) {
		return 0, false
	}
	child, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
	defer cancel()
	var dial net.Dialer
	conn, err := dial.DialContext(child, "udp4", net.JoinHostPort(ip, "49900"))
	if err != nil {
		return 0, false
	}
	defer conn.Close()
	deadline, _ := child.Deadline()
	if conn.SetDeadline(deadline) != nil || child.Err() != nil {
		return 0, false
	}
	stop := context.AfterFunc(child, func() { conn.Close() })
	defer stop()
	if _, err = conn.Write(packet); err != nil {
		return 0, false
	}
	var data [1025]byte
	n, err := conn.Read(data[:])
	if err != nil || n >= len(data) {
		return 0, false
	}
	return parseScene(data[:n], name)
}
