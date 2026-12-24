package media

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func config(t *testing.T) Config {
	v := 0.0
	return Config{Session: "S001", Trial: "T001", Collector: "video", Graph: "g1", Stream: "stream1",
		Mode: "MOCK", Segment: 60, ErrorMS: &v, Start: time.Now(), Root: t.TempDir(), Sources: []Source{{
			ID: "pgm", Point: "P1", Boundary: "pgm", Verified: true, Kind: "file", File: "/private/record.mp4", Offset: &v}}}
}

func TestBoundaryAndGrant(t *testing.T) {
	c := config(t)
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
	for _, x := range [][2]string{{"P1", "preview"}, {"P2", "receiver"}, {"P3", "playback"}, {"V0", "reference"}, {"A1", "post_mute"}, {"A2", "bus"}, {"A3", "meter"}} {
		s := &c.Sources[0]
		s.Point, s.Boundary = x[0], x[1]
		if c.Validate() == nil {
			t.Fatal(x)
		}
	}
	c = config(t)
	c.Mode = "LIVE"
	if c.Validate() == nil {
		t.Fatal("missing authorization")
	}
	c.Until = time.Now().Add(time.Minute)
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Sources = append(c.Sources, c.Sources[0])
	if c.Validate() == nil {
		t.Fatal("duplicate point")
	}
}

func TestUnavailableSealedOnceWithoutPaths(t *testing.T) {
	c := config(t)
	c.Sources = append(c.Sources, Source{ID: "remote", Point: "P2", Boundary: "unknown", EndpointEnv: "MY_KEY"})
	if e := c.Run(context.Background()); e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(filepath.Join(c.Dir(), "media.json"))
	var b Bundle
	if e != nil || json.Unmarshal(data, &b) != nil || len(b.Tracks) != 2 {
		t.Fatal(e)
	}
	for _, track := range b.Tracks {
		if track.Status != "unavailable" || len(track.Errors) == 0 {
			t.Fatal(track)
		}
	}
	for _, secret := range []string{c.Root, "MY_KEY", "record.mp4"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("private data in bundle")
		}
	}
	if c.Run(context.Background()) == nil {
		t.Fatal("overwrote sealed trial")
	}
}
