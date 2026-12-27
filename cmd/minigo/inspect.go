package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/navigate"
	"github.com/podhmo/minigo/resolve"
)

// errInspect reports that some argument had no answer; writeInspect has
// already printed why.
var errInspect = errors.New("inspect: not everything was found")

// inspectOutput is the --json form of every minigo inspect command.
type inspectOutput struct {
	Results []any    `json:"results"` // *navigate.File, *navigate.Decl, *navigate.Package, *navigate.Refs or *navigate.Impls
	Total   *int     `json:"total,omitempty"`
	Notes   []string `json:"notes,omitempty"`
	Errors  []string `json:"errors,omitempty"`
}

func inspect(_ context.Context, args []string) error {
	if len(args) == 0 {
		return usageErrorf("missing command: outline, def, doc, symbols, refs or impl")
	}
	if isHelpFlag(args[0]) {
		return errHelp
	}
	cmd := args[0]
	switch cmd {
	case "outline", "def", "doc", "symbols", "refs", "impl":
	default:
		return usageErrorf("unknown command %q: want outline, def, doc, symbols, refs or impl", cmd)
	}
	limit, limitSet, asJSON := 50, false, false
	in := ""
	var tags, rest []string
	var also [][]string // the tags of each --also-tags
	for args = args[1:]; len(args) > 0; args = args[1:] {
		flag, value, inline := strings.Cut(args[0], "=")
		if !strings.HasPrefix(flag, "-") {
			rest = append(rest, args[0])
			continue
		}
		name := "--" + strings.TrimLeft(flag, "-")
		if name == "--limit" || name == "--tags" || name == "--also-tags" || name == "--in" {
			if !inline {
				if len(args) < 2 {
					return usageErrorf("%s requires a value", name)
				}
				args = args[1:]
				value = args[0]
			}
		} else if inline {
			return usageErrorf("unknown flag %q", args[0])
		}
		switch {
		case isHelpFlag(flag):
			return errHelp
		case name == "--json":
			asJSON = true
		case name == "--tags":
			tags = append(tags, splitTags(value)...)
		case name == "--also-tags":
			more := splitTags(value)
			if len(more) == 0 {
				return usageErrorf("--also-tags requires a tag list")
			}
			also = append(also, more)
		case name == "--in":
			if value == "" {
				return usageErrorf("--in requires a package")
			}
			in = value
		case name == "--limit":
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return usageErrorf("--limit: want a number of matches, got %q", value)
			}
			limit, limitSet = n, true
		default:
			return usageErrorf("unknown flag %q", args[0])
		}
	}
	switch {
	case limitSet && cmd != "symbols" && cmd != "refs" && cmd != "impl":
		return usageErrorf("--limit applies to symbols, refs and impl only")
	case also != nil && cmd != "symbols" && cmd != "refs" && cmd != "impl":
		return usageErrorf("--also-tags applies to symbols, refs and impl only: %s takes --tags", cmd)
	case in != "" && cmd == "outline":
		if len(rest) == 0 {
			rest = []string{in}
		}
		if len(tags) > 0 {
			rest = append(rest, "--tags", strings.Join(tags, ","))
		}
		if asJSON {
			rest = append(rest, "--json")
		}
		return usageErrorf("--in does not apply to outline, which takes the package itself: minigo inspect outline %s", strings.Join(rest, " "))
	case cmd == "symbols" && (len(rest) != 1 || rest[0] == ""):
		return usageErrorf("symbols takes exactly one text to search for")
	case len(rest) == 0:
		return usageErrorf("%s: missing argument", cmd)
	}

	// The syntax trees live until the process ends, so collecting garbage
	// only takes time. This block is never written to and so takes no
	// memory, but the collector starts at twice its size.
	ballast := make([]byte, 256<<20)
	defer runtime.KeepAlive(ballast)

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	var builds navigate.Union
	for _, more := range append([][]string{nil}, also...) {
		nav, err := navigate.New(cwd, resolve.BuildConfig{Tags: slices.Concat(tags, more)})
		if err != nil {
			return err
		}
		if in != "" {
			if err := nav.In(in); err != nil {
				return writeInspect(os.Stdout, os.Stderr, cmd, &inspectOutput{Errors: []string{"--in: " + err.Error()}}, asJSON)
			}
		}
		builds = append(builds, nav)
	}
	nav := builds[0] // for the commands that --also-tags does not apply to
	var out inspectOutput
	add := func(n int, at func(int) any, err error) {
		if err != nil {
			out.Errors = append(out.Errors, err.Error()+joined(rest, err))
			return
		}
		for i := range n {
			out.Results = append(out.Results, at(i))
		}
	}
	cut := func(shown, total int, what string) {
		if shown < total {
			out.Notes = append(out.Notes, fmt.Sprintf("showing %d of %d %s; raise --limit to see the rest", shown, total, what))
		}
	}
	switch cmd {
	case "outline":
		for _, ref := range rest {
			fs, err := nav.Outline(ref)
			add(len(fs), func(i int) any { return fs[i] }, err)
		}
	case "def":
		for _, sym := range rest {
			ds, err := nav.Def(sym)
			add(len(ds), func(i int) any { return ds[i] }, err)
		}
	case "doc":
		nav.Bound = minigo.NewEngine(cwd).BoundSymbols
		for _, ref := range rest {
			p, ds, err := nav.Doc(ref)
			if p != nil {
				out.Results = append(out.Results, p)
			}
			add(len(ds), func(i int) any { return ds[i] }, err)
		}
	case "refs":
		for _, sym := range rest {
			r, err := builds.Refs(sym, limit)
			add(1, func(int) any { return r }, err)
			if err == nil {
				cut(len(r.Refs), r.Total, "references to "+r.Symbol)
				cut(len(r.Via), r.ViaTotal, "calls of "+r.Symbol+" through an interface")
			}
		}
	case "impl":
		for _, sym := range rest {
			r, err := builds.Impl(sym, limit)
			add(1, func(int) any { return r }, err)
			if err == nil {
				cut(len(r.Types), r.Total, "implementations of "+r.Symbol)
			}
		}
	case "symbols":
		ds, total, err := builds.Symbols(rest[0], limit)
		add(len(ds), func(i int) any { return ds[i] }, err)
		out.Total = &total
		if len(ds) < total {
			out.Notes = append(out.Notes, fmt.Sprintf("showing %d of %d matches; narrow the text or raise --limit", len(ds), total))
		}
		if err == nil && total == 0 {
			out.Errors = append(out.Errors, fmt.Sprintf("no symbol contains %q", rest[0]))
		}
	}
	// Once def found everything, what was not read no longer matters.
	if cmd != "def" || len(out.Errors) > 0 {
		out.Notes = append(out.Notes, builds.Notes()...)
	}
	return writeInspect(os.Stdout, os.Stderr, cmd, &out, asJSON)
}

// joined suggests the one symbol that args may have been meant as when err
// is about a package: refs ./store Store.Get, written like minigo run.
func joined(args []string, err error) string {
	pe, ok := errors.AsType[*navigate.PackageError](err)
	if !ok {
		return ""
	}
	i := slices.Index(args, pe.Ref) + 1
	if i == 0 || i == len(args) || strings.ContainsAny(args[i], "/()") {
		return ""
	}
	return fmt.Sprintf(", such as %s.%s", pe.Ref, args[i])
}

func writeInspect(stdout, stderr io.Writer, cmd string, out *inspectOutput, asJSON bool) error {
	if asJSON {
		if out.Results == nil {
			out.Results = []any{}
		}
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			return err
		}
	} else {
		var b strings.Builder
		for i, r := range out.Results {
			if i > 0 && cmd != "symbols" {
				b.WriteByte('\n')
			}
			switch r := r.(type) {
			case *navigate.File:
				writeOutline(&b, r)
			case *navigate.Package:
				writePackageDoc(&b, r)
			case *navigate.Refs:
				writeRefs(&b, r)
			case *navigate.Impls:
				writeImpls(&b, r)
			case *navigate.Decl:
				switch cmd {
				case "def":
					fmt.Fprintf(&b, "%s:%d-%d: %s\n%s\n", r.File, r.SourceLine, r.EndLine, r.Symbol, r.Source)
				case "doc":
					writeDoc(&b, r)
				default:
					fmt.Fprintf(&b, "%s:%d:%d: %s  %s\n", r.File, r.Line, r.Column, r.Symbol, r.Signature)
				}
			}
		}
		if _, err := io.WriteString(stdout, b.String()); err != nil {
			return err
		}
		for _, s := range out.Notes {
			fmt.Fprintln(stderr, "note:", s)
		}
		for _, s := range out.Errors {
			fmt.Fprintln(stderr, "minigo inspect:", s)
		}
	}
	if len(out.Errors) > 0 {
		return errInspect
	}
	return nil
}

func writeRefs(b *strings.Builder, r *navigate.Refs) {
	fmt.Fprintf(b, "%s: %d reference(s)\n", r.Symbol, r.Total)
	line := func(ref *navigate.Ref) {
		fmt.Fprintf(b, "%s:%d:%d: %s", ref.File, ref.Line, ref.Column, ref.Text)
		if ref.In != "" {
			fmt.Fprintf(b, "  [in %s]", ref.In[strings.LastIndex(ref.In, "/")+1:])
		}
		b.WriteByte('\n')
	}
	for _, ref := range r.Refs {
		line(ref)
	}
	if len(r.Via) > 0 {
		fmt.Fprintf(b, "through an interface: %d call(s) that may reach it\n", r.ViaTotal)
	}
	for _, ref := range r.Via {
		line(ref)
		fmt.Fprintf(b, "    %s\n", ref.Interface)
	}
	if len(r.Undecided) > 0 {
		fmt.Fprintf(b, "undecided: %d place(s) use the name in a way that could not be resolved\n", len(r.Undecided))
	}
	for _, ref := range r.Undecided {
		line(ref)
		fmt.Fprintf(b, "    %s\n", ref.Reason)
	}
	if len(r.Alike) > 0 {
		fmt.Fprintf(b, "not (fully) covered above: %d other method(s) with this name and signature; run refs on those your change affects\n", len(r.Alike))
	}
	const most = 20 // String or Close may have many
	for i, d := range r.Alike {
		if i == most {
			fmt.Fprintf(b, "... and %d more; --json lists all\n", len(r.Alike)-most)
			break
		}
		fmt.Fprintf(b, "%s:%d:%d: %s\n", d.File, d.Line, d.Column, d.Symbol)
	}
}

func writeImpls(b *strings.Builder, r *navigate.Impls) {
	fmt.Fprintf(b, "%s: %d implementation(s)\n", r.Symbol, r.Total)
	line := func(i *navigate.Impl) {
		star := ""
		if i.Pointer {
			star = "*"
		}
		fmt.Fprintf(b, "%s:%d:%d: %s%s  %s\n", i.File, i.Line, i.Column, star, i.Symbol, i.Signature)
	}
	for _, i := range r.Types {
		line(i)
	}
	if len(r.Undecided) > 0 {
		fmt.Fprintf(b, "undecided: %d type(s) may implement it\n", len(r.Undecided))
	}
	for _, i := range r.Undecided {
		line(i)
		fmt.Fprintf(b, "    %s\n", i.Reason)
	}
}

func writeOutline(b *strings.Builder, f *navigate.File) {
	fmt.Fprintf(b, "%s: package %s\n", f.File, f.Package)
	for _, d := range f.Decls {
		fmt.Fprintf(b, "  %d-%d: %s\n", d.Line, d.EndLine, d.Signature)
		for _, m := range d.Members {
			fmt.Fprintf(b, "    %d-%d: %s\n", m.Line, m.EndLine, m.Signature)
		}
	}
}

func writeDoc(b *strings.Builder, d *navigate.Decl) {
	fmt.Fprintf(b, "%s:%d:%d: %s\n%s\n", d.File, d.Line, d.Column, d.Symbol, d.Signature)
	if d.Binding != "" {
		fmt.Fprintf(b, "minigo: %s\n", d.Binding)
	}
	writeIndented(b, d.Doc)
	if len(d.Members) > 0 {
		b.WriteByte('\n')
	}
	for _, m := range d.Members {
		writeMember(b, m)
	}
}

func writePackageDoc(b *strings.Builder, p *navigate.Package) {
	fmt.Fprintf(b, "%s: package %s // import %q\n", p.Dir, p.Name, p.Path)
	if p.Binding != "" {
		fmt.Fprintf(b, "minigo: %s\n", p.Binding)
	}
	writeIndented(b, p.Doc)
	b.WriteByte('\n')
	for _, d := range p.Decls {
		writeMember(b, d)
	}
	if p.Unexported > 0 {
		fmt.Fprintf(b, "(%d unexported not listed)\n", p.Unexported)
	}
}

func writeMember(b *strings.Builder, d *navigate.Decl) {
	b.WriteString(d.Signature)
	if d.Binding == navigate.BindingMissing {
		b.WriteString("  [missing in minigo]")
	}
	b.WriteByte('\n')
	writeIndented(b, d.Doc)
}

func writeIndented(b *strings.Builder, text string) {
	if text == "" {
		return
	}
	for line := range strings.Lines(text) {
		if strings.TrimSpace(line) != "" {
			b.WriteString("    ")
		}
		b.WriteString(line)
	}
	b.WriteByte('\n')
}
