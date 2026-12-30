package planning

import (
	"testing"

	"github.com/liveassistant/network-agent/ipam"
)

type ledgerSpy struct {
	Ledger
	confirmed int
}

func (l *ledgerSpy) Confirm(base uint64, author, reason string, local []string) (ipam.State, ipam.Report, error) {
	l.confirmed++
	return ipam.State{Revision: base + 1}, ipam.Report{}, nil
}

func TestConfirmOnlyExistingDraft(t *testing.T) {
	base := uint64(5)
	l := &ledgerSpy{}
	svc := Service{Local: func() ([]string, error) { return nil, ipam.ErrInvalid }}
	in := Request{Base: &base, Plan: &ipam.Plan{}}
	if _, _, e := svc.Save(l, true, in); e != ErrInvalidRequest {
		t.Fatal(e)
	}
	in.Plan = nil
	if _, _, e := svc.Save(l, true, in); e != ErrAddresses {
		t.Fatal(e)
	}
	svc.Local = func() ([]string, error) { return nil, nil }
	db, _, e := svc.Save(l, true, in)
	if e != nil || l.confirmed != 1 || db.Revision != 6 {
		t.Fatal(e)
	}
}
