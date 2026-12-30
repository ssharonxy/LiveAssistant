// Package monitor owns the local selection and the snapshot it authorizes.
package monitor

import (
	"errors"
	"fmt"
	"sync"

	"github.com/liveassistant/network-agent/network"
)

type Scope struct {
	mu       sync.RWMutex
	write    sync.Mutex
	selected map[string]bool
	last     network.Snapshot
	revision uint64
}

type Selection struct {
	Mode         string   `json:"mode"`
	InterfaceIDs []string `json:"interface_ids"`
}

var ErrMode = errors.New("请选择全部接口或至少指定一个接口")
var ErrSave = errors.New("cannot save selection")

func New(ids []string) *Scope {
	s := &Scope{selected: make(map[string]bool)}
	for _, id := range ids {
		s.selected[id] = true
	}
	return s
}

func (s *Scope) Selected(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.selected) == 0 || s.selected[id]
}

func (s *Scope) Mark(items []network.NetworkInterfaceInfo) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range items {
		items[i].Selected = len(s.selected) == 0 || s.selected[items[i].ID]
	}
	if len(s.selected) == 0 {
		return "all"
	}
	return "specified"
}

func (req *Selection) Normalize() error {
	if req.Mode == "" && len(req.InterfaceIDs) > 0 {
		req.Mode = "specified"
	}
	if req.Mode != "specified" && req.Mode != "all" || req.Mode == "specified" && len(req.InterfaceIDs) == 0 || req.Mode == "all" && (req.InterfaceIDs == nil || len(req.InterfaceIDs) != 0) {
		return ErrMode
	}

	return nil
}

func (s *Scope) Update(req Selection, available []network.NetworkInterfaceInfo, persist func([]string) error) error {
	if err := req.Normalize(); err != nil {
		return err
	}
	valid := map[string]bool{}
	for _, i := range available {
		valid[i.ID] = true
	}
	seen := map[string]bool{}
	for _, id := range req.InterfaceIDs {
		if !valid[id] {
			return fmt.Errorf("unknown interface: %s", id)
		}
		if seen[id] {
			return fmt.Errorf("duplicate interface: %s", id)
		}
		seen[id] = true
	}

	s.write.Lock()
	defer s.write.Unlock()
	if err := persist(req.InterfaceIDs); err != nil {
		return errors.Join(ErrSave, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.selected = seen
	s.last = network.Snapshot{}
	s.revision++
	return nil
}

func (s *Scope) Revision() uint64 { s.mu.RLock(); defer s.mu.RUnlock(); return s.revision }

func (s *Scope) Publish(rev uint64, snap network.Snapshot) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rev != s.revision {
		return false
	}
	s.last = snap
	return true
}

func (s *Scope) Last() network.Snapshot { s.mu.RLock(); defer s.mu.RUnlock(); return s.last }
