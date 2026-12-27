package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// Row is one run over all libraries: a line of history.jsonl.
type Row struct {
	Commit     string    `json:"commit"` // of minigo
	CommitTime time.Time `json:"commit_time"`
	MeasuredAt time.Time `json:"measured_at"`
	Harness    string    `json:"harness"` // commit of minigo-usecasefuzz, which pins the libraries
	GoVersion  string    `json:"go_version"`
	Targets    []Target  `json:"targets"`

	// at is where the row sits on the time axis.
	at time.Time
}

// Target holds the top-level tests of one library, counted by libtests of
// minigo-usecasefuzz.
type Target struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Version string `json:"version"`

	Match       int `json:"match"`       // same verdict as go test
	Fail        int `json:"fail"`        // ran, with another verdict
	Stopped     int `json:"stopped"`     // trapped, timed out or never ran
	Unsupported int `json:"unsupported"` // examples and fuzz targets, which minigo test does not run
}

// Compared is the number of tests that both sides should run.
func (t Target) Compared() int { return t.Match + t.Fail + t.Stopped }

// Rate is the percentage of compared tests that match.
func (t Target) Rate() float64 {
	if t.Compared() == 0 {
		return 0
	}
	return 100 * float64(t.Match) / float64(t.Compared())
}

// Total sums the libraries of a run.
func (r Row) Total() Target {
	var sum Target
	for _, t := range r.Targets {
		sum.Match += t.Match
		sum.Fail += t.Fail
		sum.Stopped += t.Stopped
		sum.Unsupported += t.Unsupported
	}
	return sum
}

func (r Row) target(name string) (Target, bool) {
	i := slices.IndexFunc(r.Targets, func(t Target) bool { return t.Name == name })
	if i < 0 {
		return Target{}, false
	}
	return r.Targets[i], true
}

// setChange describes how the set of compared tests differs between two
// runs, "" when it is the same. Rates compare only within one set.
func setChange(prev, next Row) string {
	var added, removed int
	changed := false
	for _, t := range next.Targets {
		old, ok := prev.target(t.Name)
		if !ok {
			added++
		} else if old.Version != t.Version || old.Compared() != t.Compared() {
			changed = true
		}
	}
	for _, t := range prev.Targets {
		if _, ok := next.target(t.Name); !ok {
			removed++
		}
	}
	var parts []string
	if added > 0 {
		parts = append(parts, "+"+libraries(added))
	}
	if removed > 0 {
		parts = append(parts, "-"+libraries(removed))
	}
	if len(parts) == 0 && changed {
		return "tests changed"
	}
	return strings.Join(parts, ", ")
}

func libraries(n int) string {
	if n == 1 {
		return "1 library"
	}
	return fmt.Sprintf("%d libraries", n)
}

// readHistory reads JSON rows, one per line, ordered by commit time.
func readHistory(path string) ([]Row, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rows []Row
	n := 0
	for line := range bytes.Lines(b) {
		n++
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var r Row
		if err := json.Unmarshal(line, &r); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, n, err)
		}
		rows = append(rows, r)
	}
	slices.SortStableFunc(rows, func(a, b Row) int {
		if c := a.CommitTime.Compare(b.CommitTime); c != 0 {
			return c
		}
		return a.MeasuredAt.Compare(b.MeasuredAt)
	})
	for i := range rows {
		rows[i].at = rows[i].CommitTime
		// The same minigo runs again when only the libraries changed.
		if i > 0 && rows[i].Commit == rows[i-1].Commit {
			rows[i].at = rows[i].MeasuredAt
		}
	}
	slices.SortStableFunc(rows, func(a, b Row) int { return a.at.Compare(b.at) })
	return rows, nil
}
