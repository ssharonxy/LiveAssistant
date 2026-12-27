package ipam

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A name is a display label. Only server-issued IDs can select a plan file.
type Activity struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Created time.Time `json:"created_at"`
}
type Catalog struct {
	Items     []Activity `json:"items"`
	LegacyID  string     `json:"legacy_id,omitempty"`
	HasLegacy bool       `json:"has_legacy,omitempty"`
}

func (s *Store) catalogPath() string { return filepath.Join(filepath.Dir(s.Path), "activities.json") }

func (s *Store) Activities() (Catalog, error) {
	c := Catalog{Items: []Activity{}}
	b, err := os.ReadFile(s.catalogPath())
	if err == nil {
		if Decode(b, &c) != nil || c.Items == nil {
			return c, ErrInvalid
		}
		seen := map[string]bool{}
		for _, a := range c.Items {
			if _, err := hex.DecodeString(a.ID); err != nil || len(a.ID) != 32 || seen[a.ID] || !textOK(a.Name) {
				return c, ErrInvalid
			}
			seen[a.ID] = true
		}
		if c.LegacyID != "" && !seen[c.LegacyID] {
			return c, ErrInvalid
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return c, err
	}
	_, err = os.Stat(s.Path)
	c.HasLegacy = c.LegacyID == "" && err == nil
	return c, nil
}

func (s *Store) ForActivity(id string) (*Store, error) {
	c, err := s.Activities()
	if err != nil {
		return nil, err
	}
	for _, a := range c.Items {
		if a.ID == id {
			return &Store{Path: filepath.Join(filepath.Dir(s.Path), "ipam-"+a.ID+".json"), activity: &a, catalog: s}, nil
		}
	}
	return nil, os.ErrNotExist
}

// SaveActivity also handles explicit, one-time association. The old file is
// retained read-only as the seed until the activity gets its first edit.
func (s *Store) SaveActivity(id, name string, associate bool) (Activity, error) {
	var a Activity
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		return a, err
	}
	unlock, err := lock(s.catalogPath() + ".lock")
	if err != nil {
		return a, err
	}
	defer unlock()
	c, err := s.Activities()
	if err != nil {
		return a, err
	}
	name = strings.TrimSpace(name)
	if !associate && !textOK(name) {
		return a, ErrInvalid
	}
	if id == "" && !associate {
		var raw [16]byte
		if _, err = rand.Read(raw[:]); err != nil {
			return a, err
		}
		a = Activity{hex.EncodeToString(raw[:]), name, time.Now().UTC()}
		c.Items = append(c.Items, a)
	} else {
		target, err := s.ForActivity(id)
		if err != nil {
			return a, err
		}
		a = *target.activity
		if associate {
			release, err := lock(target.Path + ".lock")
			if err != nil {
				return a, err
			}
			defer release()
			if !c.HasLegacy {
				return a, ErrConflict
			}
			if _, err = os.Stat(target.Path); !errors.Is(err, os.ErrNotExist) {
				return a, ErrConflict
			}
			if db, err := s.Read(); err != nil || db.Revision == 0 {
				return a, ErrInvalid
			}
			c.LegacyID = id
		} else {
			a.Name = name
			for i := range c.Items {
				if c.Items[i].ID == id {
					c.Items[i] = a
				}
			}
		}
	}
	c.HasLegacy = false
	return a, writeJSONFile(s.catalogPath(), c)
}
