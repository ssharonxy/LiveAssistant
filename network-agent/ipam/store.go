package ipam

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const MaxPlanBytes = 4 << 20

var ErrConflict = errors.New("台账已更新，请重新载入并核对差异")
var ErrNoDraft = errors.New("没有可确认的草案")
var ErrInvalid = errors.New("请先解决台账中的错误")
var ErrLarge = errors.New("台账超过容量限制，请导出备份并分开管理")

type Version struct {
	Studio   *StudioForm `json:"studio,omitempty"`
	Devices  []Device    `json:"devices,omitempty"`
	Activity *Activity   `json:"activity,omitempty"`
	Form     *Division   `json:"form,omitempty"`
	Revision uint64      `json:"revision"`
	At       time.Time   `json:"updated_at"`
	Author   string      `json:"author,omitempty"`
	Reason   string      `json:"reason,omitempty"`
	Plan     Plan        `json:"plan"`
}

type State struct {
	Field     Relations `json:"field"`
	Inventory []Device  `json:"inventory"`
	Revision  uint64    `json:"revision"`
	Draft     *Version  `json:"draft,omitempty"`
	History   []Version `json:"history"`
}

func (s State) Current() *Version {
	if len(s.History) == 0 {
		return nil
	}
	return &s.History[len(s.History)-1]
}
func (s State) Working() Plan {
	if s.Draft != nil {
		return s.Draft.Plan
	}
	if v := s.Current(); v != nil {
		return v.Plan
	}
	return Empty()
}

type Store struct {
	Path     string
	activity *Activity
	catalog  *Store
	mu       sync.Mutex
}

func Decode(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("多余的 JSON 内容")
	}
	return nil
}
func (s *Store) read() (State, error) {
	var db State
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		// Look up the association under the same file lock as the first
		// update. A stale empty editor must not replace imported history.
		if s.catalog != nil {
			c, e := s.catalog.Activities()
			if e != nil {
				return db, e
			}
			if c.LegacyID == s.activity.ID {
				db, e = s.catalog.Read()
				if e != nil || db.Revision == 0 {
					return db, ErrInvalid
				}
				for i := range db.History {
					db.History[i].Activity = s.activity
				}
				if db.Draft != nil {
					db.Draft.Activity = s.activity
				}
				return db, nil
			}
		}
		return db, nil
	}
	if err != nil {
		return db, err
	}
	if err = Decode(data, &db); err != nil {
		return db, err
	}
	belongs := func(v *Version) bool {
		return s.activity == nil || (v.Activity != nil && v.Activity.ID == s.activity.ID)
	}
	var last uint64
	for _, v := range db.History {
		if !belongs(&v) || v.Revision <= last || v.Plan.CheckShape() != nil {
			return db, ErrInvalid
		}
		last = v.Revision
	}
	if v := db.Draft; v != nil {
		if !belongs(v) || v.Revision <= last || v.Plan.CheckShape() != nil {
			return db, ErrInvalid
		}
		last = v.Revision
	}
	if db.Revision < last || db.Revision == 0 || db.Inventory == nil && db.Revision != last {
		return db, ErrInvalid
	}
	if db.Inventory != nil {
		if checkDevices(db.Inventory) != nil || db.Field.checkRefs(PortIndex(db.Inventory)) != nil {
			return db, ErrInvalid
		}
	}
	return db, nil
}
func (s *Store) Read() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}
func (s *Store) write(db State) error {
	if s.activity != nil {
		if _, err := os.Stat(s.Path + ".bak"); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if old, e := os.ReadFile(s.Path); e == nil {
				if e = writeJSONFile(s.Path+".bak", json.RawMessage(old)); e != nil {
					return e
				}
			} else if !errors.Is(e, os.ErrNotExist) {
				return e
			}
		}
	}
	return writeJSONFile(s.Path, db)
}
func writeJSONFile(path string, db any) error {
	data, err := json.Marshal(db)
	if err != nil {
		return err
	}
	if len(data) > 64<<20 {
		return ErrLarge
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".ipam-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// CheckLocks compares against the persisted plan, including the address domain.
// An unlock may be saved separately but cannot move the port in that same edit.
func (r *Report) CheckLocks(before, after Plan) bool {
	next := map[string]Port{}
	for _, p := range after.Ports {
		next[p.Key()] = p
	}
	domains := func(plan Plan) map[string]string {
		m := map[string]string{}
		for _, sub := range plan.Subnets {
			m[sub.ID] = sub.domain()
		}
		return m
	}
	oldDomain, newDomain := domains(before), domains(after)
	ok := true
	for _, p := range before.Ports {
		if !p.Locked {
			continue
		}
		v, exists := next[p.Key()]
		if !exists || p.Mode != v.Mode || p.IP != v.IP || p.Subnet != v.Subnet || oldDomain[p.Subnet] != newDomain[p.Subnet] {
			r.fail(p.Key(), "locked", "LOCKED", fmt.Sprintf("请先单独解锁并保存 %s", p.Key()))
			ok = false
		}
	}
	return ok
}

// Passing nil confirms exactly the persisted draft, never client-supplied replacements.
func (s *Store) Update(base uint64, draft *Plan, author, reason string) (State, Report, error) {
	return s.UpdateForm(base, draft, nil, author, reason)
}
func (s *Store) UpdateForm(base uint64, draft *Plan, form *Division, author, reason string) (State, Report, error) {
	return s.UpdateDevices(base, draft, form, nil, author, reason)
}
func (s *Store) edit(base uint64, apply func(*State) error) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var empty State

	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		return empty, err
	}
	unlock, err := lock(s.Path + ".lock")
	if err != nil {
		return empty, err
	}
	defer unlock()
	db, err := s.read()
	if err != nil {
		return empty, err
	}
	if base != db.Revision {
		return db, ErrConflict
	}
	if err = apply(&db); err != nil {
		return empty, err
	}
	db.Revision++
	return db, s.write(db)
}
func (s *Store) UpdateDevices(base uint64, draft *Plan, form *Division, devices []Device, author, reason string) (State, Report, error) {
	return s.SavePlan(base, draft, form, devices, nil, author, reason, nil)
}
func (s *Store) SavePlan(base uint64, draft *Plan, form *Division, devices []Device, studio *StudioForm, author, reason string, local []string) (State, Report, error) {
	var r Report
	state, err := s.edit(base, func(db *State) error {
		if draft == nil && db.Draft == nil {
			return ErrNoDraft
		}
		plan := db.Working()
		if draft != nil {
			plan = *draft
		}
		if draft == nil {
			devices = db.Draft.Devices
			studio = db.Draft.Studio
		} else if devices == nil && db.Draft != nil {
			devices = db.Draft.Devices
		}
		plan = db.WithEvidence(plan)
		if studio != nil && !studio.valid() {
			r.fail("", "studio", "BAD_STUDIO", "请核对工作室设备组、数量及网口")
			return ErrInvalid
		}
		merged := mergeDevices(db.Devices(), devices, plan)
		r, _ = inspectField(plan, merged, local)
		if plan.CheckShape() != nil || draft == nil && !r.Valid {
			return ErrInvalid
		}
		if (draft == nil && (author == "" || reason == "")) || (author != "" && !textOK(author)) || (reason != "" && !textOK(reason)) {
			r.fail("", "author", "BAD_METADATA", "确认版本须填写有效的操作员和变更说明")
			return ErrInvalid
		}
		if draft != nil {
			// Changing a locked assignment takes an explicit unlock in a separate save.
			if !r.CheckLocks(db.Working(), plan) {
				return ErrInvalid
			}
		}
		data, err := json.Marshal(plan)
		if err != nil || len(data) > MaxPlanBytes {
			return ErrLarge
		}

		if draft == nil {
			form = db.Draft.Form
		}
		if form != nil && !checkForm(plan, *form, &r) {
			return ErrInvalid
		}
		v := Version{Studio: studio, Revision: db.Revision + 1, At: time.Now().UTC(), Author: author, Reason: reason, Plan: plan, Activity: s.activity, Form: form}
		if devices != nil {
			if e := checkDevices(devices); e != nil {
				r.fail("", "devices", "INVALID_DEVICE", e.Error())
				return ErrInvalid
			}
		}
		v.Devices = merged
		if draft != nil {
			db.Draft = &v
		} else {
			if e := checkDevices(v.Devices); e != nil {
				r.fail("", "devices", "INVALID_DEVICE", e.Error())
				return ErrInvalid
			}
			db.Inventory = v.Devices
			db.History = append(db.History, v)
			db.Draft = nil
		}
		return nil
	})
	return state, r, err
}
