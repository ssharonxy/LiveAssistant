// Package diagnosis owns experimental protocols, execution and review rules.
package diagnosis

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type Input struct {
	Trial    string   `json:"trial_id"`
	Kind     string   `json:"kind"`
	Start    *float64 `json:"start_s"`
	End      *float64 `json:"end_s"`
	Method   string   `json:"method"`
	Budget   *int     `json:"query_budget"`
	Hide     []string `json:"hide"`
	Question string   `json:"question"`
}

// Fixed budgets keep closed-set experiments separate from legacy B2–B4.
type Protocol struct {
	Kind   string
	Budget int
}

func Catalog() map[string]Protocol { return maps.Clone(protocols) }

var protocols = map[string]Protocol{
	"e1_strict": {"E1", 3}, "e1_bayes": {"E1", 3}, "e1_pyrca": {"E1", 3},
	"e1_pair_12": {"E1", 2}, "e1_pair_13": {"E1", 2}, "e1_pair_23": {"E1", 2},
	"e1_branch": {"E1", 2}, "e1_gain": {"E1", 2}, "e1_plan": {"E1", 2},
	"e2_intent": {"E2", 1}, "e3_window_1": {"E3", 1}, "e3_window_2": {"E3", 2},
}
var legacyMethod = regexp.MustCompile("^(B[0-4]|full|adaptive|agent)$")
var trialID = regexp.MustCompile(`^T[0-9]{1,30}$`)
var simpleID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)

func (in Input) Query() (url.Values, error) {
	if !trialID.MatchString(in.Trial) || in.Start == nil || in.End == nil || *in.Start < 0 || *in.End <= *in.Start || *in.End-*in.Start > 600 || len(in.Question) > 600 {
		return nil, errors.New("invalid trial window")
	}
	if in.Kind == "" {
		switch {
		case strings.Contains(in.Question, "延时") || strings.Contains(in.Question, "延迟"):
			in.Kind = "E3"
		case strings.Contains(in.Question, "画面") || strings.Contains(in.Question, "视频"):
			in.Kind = "E2"
		case strings.Contains(in.Question, "声音") || strings.Contains(in.Question, "人声") || strings.Contains(in.Question, "音频"):
			in.Kind = "E1"
		}
	}
	if in.Method == "" {
		in.Method = "adaptive"
	}
	if protocol, ok := protocols[in.Method]; ok {
		if in.Kind != protocol.Kind || (in.Budget != nil && *in.Budget != protocol.Budget) {
			return nil, errors.New("invalid diagnosis protocol")
		}
		in.Budget = &protocol.Budget
	} else if !regexp.MustCompile("^E[123]$").MatchString(in.Kind) || !legacyMethod.MatchString(in.Method) || in.Budget != nil && (*in.Budget < 0 || *in.Budget > 8) {
		return nil, errors.New("invalid diagnosis options")
	}
	for _, p := range in.Hide {
		if !regexp.MustCompile("^(A[1-3]|P[1-3]|V[0-2]|D1|N1)$").MatchString(p) {
			return nil, errors.New("invalid point")
		}
	}
	q := url.Values{"start_s": {fmt.Sprint(*in.Start)}, "end_s": {fmt.Sprint(*in.End)}, "kind": {in.Kind}, "method": {in.Method}}
	if in.Budget != nil {
		q.Set("budget", strconv.Itoa(*in.Budget))
	}
	if len(in.Hide) > 0 {
		q.Set("hide", strings.Join(in.Hide, ","))
	}
	return q, nil
}
