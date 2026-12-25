package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"time"
)

// Row is one measurement of one minigo commit: a line of history.jsonl.
type Row struct {
	Commit     string    `json:"commit"`
	CommitTime time.Time `json:"commit_time"`
	MeasuredAt time.Time `json:"measured_at"`
	// Where names the kind of machine; wall times compare only within one.
	Where string `json:"where"`
	CPU   string `json:"cpu,omitempty"`

	// Verdict and the two totals come from the realworld harness and are
	// empty when only the probe ran.
	Verdict   string  `json:"verdict,omitempty"`
	MinigoSec float64 `json:"minigo_sec,omitempty"`
	NativeSec float64 `json:"native_sec,omitempty"`

	// The probe's wall times, one per round, interleaved with the baseline
	// binary's so that their ratio cancels the machine's speed.
	Baseline         string    `json:"baseline"`
	ProbeSec         []float64 `json:"probe_sec"`
	BaselineProbeSec []float64 `json:"baseline_probe_sec"`
}

// Ratio is the probe's median relative to the baseline's; above 1 is slower.
// It is 0 when the probe did not run.
func (r Row) Ratio() float64 {
	if len(r.ProbeSec) == 0 || len(r.BaselineProbeSec) == 0 {
		return 0
	}
	return median(r.ProbeSec) / median(r.BaselineProbeSec)
}

func median(xs []float64) float64 {
	s := slices.Sorted(slices.Values(xs))
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// readHistory reads JSON rows, one per line, ordered by commit time.
func readHistory(path string) ([]Row, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rows []Row
	sc := bufio.NewScanner(bytes.NewReader(b))
	for n := 1; sc.Scan(); n++ {
		if len(bytes.TrimSpace(sc.Bytes())) == 0 {
			continue
		}
		var r Row
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, n, err)
		}
		rows = append(rows, r)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(rows, func(a, b Row) int {
		if c := a.CommitTime.Compare(b.CommitTime); c != 0 {
			return c
		}
		return a.MeasuredAt.Compare(b.MeasuredAt)
	})
	return rows, nil
}
