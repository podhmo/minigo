package main

import (
	"flag"
	"fmt"
	"html"
	"io"
	"math"
	"slices"
	"strings"
	"time"
)

func htmlCommand(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("html", flag.ContinueOnError)
	history := fs.String("history", "history.jsonl", "accumulated rows, one JSON object per line")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rows, err := readHistory(*history)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return fmt.Errorf("%s has no rows", *history)
	}
	_, err = io.WriteString(stdout, renderHTML(rows))
	return err
}

type point struct {
	at    time.Time
	y     float64
	label string // the commit, for the hover text
}

// panel is one chart of the SVG; the panels share the time axis.
type panel struct {
	title, note string
	unit        string
	reference   float64 // dashed line, 0 for none
	refLabel    string
	points      []point
}

const (
	svgWidth    = 900
	plotLeft    = 56
	plotRight   = 830 // leaves room for the last value's label
	panelHeight = 250
	plotTop     = 62 // within a panel, below title and note
	plotBottom  = 212
)

// panels picks what each chart shows. The ratio holds across machines; the
// totals do not, so only CI rows enter that chart.
func panels(rows []Row) []panel {
	ratio := panel{
		title:     "One generate line, relative to the baseline commit",
		note:      "Lower is faster. Both binaries run alternately on the same machine, so its speed cancels out.",
		unit:      "x",
		reference: 1,
		refLabel:  "baseline 1.0x",
	}
	total := panel{
		title: "All generate lines of oapi-codegen's examples, wall time on CI",
		note:  "Lower is faster. Runner speed varies between runs; trust the ratio for small changes.",
		unit:  "s",
	}
	for _, r := range rows {
		if y := r.Ratio(); y > 0 {
			ratio.points = append(ratio.points, point{r.CommitTime, y, short(r.Commit)})
		}
		if r.Where == "ci" && r.Verdict == "PASS" {
			total.points = append(total.points, point{r.CommitTime, r.MinigoSec, short(r.Commit)})
		}
	}
	return slices.DeleteFunc([]panel{ratio, total}, func(p panel) bool { return len(p.points) == 0 })
}

const pageStyle = `
  body { margin: 0; padding: 16px; background: #ffffff; color: #191919; font: 14px/1.5 system-ui, sans-serif }
  svg { display: block; width: 100%; height: auto } a { color: #2370cd }
  .scroll { overflow-x: auto } table { border-collapse: collapse; white-space: nowrap; font-size: 13px }
  th, td { padding: 4px 10px; text-align: left; border-bottom: 1px solid #e6e6e6 } .num { text-align: right }
  .bg { fill: #ffffff } .title { fill: #191919; font-size: 15px; font-weight: 600 }
  .text { fill: #666666; font-size: 12px } .value { fill: #191919; font-size: 13px; font-weight: 600 }
  .grid { stroke: #e6e6e6 } .ref { stroke: #666666; stroke-width: 1.5; stroke-dasharray: 6 4 }
  .line { fill: none; stroke: #257de0; stroke-width: 2; stroke-linejoin: round; stroke-linecap: round }
  .dot { fill: #257de0; stroke: #ffffff; stroke-width: 2 }
  @media (prefers-color-scheme: dark) {
    .bg { fill: #191919 } .title, .value { fill: #efefef } .text { fill: #9c9c9c }
    .grid { stroke: #383838 } .ref { stroke: #9c9c9c }
    body { background: #191919; color: #efefef } a { color: #6aabf1 } th, td { border-color: #383838 }
    .line { stroke: #338ced } .dot { fill: #338ced; stroke: #191919 }
  }
`

func renderSVG(rows []Row) string {
	ps := panels(rows)
	first, last := rows[0].CommitTime, rows[len(rows)-1].CommitTime
	if !last.After(first) {
		// a lone point still needs an axis to sit on
		first, last = first.Add(-12*time.Hour), last.Add(12*time.Hour)
	}
	height := len(ps) * panelHeight
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" role="img" aria-label="oapi-codegen run time under minigo" font-family="system-ui, sans-serif">`+"\n", svgWidth, height)
	fmt.Fprintf(&b, `<rect class="bg" width="%d" height="%d"/>`+"\n", svgWidth, height)
	for i, p := range ps {
		fmt.Fprintf(&b, `<g transform="translate(0 %d)">`+"\n", i*panelHeight)
		p.render(&b, first, last)
		b.WriteString("</g>\n")
	}
	b.WriteString("</svg>\n")
	return b.String()
}

func (p panel) render(b *strings.Builder, first, last time.Time) {
	peak := slices.MaxFunc(p.points, func(a, b point) int {
		if a.y < b.y {
			return -1
		} else if a.y > b.y {
			return 1
		}
		return 0
	})
	step := niceStep(max(peak.y, p.reference))
	top := step * math.Ceil(max(peak.y, p.reference)*1.05/step)
	x := func(t time.Time) float64 {
		return plotLeft + (plotRight-plotLeft)*float64(t.Sub(first))/float64(last.Sub(first))
	}
	y := func(v float64) float64 { return plotBottom - (plotBottom-plotTop)*v/top }

	fmt.Fprintf(b, `<text class="title" x="16" y="26">%s</text>`+"\n", p.title)
	fmt.Fprintf(b, `<text class="text" x="16" y="45">%s</text>`+"\n", p.note)
	for v := 0.0; v <= top+step/2; v += step {
		fmt.Fprintf(b, `<line class="grid" x1="%d" x2="%d" y1="%.1f" y2="%.1f"/>`, plotLeft, plotRight, y(v), y(v))
		fmt.Fprintf(b, `<text class="text" x="%d" y="%.1f" text-anchor="end">%s</text>`+"\n", plotLeft-8, y(v)+4, tick(v, step)+p.unit)
	}
	const dates = 6
	for i := range dates {
		t := first.Add(last.Sub(first) * time.Duration(i) / (dates - 1))
		fmt.Fprintf(b, `<text class="text" x="%.1f" y="%d" text-anchor="middle">%s</text>`+"\n", x(t), plotBottom+20, t.Format("Jan 2"))
	}
	if p.reference > 0 {
		fmt.Fprintf(b, `<line class="ref" x1="%d" x2="%d" y1="%.1f" y2="%.1f"/>`, plotLeft, plotRight, y(p.reference), y(p.reference))
		fmt.Fprintf(b, `<text class="text" x="%d" y="%.1f" text-anchor="end">%s</text>`+"\n", plotRight-14, y(p.reference)+16, p.refLabel)
	}
	coords := make([]string, len(p.points))
	for i, pt := range p.points {
		coords[i] = fmt.Sprintf("%.1f,%.1f", x(pt.at), y(pt.y))
	}
	fmt.Fprintf(b, `<polyline class="line" points="%s"/>`+"\n", strings.Join(coords, " "))
	for _, pt := range p.points {
		fmt.Fprintf(b, `<circle class="dot" cx="%.1f" cy="%.1f" r="5"><title>%s</title></circle>`+"\n",
			x(pt.at), y(pt.y), html.EscapeString(fmt.Sprintf("%s (%s): %s", pt.label, pt.at.Format("2006-01-02"), p.format(pt.y))))
	}
	// label only the newest value and the peak; the hover text and the table have the rest
	newest := p.points[len(p.points)-1]
	fmt.Fprintf(b, `<text class="value" x="%.1f" y="%.1f">%s</text>`+"\n", x(newest.at)+10, y(newest.y)+4, p.format(newest.y))
	if x(newest.at)-x(peak.at) > 50 {
		fmt.Fprintf(b, `<text class="value" x="%.1f" y="%.1f" text-anchor="middle">%s</text>`+"\n", x(peak.at), y(peak.y)-10, p.format(peak.y))
	}
}

func (p panel) format(v float64) string {
	if p.unit == "s" {
		return fmt.Sprintf("%.0fs", v)
	}
	return fmt.Sprintf("%.2f%s", v, p.unit)
}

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

func tick(v, step float64) string {
	decimals := max(0, int(math.Ceil(-math.Log10(step)-1e-9)))
	return fmt.Sprintf("%.*f", decimals, v)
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
<title>oapi-codegen run time under minigo</title>
<style>%s</style>
<body>
%s<ul>
<li><b>Ratio</b>: one generate line (petstore-expanded/strict) against a fixed baseline commit, medians of interleaved runs. Above 1x is slower than the baseline.</li>
<li><b>All lines</b>: wall time of every generate line in oapi-codegen's examples. It depends on the machine.</li>
<li><b>Verdict</b>: PASS when every generated file matches native Go.</li>
</ul>
<div class="scroll"><table>
<tr><th>Commit</th><th>Commit date (UTC)</th><th>Verdict</th><th class="num">Ratio</th><th class="num">Probe</th><th class="num">Baseline probe</th><th class="num">All lines</th><th class="num">Native</th><th>Where</th></tr>
`, pageStyle, renderSVG(rows))
	shown := rows[max(0, len(rows)-tableRows):]
	for _, r := range slices.Backward(shown) {
		ratio, probe, base, total, native := "-", "-", "-", "-", "-"
		if r.Ratio() > 0 {
			ratio = fmt.Sprintf("%.2fx", r.Ratio())
			probe = fmt.Sprintf("%.2fs", median(r.ProbeSec))
			base = fmt.Sprintf("%.2fs (%s)", median(r.BaselineProbeSec), short(r.Baseline))
		}
		verdict := "not run"
		if r.Verdict != "" {
			verdict = r.Verdict
			total = fmt.Sprintf("%.0fs", r.MinigoSec)
			native = fmt.Sprintf("%.0fs", r.NativeSec)
		}
		fmt.Fprintf(&b, `<tr><td><a href="https://github.com/podhmo/minigo/commit/%s">%s</a></td><td>%s</td><td>%s</td>`,
			html.EscapeString(r.Commit), html.EscapeString(short(r.Commit)), r.CommitTime.Format("2006-01-02 15:04"), html.EscapeString(verdict))
		for _, v := range []string{ratio, probe, base, total, native} {
			fmt.Fprintf(&b, `<td class="num">%s</td>`, html.EscapeString(v))
		}
		fmt.Fprintf(&b, "<td>%s</td></tr>\n", html.EscapeString(r.Where))
	}
	fmt.Fprintf(&b, `</table></div>
<p>%d of %d rows. Raw data: <a href="https://github.com/podhmo/minigo/blob/bench-data/history.jsonl">history.jsonl</a></p>
</body>
</html>
`, len(shown), len(rows))
	return b.String()
}

func short(sha string) string { return sha[:min(7, len(sha))] }
