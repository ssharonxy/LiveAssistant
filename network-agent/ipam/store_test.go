package ipam

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestHistoryAndLocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "plan.json")
	db := &Store{Path: path}
	p := example()
	p.Ports[0].Locked = true
	if _, _, err := db.Update(0, &p, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.Update(1, nil, "admin", "initial"); err != nil {
		t.Fatal(err)
	}
	p.Ports[0].IP = "10.83.6.29"
	if _, r, err := db.Update(2, &p, "", ""); !errors.Is(err, ErrInvalid) || !issue(r, "LOCKED") {
		t.Fatal(err, r)
	}
	p.Ports[0].IP = "10.83.6.8"
	p.Ports[0].Locked = false
	if _, _, err := db.Update(2, &p, "", ""); err != nil {
		t.Fatal(err)
	}
	p.Ports[0].IP = "10.83.6.29"
	if _, _, err := db.Update(3, &p, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.Update(4, nil, "admin", "change"); err != nil {
		t.Fatal(err)
	}
	db = &Store{Path: path}
	state, e := db.Read()
	if e != nil || state.Revision != 5 || state.Draft != nil || state.History[0].Plan.Ports[0].IP != "10.83.6.8" || state.Current().Plan.Ports[0].IP != "10.83.6.29" {
		t.Fatal(e, state)
	}
	if st, e := os.Stat(path); e != nil || st.Mode().Perm() != 0600 {
		t.Fatal(e, st)
	}
	p.Ports[0].IP = p.Ports[1].IP
	if _, _, err := db.Update(5, &p, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.Update(6, nil, "admin", "conflict"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	state, e = db.Read()
	if e != nil || state.Current().Revision != 5 || state.Draft.Revision != 6 {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, []byte("broken"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, _, err := db.Update(0, &p, "", ""); err == nil {
		t.Fatal("corrupt state replaced")
	}
}
func TestConcurrentWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.json")
	p := example()
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s := &Store{Path: path}; _, _, err := s.Update(0, &p, "", ""); errs <- err }()
	}
	wg.Wait()
	close(errs)
	ok := 0
	for e := range errs {
		if e == nil {
			ok++
		} else if !errors.Is(e, ErrConflict) {
			t.Fatal(e)
		}
	}
	if ok != 1 {
		t.Fatal(ok)
	}
}
