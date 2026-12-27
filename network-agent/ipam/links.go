package ipam

import (
	"fmt"
	"time"
)

type Program struct {
	ID   string `json:"program_id"`
	Name string `json:"name"`
}
type Link struct {
	ID        string     `json:"id"`
	Program   string     `json:"program_id"`
	From      string     `json:"from"`
	To        string     `json:"to"`
	Kind      string     `json:"kind"`
	Role      string     `json:"role"`
	Evidence  string     `json:"evidence"`
	Recorded  time.Time  `json:"recorded_at"`
	Start     time.Time  `json:"start"`
	End       *time.Time `json:"end,omitempty"`
	By        string     `json:"confirmed_by,omitempty"`
	Confirmed *time.Time `json:"confirmed_at,omitempty"`
	Revision  uint64     `json:"revision"`
}
type Binding struct {
	Program   string    `json:"program_id"`
	Port      string    `json:"port"`
	Stage     string    `json:"stage"`
	Session   string    `json:"session_id"`
	Trial     string    `json:"trial_id"`
	Collector string    `json:"collector_id"`
	Source    string    `json:"source_id"`
	Graph     string    `json:"graph_rev"`
	Expected  string    `json:"expected_interface,omitempty"`
	Start     time.Time `json:"start"`
	Until     time.Time `json:"until"`
}
type Relations struct {
	Programs []Program `json:"programs"`
	Links    []Link    `json:"links"`
	Bindings []Binding `json:"bindings"`
}
type LinkEdit struct {
	Base    *uint64 `json:"base_revision"`
	Action  string  `json:"action"`
	Program Program `json:"program"`
	Link    Link    `json:"link"`
	Binding Binding `json:"binding"`
}

func (db State) Relations() Relations {
	v := db.Field
	if len(v.Programs) == 0 {
		v.Programs = []Program{{"main", "主节目"}}
	}
	if v.Links == nil {
		v.Links = []Link{}
	}
	if v.Bindings == nil {
		v.Bindings = []Binding{}
	}
	return v
}
func (v Relations) Has(id string) bool {
	for _, p := range v.Programs {
		if p.ID == id {
			return true
		}
	}
	return false
}
func (v Relations) checkRefs(ports map[string]Jack) error {
	for _, l := range v.Links {
		if ports[l.From].ID == "" || ports[l.To].ID == "" {
			return fmt.Errorf("连接记录仍引用 %s 或 %s", l.From, l.To)
		}
	}
	for _, b := range v.Bindings {
		if ports[b.Port].ID == "" {
			return fmt.Errorf("请先解除 %s 的采集绑定", b.Port)
		}
	}
	return nil
}
func (s *Store) SaveLink(in LinkEdit) (State, error) {
	if in.Base == nil {
		return State{}, ErrInvalid
	}
	return s.edit(*in.Base, func(db *State) error {
		v := db.Relations()
		l, b, p := in.Link, in.Binding, in.Program
		now := time.Now().UTC()
		switch in.Action {
		case "program":
			if !idPattern.MatchString(p.ID) || !textOK(p.Name) || v.Has(p.ID) {
				return ErrInvalid
			}
			v.Programs = append(v.Programs, p)
		case "add":
			if l.From == l.To || !v.Has(l.Program) || l.Start.IsZero() || !textOK(l.Evidence) || !textOK(l.Role) || l.Kind != "audio" && l.Kind != "video" && l.Kind != "network" {
				return ErrInvalid
			}
			l.ID = fmt.Sprintf("path-%d", db.Revision+1)
			l.Recorded = now
			l.By = ""
			l.Confirmed = nil
			l.End = nil
			l.Revision = db.Revision + 1
			v.Links = append(v.Links, l)
		case "confirm", "end":
			found := false
			for i, item := range v.Links {
				if item.ID != l.ID || item.End != nil {
					continue
				}
				found = true
				if in.Action == "end" {
					if !now.After(item.Start) {
						return ErrInvalid
					}
					item.End = &now
				} else {
					if item.Confirmed != nil || !textOK(l.By) {
						return ErrInvalid
					}
					item.Confirmed = &now
					item.By = l.By
				}
				item.Revision = db.Revision + 1
				v.Links[i] = item
			}
			if !found {
				return ErrInvalid
			}
		case "bind":
			if !v.Has(b.Program) || b.Stage != "production" && b.Stage != "encoding" && b.Stage != "return" || b.Expected != "" && !idPattern.MatchString(b.Expected) || !b.Until.After(now) {
				return ErrInvalid
			}
			for _, old := range v.Bindings {
				if old.Program == b.Program && old.Collector == b.Collector && old.Session == b.Session && old.Trial == b.Trial && old.Source == b.Source {
					return fmt.Errorf("该节目来源已绑定，请先解除原绑定")
				}
			}
			b.Start = now
			v.Bindings = append(v.Bindings, b)
		case "unbind":
			found := false
			for i, old := range v.Bindings {
				if old == b {
					v.Bindings = append(v.Bindings[:i], v.Bindings[i+1:]...)
					found = true
					break
				}
			}
			if !found {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
		if err := v.checkRefs(PortIndex(db.Devices())); err != nil {
			return err
		}
		db.Inventory = db.Devices()
		db.Field = v
		return nil
	})
}
