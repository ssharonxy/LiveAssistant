package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/liveassistant/network-agent/collector"
)

func TestPrivateTrialPath(t *testing.T) {
	root := t.TempDir()
	web := filepath.Join(root, "static")
	if err := os.Mkdir(web, 0700); err != nil {
		t.Fatal(err)
	}
	c := collector.Config{Mode: "MOCK", Session: "S1", Trial: "T1", ID: "demo", Root: filepath.Join(root, "archive")}
	if err := checkOutput(web, c); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(web, c.Root); err != nil {
		t.Fatal(err)
	}
	if err := checkOutput(web, c); err == nil {
		t.Fatal("recording would be served as a static file")
	}
}
