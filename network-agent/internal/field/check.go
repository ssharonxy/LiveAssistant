package field

import (
	"errors"
	"fmt"
	"time"
)

var ErrRange = errors.New("检查范围为空或重复")
var ErrNoChecks = errors.New("所选网口无适用检查项")

type Record struct {
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Action   string    `json:"action"`
	Program  string    `json:"program_id,omitempty"`
	Version  uint64    `json:"version,omitempty"`
	Revision uint64    `json:"revision,omitempty"`
	Author   string    `json:"author,omitempty"`
	Note     string    `json:"note,omitempty"`
	Check    string    `json:"check_id,omitempty"`
	Issue    string    `json:"issue_id,omitempty"`
	Results  []Finding `json:"results,omitempty"`
}

func (out Summary) Check(program string, keys []string) (Record, error) {
	x := Record{Program: program, At: out.At, Revision: out.Revision, Version: out.Version}

	wanted := map[string]bool{}
	for _, k := range keys {
		wanted[k] = true
	}
	if keys != nil && (len(wanted) == 0 || len(wanted) != len(keys)) {
		return Record{}, ErrRange
	}
	seen := map[string]bool{}
	counts := map[string]int{}
	for _, f := range out.Findings {
		if keys == nil || wanted[f.Port] {
			x.Results = append(x.Results, f)
			seen[f.Port] = true
			counts[f.Status]++
		}
	}
	if len(x.Results) == 0 || keys != nil && len(seen) != len(wanted) {
		return Record{}, ErrNoChecks
	}
	x.Action = "检查"
	x.Note = fmt.Sprintf("%d 个网口，正常 %d 项，需处理 %d 项，待核实 %d 项", len(seen), counts[Good], counts[Trouble], counts[Unknown])
	return x, nil
}
