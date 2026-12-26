package collector

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/gorilla/websocket"
)

// OBS WebSocket v5. Only Identify and GetStreamStatus are sent.
type obs struct {
	base
	s            Source
	conn         *websocket.Conn
	sent         rate
	lastDuration int64
}

func newOBS(s Source) *obs {
	return &obs{s: s, base: base{map[string]string{"outputActive": "boolean", "outputReconnecting": "boolean", "outputBytes": "bytes", "outputCongestion": "ratio", "outputSkippedFrames": "frames", "outputTotalFrames": "frames", "outputDuration": "ms", "send_bps": "bps"}}}
}

func (o *obs) Close() {
	if o.conn != nil {
		o.conn.Close()
		o.conn = nil
	}
	o.sent = rate{}
}

func obsHash(s string) string {
	v := sha256.Sum256([]byte(s))
	return base64.StdEncoding.EncodeToString(v[:])
}

func (o *obs) connect(ctx context.Context, deadline time.Time) error {
	d := websocket.Dialer{HandshakeTimeout: 2 * time.Second}
	c, resp, e := d.DialContext(ctx, o.s.URL, http.Header{})
	if e != nil {
		if resp != nil {
			resp.Body.Close()
		}
		return e
	}
	o.conn = c
	c.SetReadLimit(64 << 10)
	c.SetReadDeadline(deadline)
	c.SetWriteDeadline(deadline)
	var hello struct {
		Op int
		D  struct {
			Authentication *struct{ Challenge, Salt string }
		}
	}
	if c.ReadJSON(&hello) != nil || hello.Op != 0 {
		return errors.New("missing hello")
	}
	identify := map[string]any{"rpcVersion": 1, "eventSubscriptions": 0}
	if auth := hello.D.Authentication; auth != nil {
		pw := os.Getenv(o.s.PasswordEnv)
		if pw == "" || auth.Challenge == "" || auth.Salt == "" {
			return errors.New("missing OBS authentication")
		}
		identify["authentication"] = obsHash(obsHash(pw+auth.Salt) + auth.Challenge)
	}
	if e = c.WriteJSON(map[string]any{"op": 1, "d": identify}); e != nil {
		return e
	}
	var ack struct{ Op int }
	if c.ReadJSON(&ack) != nil || ack.Op != 2 {
		return errors.New("not identified")
	}
	return nil
}

func (o *obs) Poll(ctx context.Context) Reading {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(2 * time.Second)
	}
	if o.conn == nil && o.connect(ctx, deadline) != nil {
		o.Close()
		return failure("unavailable")
	}
	c := o.conn
	c.SetReadDeadline(deadline)
	c.SetWriteDeadline(deadline)
	var res struct {
		Op int
		D  struct {
			RequestType, RequestId string
			RequestStatus          struct{ Result bool }
			ResponseData           map[string]json.RawMessage
		}
	}
	if c.WriteJSON(map[string]any{"op": 6, "d": map[string]string{"requestId": "sample", "requestType": "GetStreamStatus"}}) != nil || c.ReadJSON(&res) != nil || res.Op != 7 || res.D.RequestType != "GetStreamStatus" || res.D.RequestId != "sample" || !res.D.RequestStatus.Result {
		o.Close()
		return failure("invalid")
	}
	v := map[string]any{}
	for k, unit := range o.units {
		b := res.D.ResponseData[k]
		if k == "send_bps" || len(b) == 0 || string(b) == "null" {
			continue
		}
		var target any
		switch unit {
		case "boolean":
			target = new(bool)
		case "ratio":
			target = new(float64)
		default:
			target = new(uint64)
		}
		if json.Unmarshal(b, target) != nil {
			o.Close()
			return failure("invalid")
		}
		switch x := target.(type) {
		case *bool:
			v[k] = *x
		case *uint64:
			v[k] = *x
		case *float64:
			v[k] = *x
		}
	}
	n, hasBytes := v["outputBytes"].(uint64)
	dur, _ := v["outputDuration"].(uint64)
	if int64(dur) < o.lastDuration {
		o.sent = rate{}
	}
	o.lastDuration = int64(dur)
	if hasBytes && v["outputActive"] == true && v["outputReconnecting"] != true {
		if speed, ok := o.sent.next(time.Now(), n, o.s.ID, time.Duration(3*o.s.Interval)*time.Second); ok {
			v["send_bps"] = speed
		}
	} else {
		o.sent = rate{}
	}
	if len(v) == 0 {
		return failure("unavailable")
	}
	return Reading{Values: v, Status: "valid"}
}
