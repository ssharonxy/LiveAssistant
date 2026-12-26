package storage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type Settings struct {
	InterfaceIDs []string `json:"interface_ids"`
}

type Store struct{ Path string }

func (s Store) Load() (Settings, error) {
	b, err := os.ReadFile(s.Path)
	if os.IsNotExist(err) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("read settings: %w", err)
	}
	var value Settings
	if err := json.Unmarshal(b, &value); err != nil {
		return Settings{}, fmt.Errorf("parse settings: %w", err)
	}
	return value, nil
}

func (s Store) Save(value Settings) error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		return fmt.Errorf("create settings directory: %w", err)
	}
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.Path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0600); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	if err := os.Rename(tmp, s.Path); err != nil {
		return fmt.Errorf("commit settings: %w", err)
	}
	return nil
}
