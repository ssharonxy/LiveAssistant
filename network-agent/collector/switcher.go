package collector

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// The SDK and its runtime are optional. The local profile cannot supply commands.
type switcher struct {
	base
	src  Source
	read func(context.Context, string) ([]byte, error)
}

func newSwitcher(s Source) *switcher {
	return &switcher{base{map[string]string{"program_input": "index", "preview_input": "index", "video_mode": "code"}}, s, readSwitcher}
}
func readSwitcher(ctx context.Context, ip string) ([]byte, error) {
	bin, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(filepath.Dir(bin), "live-atem-read"), ip)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	return cmd.Output()
}
func (a *switcher) Poll(ctx context.Context) Reading {
	if !a.src.Verified || ctx.Err() != nil {
		return failure("unknown")
	}
	if validateDevice(a.src) != nil {
		return failure("invalid")
	}
	data, err := a.read(ctx, a.src.Target)
	if err != nil {
		return failure("unavailable")
	}
	var item struct {
		Model     string  `json:"model"`
		Program   *int64  `json:"program_input"`
		Preview   *int64  `json:"preview_input"`
		VideoMode *uint32 `json:"video_mode"`
	}
	if len(data) > 4096 || decode(bytes.NewReader(data), &item) != nil || item.Program == nil || *item.Program < 0 || (item.Preview != nil && *item.Preview < 0) {
		return failure("invalid")
	}
	r := Reading{Status: "valid", Values: map[string]any{"program_input": *item.Program}}
	if item.Preview != nil {
		r.Values["preview_input"] = *item.Preview
	}
	if item.VideoMode != nil {
		r.Values["video_mode"] = *item.VideoMode
	}
	if model := cleanLabel(item.Model); model != "" {
		r.Details = map[string]string{"model": model}
	}
	return r
}
