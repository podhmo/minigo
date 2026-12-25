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

func TestParseHarness(t *testing.T) {
	const header = "VERDICT      TASK                      oracle_s  minigo_s    cold_s\n"
	t.Run("measured", func(t *testing.T) {
		var got Row
		if err := parseHarness([]byte(header+"DIFF         oapi-codegen-examples         7.10    271.42         -\n"), &got); err != nil {
			t.Fatal(err)
		}
		want := Row{Verdict: "DIFF", NativeSec: 7.1, MinigoSec: 271.42}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("row (-want +got):\n%s", diff)
		}
	})
	for name, out := range map[string]string{
		"setup failed":  header + "SETUP-FAIL   oapi-codegen-examples\n",
		"native failed": header + "ORACLE-FAIL  oapi-codegen-examples         0.01      0.01         -\n",
		"no line":       header,
	} {
		t.Run(name, func(t *testing.T) {
			if err := parseHarness([]byte(out), &Row{}); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestReadHistoryOrdersByCommitTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	const history = `{"commit":"new","commit_time":"2026-12-02T00:00:00Z"}

{"commit":"old","commit_time":"2026-12-01T00:00:00Z"}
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
		got = append(got, r.Commit)
	}
	if diff := cmp.Diff([]string{"old", "new"}, got); diff != "" {
		t.Errorf("order (-want +got):\n%s", diff)
	}
}

func TestPanels(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	rows := []Row{
		{CommitTime: day(1), Where: "local", ProbeSec: []float64{9, 1, 6}, BaselineProbeSec: []float64{3, 3, 4}},
		{CommitTime: day(2), Where: "ci", Verdict: "PASS", MinigoSec: 300, ProbeSec: []float64{2, 4}, BaselineProbeSec: []float64{3}},
		// a failing run has no comparable total and no probe
		{CommitTime: day(3), Where: "ci", Verdict: "TRAP", MinigoSec: 12},
	}
	var got [][]float64
	for _, p := range panels(rows) {
		var ys []float64
		for _, pt := range p.points {
			ys = append(ys, pt.y)
		}
		got = append(got, ys)
	}
	if diff := cmp.Diff([][]float64{{2, 1}, {300}}, got); diff != "" {
		t.Errorf("panels (-want +got):\n%s", diff)
	}

	// the failing row must stay visible in the table
	if page := renderHTML(rows); !strings.Contains(page, "<td>TRAP</td>") {
		t.Errorf("page lacks the failing row:\n%s", page)
	}
}

func TestRenderSVGIsWellFormed(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	one := Row{CommitTime: at, Where: "ci", Verdict: "PASS", MinigoSec: 300, ProbeSec: []float64{9}, BaselineProbeSec: []float64{9}}
	later := one
	later.CommitTime = at.AddDate(0, 0, 9)
	for name, rows := range map[string][]Row{"one row": {one}, "two rows": {one, later}} {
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

func TestRenderHTMLCapsTable(t *testing.T) {
	sha := strings.Repeat("a", 40)
	row := Row{Commit: sha, Baseline: sha, Where: "ci", Verdict: "PASS", MinigoSec: 300, NativeSec: 7,
		ProbeSec: []float64{9}, BaselineProbeSec: []float64{9}, CPU: "Intel(R) Xeon(R) Platinum 8370C CPU @ 2.80GHz"}
	rows := make([]Row, 1000)
	for i := range rows {
		rows[i] = row
	}
	page := renderHTML(rows)
	if got := strings.Count(page, "<tr><td>"); got != tableRows {
		t.Errorf("table has %d rows, want %d", got, tableRows)
	}
}

func TestNiceStep(t *testing.T) {
	for limit, want := range map[float64]float64{1: 0.2, 2.4: 0.5, 4.9: 1, 271: 100} {
		if got := niceStep(limit); got < want*0.999 || got > want*1.001 {
			t.Errorf("niceStep(%v) = %v, want %v", limit, got, want)
		}
	}
}
