package repl

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/runtime"
)

func candNames(cands []Candidate) []string {
	out := make([]string, len(cands))
	for i, c := range cands {
		out[i] = c.Name
	}
	sort.Strings(out)
	return out
}

func evalLines(t *testing.T, r *REPL, lines ...string) {
	t.Helper()
	ctx := context.Background()
	for _, line := range lines {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
}

func hasCand(cands []Candidate, name string) bool {
	for _, c := range cands {
		if c.Name == name {
			return true
		}
	}
	return false
}

func requireCands(t *testing.T, cands []Candidate, line string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !hasCand(cands, w) {
			t.Fatalf("%s missing in %q -> %v", w, line, candNames(cands))
		}
	}
}

func TestCompleteBareNames(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	// builtins and keywords are in scope before anything is declared
	if !hasCand(r.Complete("printl"), "println") {
		t.Fatalf("println missing: %v", candNames(r.Complete("printl")))
	}
	if !hasCand(r.Complete("fu"), "func") {
		t.Fatalf("func keyword missing: %v", candNames(r.Complete("fu")))
	}
	if !hasCand(r.Complete(""), "string") {
		t.Fatalf("builtin type missing: %v", candNames(r.Complete(""))[:20])
	}

	if _, err := r.EvalLine(ctx, "x := 42"); err != nil {
		t.Fatalf("EvalLine: %v", err)
	}
	cands := r.Complete("x")
	if !hasCand(cands, "x") {
		t.Fatalf("x missing: %v", candNames(cands))
	}
	var xc Candidate
	for _, c := range cands {
		if c.Name == "x" {
			xc = c
		}
	}
	if xc.Kind != CandVar {
		t.Fatalf("x kind = %q, want var", xc.Kind)
	}
}

func TestCompletePackage(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	if _, err := r.EvalLine(ctx, `import "strings"`); err != nil {
		t.Fatalf("EvalLine: %v", err)
	}
	cands := r.Complete("strings.")
	for _, want := range []string{"Builder", "Contains", "NewReader", "TrimSpace"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in strings. -> %v", want, candNames(cands))
		}
	}
	// prefix filtering
	cands = r.Complete("strings.New")
	for _, c := range cands {
		if c.Name[:3] != "New" {
			t.Fatalf("unfiltered candidate %q", c.Name)
		}
	}
	if !hasCand(cands, "NewReader") {
		t.Fatalf("NewReader missing: %v", candNames(cands))
	}
	// `fn*` adapter builtins carry a Target: Detail renders the
	// reflect signature.
	cands = r.Complete("strings.")
	var found bool
	for _, c := range cands {
		if c.Name == "Compare" {
			found = true
			if diff := cmp.Diff("func(string, string) int", c.Detail); diff != "" {
				t.Fatalf("Compare Detail diff (-want +got):\n%s", diff)
			}
		}
	}
	if !found {
		t.Fatal("Compare missing")
	}
}

func TestCompleteStructAndMethods(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	for _, line := range []string{
		`type Pair struct { A int; B string }`,
		`func (p Pair) Sum() string { return p.B }`,
		`var p Pair`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	cands := r.Complete("p.")
	for _, want := range []string{"A", "B", "Sum"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in p. -> %v", want, candNames(cands))
		}
	}
	// the type name itself selects its methods too (method expressions)
	cands = r.Complete("Pair.")
	if !hasCand(cands, "Sum") {
		t.Fatalf("Sum missing in Pair. -> %v", candNames(cands))
	}
	if hasCand(cands, "A") {
		t.Fatalf("field A unexpectedly in Pair. -> %v", candNames(cands))
	}
}

func TestCompleteNamedBasic(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	for _, line := range []string{
		`type MyInt int`,
		`func (m MyInt) Double() int { return int(m) * 2 }`,
		`var m MyInt`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	if !hasCand(r.Complete("m."), "Double") {
		t.Fatalf("Double missing in m. -> %v", candNames(r.Complete("m.")))
	}
	if !hasCand(r.Complete("MyInt."), "Double") {
		t.Fatalf("Double missing in MyInt. -> %v", candNames(r.Complete("MyInt.")))
	}
}

func TestCompleteEnumMembers(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	for _, line := range []string{
		`type Color int`,
		`const Red Color = 1`,
		`const Blue Color = 2`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	cands := r.Complete("Color.")
	for _, want := range []string{"Red", "Blue"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in Color. -> %v", want, candNames(cands))
		}
	}

	// a var stamped with the typedef is not a type member — enum
	// candidates come from read-only const cells only.
	if _, err := r.EvalLine(ctx, `var Cur Color`); err != nil {
		t.Fatalf("EvalLine: %v", err)
	}
	if hasCand(r.Complete("Color."), "Cur") {
		t.Fatalf("var leaked into Color. -> %v", candNames(r.Complete("Color.")))
	}
}

func TestCompleteDefinedType(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	for _, line := range []string{
		`type Base struct { X int }`,
		`func (b Base) M() int { return b.X }`,
		`type Copy Base`,
		`func (c Copy) Own() int { return 1 }`,
		`var c2 Copy = Copy{9}`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	// `type A B` shares B's storage: the inner struct's decl answers the
	// field layout, but its method set is not inherited — c2.M traps.
	cands := r.Complete("c2.")
	for _, want := range []string{"X", "Own"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in c2. -> %v", want, candNames(cands))
		}
	}
	if hasCand(cands, "M") {
		t.Fatalf("inherited M leaked into c2. -> %v", candNames(cands))
	}
	cands = r.Complete("Copy.")
	if !hasCand(cands, "Own") {
		t.Fatalf("Own missing in Copy. -> %v", candNames(cands))
	}
	if hasCand(cands, "M") {
		t.Fatalf("inherited M leaked into Copy. -> %v", candNames(cands))
	}
}

func TestCompleteNamedSliceElement(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	for _, line := range []string{
		`import "./inspectpkg"`,
		`type Users []inspectpkg.User`,
		`type W struct { Items Users }`,
		`u := inspectpkg.User{}`,
		`w := W{Items: Users{u}}`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	// a field of `type T []E` stores a Named-wrapped Slice — indexing
	// unwraps through the tag to reach the elements.
	cands := r.Complete("w.Items[0].")
	for _, want := range []string{"Name", "Greet"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in w.Items[0]. -> %v", want, candNames(cands))
		}
	}
}

func TestCompleteMethodExprValueSet(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	for _, line := range []string{
		`type Pair struct { A int; B string }`,
		`func (p Pair) Sum() string { return p.B }`,
		`func (p *Pair) SetB(s string) { p.B = s }`,
		`var p Pair`,
		`var pp *Pair`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	// addressable variables take the whole method set…
	cands := r.Complete("p.")
	for _, want := range []string{"Sum", "SetB"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in p. -> %v", want, candNames(cands))
		}
	}
	cands = r.Complete("pp.")
	for _, want := range []string{"Sum", "SetB"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in pp. -> %v", want, candNames(cands))
		}
	}
	// …but `T.M` is a method expression: pointer receivers trap, so the
	// type-level selector keeps only the value method set.
	cands = r.Complete("Pair.")
	if !hasCand(cands, "Sum") {
		t.Fatalf("Sum missing in Pair. -> %v", candNames(cands))
	}
	if hasCand(cands, "SetB") {
		t.Fatalf("ptr-receiver SetB leaked into Pair. -> %v", candNames(cands))
	}

	// host-bound types follow the same rule even though the rep mints a
	// pointer: `bytes.Buffer.` keeps none of *bytes.Buffer's methods,
	// while `reflect.StructTag.` keeps its value receivers.
	for _, line := range []string{
		`import "bytes"`,
		`import "reflect"`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	cands = r.Complete("bytes.Buffer.")
	if hasCand(cands, "WriteString") {
		t.Fatalf("ptr-receiver WriteString leaked into bytes.Buffer. -> %v", candNames(cands))
	}
	cands = r.Complete("reflect.StructTag.")
	for _, want := range []string{"Get", "Lookup"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in reflect.StructTag. -> %v", want, candNames(cands))
		}
	}
}

func TestCompleteTokenStart(t *testing.T) {
	e := minigo.NewEngine("../testdata")
	r := New(e)
	for _, tc := range []struct {
		line  string
		start int
	}{
		{"pri", 0},         // bare ident: replace the whole tail
		{"x.pri", 2},       // selector prefix: replace after the dot
		{"x.", 2},          // dot tail: insert after the dot
		{`import "str`, 8}, // inside the import literal
		{"f(", 2},          // no token: pure insertion point
		{":comp x", 7},     // meta lines are not completed here
		{"var ", 4},        // trailing space: fresh empty token at the cursor
		{"x. ", 3},         // space after the dot: fresh empty token
	} {
		start, _ := r.CompleteToken(tc.line)
		if start != tc.start {
			t.Fatalf("CompleteToken(%q).start = %d, want %d", tc.line, start, tc.start)
		}
	}
}

func TestCompleteClosedImportLiteral(t *testing.T) {
	e := minigo.NewEngine("../testdata")
	r := New(e)

	// a closed literal is past the import context — offering paths
	// here would splice over the closing quote.
	start, cands := r.CompleteToken(`import "strings"`)
	if len(cands) != 0 {
		t.Fatalf("closed import literal yielded %v", candNames(cands)[:5])
	}
	if start != len(`import "strings"`) {
		t.Fatalf("start = %d", start)
	}
	// still-open literals complete as before
	if _, cands := r.CompleteToken(`import "str`); len(cands) == 0 {
		t.Fatal("open import literal lost its candidates")
	}
}

func TestCompleteRecursiveEmbed(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	// `type Node struct{ *Node }` is legal Go — the enumeration walk
	// must break the cycle, not recurse until the process dies.
	for _, line := range []string{
		`type Node struct { *Node; Value int }`,
		`var n Node`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	cands := r.Complete("n.")
	for _, want := range []string{"Node", "Value"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in n. -> %v", want, candNames(cands))
		}
	}
	// one level deeper still resolves instead of hanging
	cands = r.Complete("n.Node.")
	if !hasCand(cands, "Value") {
		t.Fatalf("Value missing in n.Node. -> %v", candNames(cands))
	}
}

func TestCompleteNilPointerFields(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	// `var p *Inner` holds a typed nil — no live pointee — but its
	// fields come from the declared element type.
	for _, line := range []string{
		`type Inner struct { X int }`,
		`var p *Inner`,
		`var pp **Inner`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	if !hasCand(r.Complete("p."), "X") {
		t.Fatalf("X missing in p. -> %v", candNames(r.Complete("p.")))
	}
	if !hasCand(r.Complete("pp."), "X") {
		t.Fatalf("X missing in pp. -> %v", candNames(r.Complete("pp.")))
	}
}

type hostInner struct{ ID int64 }
type hostOuter struct {
	hostInner
	Name string
}

func TestCompleteHostEmbeddedFields(t *testing.T) {
	e := minigo.NewEngine("../testdata")
	r := New(e)
	r.pkg.Globals.Set("hv", &runtime.GoValue{V: hostOuter{Name: "x"}})

	// embedded fields promote: hv.ID is reachable through hostInner even
	// though NumField only counts the two direct fields.
	cands := r.Complete("hv.")
	for _, want := range []string{"Name", "ID"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in hv. -> %v", want, candNames(cands))
		}
	}
	if hasCand(cands, "hostInner") {
		t.Fatalf("unexported embedded field leaked: %v", candNames(cands))
	}
}

func TestCompleteHostType(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	for _, line := range []string{
		`import "strings"`,
		`var b strings.Builder`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	cands := r.Complete("b.Write")
	for _, want := range []string{"WriteString", "WriteByte", "WriteRune"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in b.Write -> %v", want, candNames(cands))
		}
	}
	// `strings.Builder.` is a method expression: all of Builder's methods
	// take pointer receivers, so none of them is selectable on the type —
	// the rep's minted *strings.Builder set does not leak in.
	if hasCand(r.Complete("strings.Builder."), "WriteString") {
		t.Fatalf("ptr-receiver WriteString leaked into strings.Builder. -> %v", candNames(r.Complete("strings.Builder.")))
	}
}

func TestCompleteDirPackage(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	if _, err := r.EvalLine(ctx, `import "./inspectpkg"`); err != nil {
		t.Fatalf("EvalLine: %v", err)
	}
	cands := r.Complete("inspectpkg.")
	for _, want := range []string{"Hello", "User", "Count", "Label", "MyInt"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in inspectpkg. -> %v", want, candNames(cands))
		}
	}
	// unexported members stay hidden
	if hasCand(cands, "hiddenFn") {
		t.Fatalf("unexported member leaked: %v", candNames(cands))
	}
	// type-level members of a package type: `User.M` is a method
	// expression, so pointer receivers (Greet) stay out.
	user := r.Complete("inspectpkg.User.")
	if !hasCand(user, "Bye") {
		t.Fatalf("Bye missing in inspectpkg.User. -> %v", candNames(user))
	}
	if hasCand(user, "Greet") {
		t.Fatalf("ptr-receiver Greet leaked into inspectpkg.User. -> %v", candNames(user))
	}
	// enum members from the index; a var typed with the enum type is
	// not a member (T.Var is not valid Go), and untyped const specs
	// (FlagC/FlagD) break the type-inheritance chain.
	status := r.Complete("inspectpkg.Status.")
	for _, want := range []string{"StatusTodo", "StatusExtra", "FlagA", "FlagB"} {
		if !hasCand(status, want) {
			t.Fatalf("%s missing in inspectpkg.Status. -> %v", want, candNames(status))
		}
	}
	for _, not := range []string{"CurrentStatus", "FlagC", "FlagD"} {
		if hasCand(status, not) {
			t.Fatalf("%s leaked into inspectpkg.Status. -> %v", not, candNames(status))
		}
	}
	// unexported members of the uninitialised package stay hidden, and the
	// package never had to run init to answer.
}

func TestCompleteChainAndEmbeds(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	for _, line := range []string{
		`import "./inspectpkg"`,
		`var u inspectpkg.User`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	cands := r.Complete("u.")
	for _, want := range []string{"Name", "Age", "Base", "Builder", "Greet", "Bye"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in u. -> %v", want, candNames(cands))
		}
	}
	// a declared-typed field's members without a live value — Builder is
	// a NIL field slot answered through `Builder strings.Builder`.
	if !hasCand(r.Complete("u.Builder."), "WriteString") {
		t.Fatalf("WriteString missing in u.Builder. -> %v", candNames(r.Complete("u.Builder.")))
	}
	// promoted field through a nil embedded *Base — type-level fallback
	if !hasCand(r.Complete("u.I"), "ID") {
		t.Fatalf("ID missing in u.I -> %v", candNames(r.Complete("u.I")))
	}
	// selector inside a call fragment: the base walk finds the suffix
	if !hasCand(r.Complete("println(u."), "Greet") {
		t.Fatalf("Greet missing in println(u. -> %v", candNames(r.Complete("println(u.")))
	}
}

func TestCompleteDotImport(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	if _, err := r.EvalLine(ctx, `import . "./inspectpkg"`); err != nil {
		t.Fatalf("EvalLine: %v", err)
	}
	if !hasCand(r.Complete("Hel"), "Hello") {
		t.Fatalf("Hello missing in bare Hel -> %v", candNames(r.Complete("Hel")))
	}
}

func TestCompleteSelectors(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	for _, line := range []string{
		`import "./inspectpkg"`,
		`xs := []inspectpkg.User{{Name: "x"}}`,
	} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	if !hasCand(r.Complete("xs[0]."), "Greet") {
		t.Fatalf("Greet missing in xs[0]. -> %v", candNames(r.Complete("xs[0].")))
	}
}

func TestCompleteIndexTail(t *testing.T) {
	e := minigo.NewEngine("../testdata")
	r := New(e)

	evalLines(t, r,
		`import "./inspectpkg"`,
		`var u inspectpkg.User`,
		`var m = map[int]int{1: 1}`,
		`var k inspectpkg.User`,
	)

	// a `.`-tail inside an unclosed index slot is not a member
	// context — k's members would be a false positive.
	for _, line := range []string{`m[k.`, `m[k.Gr`} {
		if cands := r.Complete(line); len(cands) != 0 {
			t.Fatalf("%s yielded %v, want none", line, candNames(cands))
		}
	}
	// grouping parens stay live: `(u.` still resolves u.
	if !hasCand(r.Complete("(u."), "Greet") {
		t.Fatalf("Greet missing in (u. -> %v", candNames(r.Complete("(u.")))
	}
	// EvalBase on: classifying the tail must never evaluate the
	// index-slot base — `getMap()[u.` suppresses without running it.
	e2 := minigo.NewEngine("../testdata")
	r2 := New(e2)
	r2.evalPolicy = EvalBase
	evalLines(t, r2,
		`var calls = 0`,
		`func getMap() map[int]int { calls++; return map[int]int{1:1} }`,
		`var u = 1`)
	if cands := r2.Complete("getMap()[u."); len(cands) != 0 {
		t.Fatalf("getMap()[u. yielded %v, want none", candNames(cands))
	}
	if got := cellInt(r2, "calls"); got != 0 {
		t.Fatalf("getMap()[u. ran getMap %d times", got)
	}
	// `[` is also a type bracket: `map[` and a generic instantiation
	// keep package-member completion.
	for _, line := range []string{`var m2 map[inspectpkg.`, `var p inspectpkg.Pair[inspectpkg.`} {
		if !hasCand(r.Complete(line), "User") {
			t.Fatalf("User missing in %s -> %v", line, candNames(r.Complete(line)))
		}
	}
}

func TestCompleteEvalBase(t *testing.T) {
	ctx := context.Background()
	e := minigo.NewEngine("../testdata")
	r := New(e)

	evalLines(t, r,
		`import "./inspectpkg"`,
		`var calls int`,
		`func tick() inspectpkg.User { calls = calls + 1; return inspectpkg.User{Name: "x"} }`,
		`m := map[string]inspectpkg.User{"k": {Name: "y"}}`,
		`q := inspectpkg.User{Name: "q"}`,
	)

	// the default (EvalMinimal) never evaluates: no candidates, no
	// side effects.
	if cands := r.Complete("tick()."); len(cands) != 0 {
		t.Fatalf("minimal policy completed tick(). -> %v", candNames(cands))
	}
	if v, _ := r.EvalLine(ctx, "calls"); r.Display(v) != "0" {
		t.Fatalf("calls = %v, want 0 — completion ran user code under EvalMinimal", r.Display(v))
	}

	r.SetEvalPolicy(EvalBase)

	// a selector binds tighter than any operator: `tick() == q.` is
	// `tick() == (q.)` — it completes on q's members and must not
	// evaluate the comparison (nor run tick's side effect).
	if cands := r.Complete("tick() == q."); !hasCand(cands, "Greet") {
		t.Fatalf(`tick() == q. missing q's members -> %v`, candNames(cands))
	}
	if v, _ := r.EvalLine(ctx, "calls"); r.Display(v) != "0" {
		t.Fatalf("calls = %v, want 0 — completion evaluated outside the selector's base", r.Display(v))
	}
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"tick().", []string{"Greet", "Name"}},    // call result
		{`m["k"].`, []string{"Bye", "Age"}},       // computed index
		{"tick().B", []string{"Base", "Builder"}}, // prefix after the call
		{"println(tick().", []string{"Greet"}},    // fragment suffix
	} {
		requireCands(t, r.Complete(tc.line), tc.line, tc.want...)
	}
	// the eval really ran — tick's side effect counted.
	if v, _ := r.EvalLine(ctx, "calls"); r.Display(v) == "0" {
		t.Fatal("EvalBase completion did not evaluate the base")
	}

	// a base that still cannot resolve (unknown name, literal) stays
	// empty rather than erroring.
	if cands := r.Complete("nosuch()."); len(cands) != 0 {
		t.Fatalf("unresolvable base yielded %v", candNames(cands))
	}
	if cands := r.Complete(`"lit".`); len(cands) != 0 {
		t.Fatalf("literal base yielded %v", candNames(cands))
	}
}

func TestCompleteEvalBaseMemo(t *testing.T) {
	e := minigo.NewEngine("../testdata")
	r := New(e)
	r.SetEvalPolicy(EvalBase)

	evalLines(t, r,
		`var calls = 0`,
		`func getMap() map[string]int { calls++; return map[string]int{"k": 1} }`,
	)

	// Repeated completion of the same base evaluates it once — the
	// memoized result answers later presses.
	for i := 0; i < 3; i++ {
		if cands := r.Complete(`getMap()["`); !hasCand(cands, "k") {
			t.Fatalf(`getMap()[" missing key "k" on press %d -> %v`, i, candNames(cands))
		}
	}
	if got := cellInt(r, "calls"); got != 1 {
		t.Fatalf("calls = %d, want 1 — the base re-evaluated per press", got)
	}

	// Any state-changing input invalidates the memo: the next press
	// evaluates afresh.
	evalLines(t, r, `var unrelated = 1`)
	r.Complete(`getMap()["`)
	if got := cellInt(r, "calls"); got != 2 {
		t.Fatalf("calls = %d, want 2 — stale memo survived an input", got)
	}
}

func TestCompleteMapKeys(t *testing.T) {
	e := minigo.NewEngine("../testdata")
	r := New(e)

	evalLines(t, r,
		`m := map[string]int{"alpha": 1, "beta": 2}`,
		`m2 := map[string]int{}`,
		`mi := map[int]string{1: "x"}`,
		`type K string`,
		`km := map[K]int{"ka": 1}`,
		`type holder struct { M map[string]int }`,
		`h := holder{M: m}`,
		`em := map[string]int{"say\"hi": 1, "__x": 2, "": 3}`,
		`im := map[any]int{K("tid"): 1, "plain": 2}`,
	)

	for _, tc := range []struct {
		line string
		want []string
	}{
		{`m["`, []string{"alpha", "beta"}},       // all live keys
		{`m["al`, []string{"alpha"}},             // prefix inside the literal
		{`h.M["`, []string{"alpha"}},             // map behind a field ref
		{`m2[m["`, []string{"alpha"}},            // nested index — base is m
		{`km["`, []string{"ka"}},                 // named string key type
		{"m[`", []string{"alpha"}},               // raw literal opens the same context
		{`em["`, []string{`say\"hi`, "__x", ""}}, // keys needn't be identifiers
		{`em["say\"`, []string{`say\"hi`}},       // escaped quote stays open
		{`im["`, []string{"plain"}},              // typed iface keys can't splice
	} {
		requireCands(t, r.Complete(tc.line), tc.line, tc.want...)
	}

	// an int-keyed map and a plain slice index offer no keys; the
	// interface-keyed map's named key can't splice as a string either.
	for _, line := range []string{`mi["`, `mi["x`, `s := []int{}; s["`} {
		if cands := r.Complete(line); len(cands) != 0 {
			t.Fatalf("%q yielded %v", line, candNames(cands))
		}
	}
	if hasCand(r.Complete(`im["`), "tid") {
		t.Fatal(`im[" offered the K("tid") entry — m["tid"] misses it`)
	}
}

func TestCompleteInferredVarTypes(t *testing.T) {
	e := minigo.NewEngine("../testdata")
	r := New(e)

	evalLines(t, r, `import "./inferpkg"`)

	for _, tc := range []struct {
		line string
		want string
	}{
		{"inferpkg.CallUser.", "Greet"},  // NewUser() → inspectpkg.User
		{"inferpkg.CrossT.", "M"},        // infercallee.New() → T
		{"inferpkg.DotT.", "M"},          // dot-imported NewDot() → T
		{"inferpkg.LitUser.", "Greet"},   // composite literal
		{"inferpkg.NewPtr.", "Greet"},    // new(User) → *User pointee
		{"inferpkg.AliasVar.", "Greet"},  // var-to-var chain
		{"inferpkg.ElemUser.", "Greet"},  // map element type
		{"inferpkg.SelField.", "Greet"},  // declared struct field type
		{"inferpkg.DerefUser.", "Greet"}, // *User pointee
		{"inferpkg.A.", "Greet"},         // Pair() result 0 → User
		{"inferpkg.B.", "ID"},            // Pair() result 1 → Base
		{"inferpkg.V2.", "Greet"},        // map index value slot → User
		{"inferpkg.PtrCall.", "Greet"},   // *User call result
		{"inferpkg.DerefCall.", "Greet"}, // *(*User) keeps the pointee's methods
		{"inferpkg.PtrSel.", "Greet"},    // field through an inferred *Holder
		{"inferpkg.PtrIdx.", "Greet"},    // index through an inferred *[2]User
	} {
		requireCands(t, r.Complete(tc.line), tc.line, tc.want)
	}

	// the comma-ok slot is bool — no User members may leak through.
	if cands := r.Complete("inferpkg.OK2."); len(cands) != 0 {
		t.Fatalf("OK2. yielded %v, want none (bool)", candNames(cands))
	}
}

func TestCompleteAmbiguousPromoted(t *testing.T) {
	e := minigo.NewEngine("../testdata")
	r := New(e)

	evalLines(t, r,
		`type L struct { LA int }`,
		`type R struct { LA string; RB int }`,
		`type Both struct { L; R }`,          // LA promoted twice at depth 1
		`type Deep struct { L }`,             // LA at depth 2 via Deep
		`type Mixed struct { Deep; R }`,      // LA@2 (Deep) vs LA@1 (R) — R wins
		`type Outer struct { LA int; Both }`, // depth-0 LA shadows the ambiguous pair
		`type A struct { F int }`,
		`type LA struct { A }`,       // F at depth 2 via LA
		`type RA struct { A }`,       // F at depth 2 via RA
		`type Dia struct { LA; RA }`, // diamond: F promoted twice at depth 2
		`var both Both`,
		`var mixed Mixed`,
		`var outer Outer`,
		`var dia Dia`,
	)

	find := func(cands []Candidate, name string) Candidate {
		for _, c := range cands {
			if c.Name == name {
				return c
			}
		}
		return Candidate{Name: name}
	}

	la := find(r.Complete("both."), "LA")
	if !la.Ambiguous {
		t.Fatalf("both.LA not flagged ambiguous: %+v", la)
	}
	requireCands(t, r.Complete("both."), "both.", "LA", "L", "R", "RB")

	// depth-1 R.LA shadows depth-2 Deep.LA — Go's winner, not ambiguous.
	if la := find(r.Complete("mixed."), "LA"); la.Ambiguous || la.Detail != "string" {
		t.Fatalf("mixed.LA = %+v, want unambiguous string (R shadows Deep)", la)
	}
	// a direct field shadows the ambiguous pair entirely.
	if la := find(r.Complete("outer."), "LA"); la.Ambiguous || la.Detail != "int" {
		t.Fatalf("outer.LA = %+v, want unambiguous int (declared shadows)", la)
	}
	// diamond embedding: F reaches depth 2 through both LA and RA.
	if f := find(r.Complete("dia."), "F"); !f.Ambiguous {
		t.Fatalf("dia.F not flagged ambiguous: %+v", f)
	}
}

func TestCompletePromotedMethodDetail(t *testing.T) {
	e := minigo.NewEngine("../testdata")
	r := New(e)

	// embedpkg dot-imports strings; a signature's bare `Builder` must
	// spell by its real home, not the declaring package's name.
	evalLines(t, r,
		`import "./embedpkg"`,
		`type Outer struct { embedpkg.Emb }`,
		`var o Outer`,
	)

	found := false
	for _, c := range r.Complete("o.") {
		if c.Name == "Sig" {
			found = true
			if diff := cmp.Diff("func(*strings.Builder) string", c.Detail); diff != "" {
				t.Fatalf("o.Sig Detail mismatch (-want +got):\n%s", diff)
			}
		}
	}
	if !found {
		t.Fatalf("o. yielded no Sig candidate")
	}
}

func TestCompleteImportPaths(t *testing.T) {
	e := minigo.NewEngine("../testdata")
	r := New(e)

	// bound intrinsics + GOROOT stdlib share one namespace
	cands := r.Complete(`import "str`)
	for _, want := range []string{"strings", "strconv"} {
		if !hasCand(cands, want) {
			t.Fatalf("%s missing in import \"str -> %v", want, candNames(cands))
		}
	}
	if hasCand(cands, "strlen") {
		t.Fatalf("nonexistent path leaked: %v", candNames(cands))
	}

	// the module's own packages and its go.mod requires
	if !hasCand(r.Complete(`import "github.com/podhmo/minigo/`), "github.com/podhmo/minigo/resolve") {
		t.Fatalf("module package missing: %v", candNames(r.Complete(`import "github.com/podhmo/minigo/`)))
	}
	if !hasCand(r.Complete(`import "github.com/google/`), "github.com/google/go-cmp") {
		t.Fatalf("require missing: %v", candNames(r.Complete(`import "github.com/google/`)))
	}

	// the REPL's own `./` dir imports, relative to the engine cwd
	dc := r.Complete(`import "./`)
	if !hasCand(dc, "./inspectpkg") {
		t.Fatalf("./inspectpkg missing: %v", candNames(dc))
	}
	for _, cand := range dc {
		if !strings.HasPrefix(cand.Name, "./") {
			t.Fatalf("non-dir candidate leaked: %+v", cand)
		}
	}

	// alias and dot forms end in the same string context
	if !hasCand(r.Complete(`import s "str`), "strings") {
		t.Fatalf("strings missing under alias import: %v", candNames(r.Complete(`import s "str`)))
	}
	if !hasCand(r.Complete(`import . "str`), "strings") {
		t.Fatalf("strings missing under dot import: %v", candNames(r.Complete(`import . "str`)))
	}
}

func TestCompleteCommandArgPackageRefs(t *testing.T) {
	ctx := context.Background()
	r := New(minigo.NewEngine("../testdata"))
	for _, line := range []string{`import ip "./inspectpkg"`, `import "strings"`, `var u ip.User`} {
		if _, err := r.EvalLine(ctx, line); err != nil {
			t.Fatalf("EvalLine(%q): %v", line, err)
		}
	}
	for _, c := range []struct {
		line      string
		wantStart int
		want      []string // must all be present
		absent    []string
	}{
		{":ls i", 4, []string{"ip", "io"}, nil},
		{":cd ./insp", 4, []string{"./inspectpkg", "./inspectuse"}, nil},
		{`:cd "strin`, 5, []string{"strings"}, nil},
		{`:ls "i`, 5, []string{"io"}, []string{"ip"}},
		{":doc strings.Repe", 13, []string{"Repeat"}, nil},
		{":doc ip.He", 8, []string{"Hello"}, nil},
		{":doc encoding/js", 5, []string{"encoding/json"}, nil},
		{":comp u.Gr", 8, []string{"Greet"}, nil},
	} {
		start, cands := r.CompleteCommandArg(c.line)
		if start != c.wantStart {
			t.Errorf("%q: start = %d, want %d", c.line, start, c.wantStart)
		}
		for _, w := range c.want {
			if !hasCand(cands, w) {
				t.Errorf("%q: %q missing from %v", c.line, w, candNames(cands))
			}
		}
		for _, a := range c.absent {
			if hasCand(cands, a) {
				t.Errorf("%q: %q must not be offered", c.line, a)
			}
		}
	}
}

func TestStdlibCandidatesSymlinkedRoot(t *testing.T) {
	// Distro Go installs split GOROOT: Debian's /usr/lib/go-1.26/src is
	// a symlink to ../../share/go-1.26/src. WalkDir Lstats its root, so
	// the link must be resolved or the enumeration comes back empty.
	tmp := t.TempDir()
	realSrc := filepath.Join(tmp, "real", "src")
	writePkg := func(rel, clause string) {
		dir := filepath.Join(realSrc, filepath.FromSlash(rel))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("package "+clause+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writePkg("strings", "strings")
	writePkg("encoding/json", "json")
	writePkg("cmd/go", "main")  // cmd/ is skipped outright
	writePkg("mainpkg", "main") // a main package is not importable
	linkSrc := filepath.Join(tmp, "link-src")
	if err := os.Symlink(realSrc, linkSrc); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	var got []string
	stdlibCandidates(linkSrc, func(path, detail string) { got = append(got, path) })
	sort.Strings(got)
	want := []string{"encoding/json", "strings"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("stdlibCandidates mismatch (-want +got):\n%s", diff)
	}
}

// cellInt reads a script `var` global's int value from the REPL package.
func cellInt(r *REPL, name string) int {
	gv, _ := r.pkg.Globals.Get(name)
	if c, ok := gv.(*runtime.Cell); ok {
		if n, ok := c.Elem.(int64); ok {
			return int(n)
		}
	}
	return -1
}
