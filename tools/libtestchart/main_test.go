package main

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func day(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

func row(d int, targets ...Target) Row {
	return Row{Commit: strings.Repeat("a", 40), at: day(d), CommitTime: day(d), Targets: targets}
}

func TestReadHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	const history = `{"commit":"b","commit_time":"2026-12-02T00:00:00Z","measured_at":"2026-12-02T18:00:00Z"}
{"commit":"b","commit_time":"2026-12-02T00:00:00Z","measured_at":"2026-12-03T18:00:00Z"}

{"commit":"a","commit_time":"2026-12-01T00:00:00Z","measured_at":"2026-12-05T00:00:00Z"}
`
	if err := os.WriteFile(path, []byte(history), 0o644); err != nil {
		t.Fatal(err)
	}
	rows, err := readHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.Commit+" "+r.at.Format("2006-01-02T15"))
	}
	// the second run of b must not sit on top of the first
	want := []string{"a 2026-12-01T00", "b 2026-12-02T00", "b 2026-12-03T18"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("rows (-want +got):\n%s", diff)
	}
}

func TestSetChange(t *testing.T) {
	a := Target{Name: "a", Version: "v1", Match: 9, Fail: 1}
	b := Target{Name: "b", Version: "v1", Match: 1}
	c := Target{Name: "c", Version: "v1", Match: 1}
	better := Target{Name: "a", Version: "v1", Match: 10, Unsupported: 3}
	newer := Target{Name: "a", Version: "v2", Match: 9, Fail: 1}
	larger := Target{Name: "a", Version: "v1", Match: 10, Fail: 1}
	for name, tt := range map[string]struct {
		prev, next []Target
		want       string
	}{
		"better result":   {[]Target{a, b}, []Target{better, b}, ""},
		"other order":     {[]Target{a, b}, []Target{b, a}, ""},
		"added":           {[]Target{a}, []Target{a, b, c}, "+2 libraries"},
		"removed":         {[]Target{a, b}, []Target{a}, "-1 library"},
		"replaced":        {[]Target{a, b}, []Target{a, c}, "+1 library, -1 library"},
		"new version":     {[]Target{a}, []Target{newer}, "tests changed"},
		"other test list": {[]Target{a}, []Target{larger}, "tests changed"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := setChange(Row{Targets: tt.prev}, Row{Targets: tt.next}); got != tt.want {
				t.Errorf("setChange = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSegmentsBreakWhereTheSetChanges(t *testing.T) {
	a := Target{Name: "a", Match: 9, Fail: 1}
	better := Target{Name: "a", Match: 10}
	b := Target{Name: "b", Match: 1, Fail: 9}
	var got []int
	for _, seg := range segments([]Row{row(1, a), row(2, better), row(3, better, b), row(4, better, b)}) {
		got = append(got, len(seg))
	}
	if diff := cmp.Diff([]int{2, 2}, got); diff != "" {
		t.Errorf("segment lengths (-want +got):\n%s", diff)
	}
}

func TestRenderSVGIsWellFormed(t *testing.T) {
	all := Target{Name: "a", Match: 10}
	none := Target{Name: "a", Stopped: 10}
	b := Target{Name: "b", Match: 1, Fail: 9}
	for name, rows := range map[string][]Row{
		"one row":       {row(1, all)},
		"nothing works": {row(1, none), row(9, none)},
		"no tests":      {row(1)},
		"set changes":   {row(1, all), row(5, all, b)},
	} {
		t.Run(name, func(t *testing.T) {
			svg := renderSVG(rows)
			if strings.Contains(svg, "NaN") || strings.Contains(svg, "Inf") {
				t.Errorf("non-finite coordinate:\n%s", svg)
			}
			d := xml.NewDecoder(strings.NewReader(svg))
			for {
				if _, err := d.Token(); errors.Is(err, io.EOF) {
					break
				} else if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestRenderHTMLEscapesAndCapsRuns(t *testing.T) {
	rows := make([]Row, 1000)
	for i := range rows {
		rows[i] = row(1, Target{Name: "<b>x", URL: "javascript:alert(1)", Match: 1})
	}
	page := renderHTML(rows)
	if strings.Contains(page, "<b>x") || strings.Contains(page, "javascript:") {
		t.Error("page holds unescaped library data")
	}
	if got := strings.Count(page, "/commit/"); got != tableRows {
		t.Errorf("table has %d runs, want %d", got, tableRows)
	}
}

func TestPercentRoundsDown(t *testing.T) {
	for v, want := range map[float64]string{100: "100.0%", 99.99: "99.9%", 98.5: "98.5%", 0: "0.0%"} {
		if got := percent(v); got != want {
			t.Errorf("percent(%v) = %s, want %s", v, got, want)
		}
	}
}
