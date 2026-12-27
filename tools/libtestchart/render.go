package main

import (
	"cmp"
	"fmt"
	"html"
	"math"
	"slices"
	"strings"
	"time"
)

const (
	svgWidth    = 900
	plotLeft    = 56
	plotRight   = 780 // leaves room for the last value's label
	panelHeight = 270
	plotTop     = 82 // within a panel, below title, note and set-change labels
	plotBottom  = 232
)

const pageStyle = `
  body { margin: 0; padding: 16px; background: #ffffff; color: #191919; font: 14px/1.5 system-ui, sans-serif }
  h2 { font-size: 15px; margin: 24px 0 8px } a { color: #2370cd }
  svg { display: block; width: 100%; height: auto }
  .scroll { overflow-x: auto } table { border-collapse: collapse; white-space: nowrap; font-size: 13px }
  th, td { padding: 4px 10px; text-align: left; border-bottom: 1px solid #e6e6e6 }
  .num { text-align: right; font-variant-numeric: tabular-nums }
  .bg { fill: #ffffff } .title { fill: #191919; font-size: 15px; font-weight: 600 }
  .text { fill: #666666; font-size: 12px } .value { fill: #191919; font-size: 13px; font-weight: 600 }
  .grid { stroke: #e6e6e6 } .change { stroke: #666666; stroke-width: 1.5; stroke-dasharray: 6 4 }
  .line { fill: none; stroke: #257de0; stroke-width: 2; stroke-linejoin: round; stroke-linecap: round }
  .dot { fill: #257de0; stroke: #ffffff; stroke-width: 2 }
  .all { fill: none; stroke: #8c8c8c; stroke-width: 2; stroke-linejoin: round; stroke-linecap: round }
  @media (prefers-color-scheme: dark) {
    .bg { fill: #191919 } .title, .value { fill: #efefef } .text { fill: #9c9c9c }
    .grid { stroke: #383838 } .change { stroke: #9c9c9c }
    body { background: #191919; color: #efefef } a { color: #6aabf1 } th, td { border-color: #383838 }
    .line { stroke: #338ced } .dot { fill: #338ced; stroke: #191919 }
  }
`

// plot maps values to the coordinates of one panel.
type plot struct {
	first, last time.Time
	low, high   float64
}

func (p plot) x(t time.Time) float64 {
	return plotLeft + (plotRight-plotLeft)*float64(t.Sub(p.first))/float64(p.last.Sub(p.first))
}

func (p plot) y(v float64) float64 {
	return plotBottom - (plotBottom-plotTop)*(v-p.low)/(p.high-p.low)
}

// segments splits the rows wherever the set of compared tests changed.
func segments(rows []Row) [][]Row {
	start := 0
	var segs [][]Row
	for i := range rows {
		if i > 0 && setChange(rows[i-1], rows[i]) != "" {
			segs = append(segs, rows[start:i])
			start = i
		}
	}
	return append(segs, rows[start:])
}

func renderSVG(rows []Row) string {
	first, last := rows[0].at, rows[len(rows)-1].at
	if !last.After(first) {
		// a lone point still needs an axis to sit on
		first, last = first.Add(-12*time.Hour), last.Add(12*time.Hour)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" role="img" aria-label="Public library tests that end under minigo as under go test" font-family="system-ui, sans-serif">`+"\n", svgWidth, 2*panelHeight)
	fmt.Fprintf(&b, `<rect class="bg" width="%d" height="%d"/>`+"\n<g>\n", svgWidth, 2*panelHeight)
	renderRates(&b, rows, first, last)
	fmt.Fprintf(&b, "</g>\n"+`<g transform="translate(0 %d)">`+"\n", panelHeight)
	renderCounts(&b, rows, first, last)
	b.WriteString("</g>\n</svg>\n")
	return b.String()
}

// renderRates draws one line per set of tests, so that a drop caused by new
// libraries is not read as a regression.
func renderRates(b *strings.Builder, rows []Row, first, last time.Time) {
	lowest := 100.0
	for _, r := range rows {
		lowest = min(lowest, r.Total().Rate())
	}
	low := max(0, 10*math.Floor((lowest-5)/10))
	p := plot{first, last, low, 100}
	fmt.Fprintf(b, `<text class="title" x="16" y="26">Tests with the same result as go test, %% of compared tests</text>`+"\n")
	fmt.Fprintf(b, `<text class="text" x="16" y="45">Higher is better. The axis starts at %.0f%%. The line breaks where the set of tests changes; compare rates within a line.</text>`+"\n", low)
	step := niceStep(100 - low)
	for v := 100.0; v > low-step/2; v -= step {
		p.gridline(b, v, fmt.Sprintf("%.0f%%", v))
	}
	p.dates(b)
	p.setChanges(b, rows)
	for _, seg := range segments(rows) {
		p.line(b, "line", seg, func(r Row) float64 { return r.Total().Rate() })
	}
	p.dots(b, rows, func(r Row) float64 { return r.Total().Rate() })
	p.endLabel(b, rows, rows[len(rows)-1].Total().Rate(), percent(rows[len(rows)-1].Total().Rate()))
}

func renderCounts(b *strings.Builder, rows []Row, first, last time.Time) {
	most := 1
	for _, r := range rows {
		most = max(most, r.Total().Compared())
	}
	step := max(1, niceStep(float64(most)))
	p := plot{first, last, 0, step * math.Ceil(float64(most)/step)}
	fmt.Fprintf(b, `<text class="title" x="16" y="26">Number of tests</text>`+"\n")
	fmt.Fprintf(b, `<line class="line" x1="16" x2="34" y1="41" y2="41"/><text class="text" x="40" y="45">same result as go test</text>`)
	fmt.Fprintf(b, `<line class="all" x1="190" x2="208" y1="41" y2="41"/><text class="text" x="214" y="45">all compared tests</text>`+"\n")
	for v := 0.0; v <= p.high+step/2; v += step {
		p.gridline(b, v, fmt.Sprintf("%.0f", v))
	}
	p.dates(b)
	p.setChanges(b, rows)
	for _, seg := range segments(rows) {
		p.line(b, "all", seg, func(r Row) float64 { return float64(r.Total().Compared()) })
		p.line(b, "line", seg, func(r Row) float64 { return float64(r.Total().Match) })
	}
	p.dots(b, rows, func(r Row) float64 { return float64(r.Total().Match) })
	newest := rows[len(rows)-1].Total()
	p.endLabel(b, rows, float64(newest.Match), fmt.Sprintf("%d of %d", newest.Match, newest.Compared()))
}

func (p plot) gridline(b *strings.Builder, v float64, label string) {
	fmt.Fprintf(b, `<line class="grid" x1="%d" x2="%d" y1="%.1f" y2="%.1f"/>`, plotLeft, plotRight, p.y(v), p.y(v))
	fmt.Fprintf(b, `<text class="text" x="%d" y="%.1f" text-anchor="end">%s</text>`+"\n", plotLeft-8, p.y(v)+4, label)
}

func (p plot) dates(b *strings.Builder) {
	const dates = 6
	previous := ""
	for i := range dates {
		t := p.first.Add(p.last.Sub(p.first) * time.Duration(i) / (dates - 1))
		label := t.Format("Jan 2")
		if label == previous {
			continue // the whole history is a few days long
		}
		previous = label
		fmt.Fprintf(b, `<text class="text" x="%.1f" y="%d" text-anchor="middle">%s</text>`+"\n", p.x(t), plotBottom+20, label)
	}
}

func (p plot) setChanges(b *strings.Builder, rows []Row) {
	free := math.Inf(-1) // where the next label may start
	for i := 1; i < len(rows); i++ {
		change := setChange(rows[i-1], rows[i])
		if change == "" {
			continue
		}
		x := p.x(rows[i].at)
		fmt.Fprintf(b, `<line class="change" x1="%.1f" x2="%.1f" y1="%d" y2="%d"><title>%s</title></line>`+"\n", x, x, plotTop-10, plotBottom, change)
		// The table names every change; a label that would overlap is left out.
		if width := 7 * float64(len(change)); x-width/2 >= free {
			fmt.Fprintf(b, `<text class="text" x="%.1f" y="%d" text-anchor="middle">%s</text>`+"\n", x, plotTop-15, change)
			free = x + width/2 + 8
		}
	}
}

func (p plot) line(b *strings.Builder, class string, rows []Row, value func(Row) float64) {
	coords := make([]string, len(rows))
	for i, r := range rows {
		coords[i] = fmt.Sprintf("%.1f,%.1f", p.x(r.at), p.y(value(r)))
	}
	if len(coords) == 1 {
		coords = append(coords, coords[0]) // a round cap makes it visible
	}
	fmt.Fprintf(b, `<polyline class="%s" points="%s"/>`+"\n", class, strings.Join(coords, " "))
}

func (p plot) dots(b *strings.Builder, rows []Row, value func(Row) float64) {
	for _, r := range rows {
		t := r.Total()
		title := fmt.Sprintf("%s (%s): %s, %d of %d tests in %s", short(r.Commit), r.at.Format("2006-01-02"),
			percent(t.Rate()), t.Match, t.Compared(), libraries(len(r.Targets)))
		fmt.Fprintf(b, `<circle class="dot" cx="%.1f" cy="%.1f" r="5"><title>%s</title></circle>`+"\n",
			p.x(r.at), p.y(value(r)), html.EscapeString(title))
	}
}

func (p plot) endLabel(b *strings.Builder, rows []Row, v float64, label string) {
	fmt.Fprintf(b, `<text class="value" x="%.1f" y="%.1f">%s</text>`+"\n", p.x(rows[len(rows)-1].at)+10, p.y(v)+4, label)
}

// percent rounds down, so that 100% means every test.
func percent(v float64) string { return fmt.Sprintf("%.1f%%", math.Floor(v*10+1e-9)/10) }

// niceStep is the smallest 1, 2 or 5 times a power of ten that reaches limit
// in at most five steps.
func niceStep(limit float64) float64 {
	pow := math.Pow(10, math.Floor(math.Log10(limit/5)))
	for _, m := range []float64{1, 2, 5} {
		if limit <= 5*m*pow {
			return m * pow
		}
	}
	return 10 * pow
}

// tableRows bounds the page: GitHub keeps every version of an artifact, and
// large ones with many versions have failed to render.
const tableRows = 40

// renderHTML draws the page without scripts: the sandbox issue artifacts are
// shown in restricts them.
func renderHTML(rows []Row) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Public library tests under minigo</title>
<style>%s</style>
<body>
%s
<ul>
<li>The tests of pinned public libraries run under <code>go test</code> and <code>minigo test</code>. A test counts as the same when it and all its subtests end the same way.</li>
<li>This is not code coverage. Examples and fuzz targets are not compared, because <code>minigo test</code> does not run them.</li>
</ul>
`, pageStyle, renderSVG(rows))
	renderLibraries(&b, rows)
	renderRuns(&b, rows)
	b.WriteString(`<p>Raw data: <a href="https://github.com/podhmo/minigo/blob/libtests-data/history.jsonl">history.jsonl</a>. Every differing test: <a href="https://github.com/podhmo/minigo/tree/libtests-data">libtests-data</a></p>
</body>
</html>
`)
	return b.String()
}

// renderLibraries lists the libraries of the newest run, lowest rate first,
// each against its own first run.
func renderLibraries(b *strings.Builder, rows []Row) {
	newest := rows[len(rows)-1]
	targets := slices.SortedStableFunc(slices.Values(newest.Targets), func(x, y Target) int {
		return cmp.Compare(x.Rate(), y.Rate())
	})
	fmt.Fprintf(b, `<h2>Libraries at %s</h2>
<div class="scroll"><table>
<tr><th>Library</th><th>Version</th><th class="num">Same</th><th class="num">Compared</th><th class="num">Rate</th><th class="num">First rate</th><th>First run</th><th class="num">Failed</th><th class="num">Stopped</th><th class="num">Not compared</th></tr>
`, html.EscapeString(short(newest.Commit)))
	for _, t := range targets {
		i := slices.IndexFunc(rows, func(r Row) bool { _, ok := r.target(t.Name); return ok })
		first, _ := rows[i].target(t.Name)
		name := html.EscapeString(t.Name)
		if strings.HasPrefix(t.URL, "https://") {
			name = fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(t.URL), name)
		}
		fmt.Fprintf(b, `<tr><td>%s</td><td>%s</td><td class="num">%d</td><td class="num">%d</td><td class="num">%s</td><td class="num">%s</td><td>%s</td><td class="num">%d</td><td class="num">%d</td><td class="num">%d</td></tr>`+"\n",
			name, html.EscapeString(t.Version), t.Match, t.Compared(), percent(t.Rate()), percent(first.Rate()),
			rows[i].at.Format("2006-01-02"), t.Fail, t.Stopped, t.Unsupported)
	}
	b.WriteString("</table></div>\n")
}

func renderRuns(b *strings.Builder, rows []Row) {
	b.WriteString(`<h2>Runs</h2>
<div class="scroll"><table>
<tr><th>Commit</th><th>Commit date (UTC)</th><th class="num">Libraries</th><th class="num">Same</th><th class="num">Compared</th><th class="num">Rate</th><th>Set of tests</th></tr>
`)
	oldest := max(0, len(rows)-tableRows)
	for i := len(rows) - 1; i >= oldest; i-- {
		r, t := rows[i], rows[i].Total()
		change := ""
		if i > 0 {
			change = setChange(rows[i-1], r)
		}
		fmt.Fprintf(b, `<tr><td><a href="https://github.com/podhmo/minigo/commit/%s">%s</a></td><td>%s</td><td class="num">%d</td><td class="num">%d</td><td class="num">%d</td><td class="num">%s</td><td>%s</td></tr>`+"\n",
			html.EscapeString(r.Commit), html.EscapeString(short(r.Commit)), r.CommitTime.UTC().Format("2006-01-02 15:04"),
			len(r.Targets), t.Match, t.Compared(), percent(t.Rate()), change)
	}
	fmt.Fprintf(b, "</table></div>\n<p>%d of %d runs.</p>\n", len(rows)-oldest, len(rows))
}

func short(sha string) string { return sha[:min(7, len(sha))] }
