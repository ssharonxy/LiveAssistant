package monitor

import (
	"errors"
	"testing"

	"github.com/liveassistant/network-agent/network"
)

func TestPublishAcrossSelection(t *testing.T) {
	s := New(nil)
	rev := s.Revision()
	items := []network.NetworkInterfaceInfo{{ID: "a"}, {ID: "b"}}
	snap := network.Snapshot{SnapshotID: "before"}
	s.Publish(rev, snap)
	req := Selection{InterfaceIDs: []string{"a"}}
	if !errors.Is(s.Update(req, items, func([]string) error { return errors.New("disk") }), ErrSave) || !s.Selected("b") || s.Last().SnapshotID != "before" {
		t.Fatal("failed write changed live selection")
	}
	if err := s.Update(req, items, func([]string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if s.Selected("b") || s.Publish(rev, snap) || s.Last().SnapshotID != "" {
		t.Fatal("old snapshot survived change")
	}
}
