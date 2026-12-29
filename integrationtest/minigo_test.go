package integrationtest

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"html/template"
	"io"
	"io/fs"
	"iter"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	goruntime "runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"weak"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/compile"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/repl"
	"github.com/podhmo/minigo/resolve"
)

// constScalar unwraps a global cell / UConst / Named wrap down to a
// comparable scalar for const-value assertions.
func constScalar(v any) any {
	switch x := v.(type) {
	case *runtime.Cell:
		return constScalar(x.Elem)
	case *runtime.UConst:
		return constScalar(x.V)
	case *runtime.Named:
		return constScalar(x.V)
	case constant.Value:
		switch x.Kind() {
		case constant.String:
			return constant.StringVal(x)
		case constant.Int, constant.Float:
			if iv, ok := constant.Int64Val(x); ok {
				return iv
			}
			fv, _ := constant.Float64Val(x)
			return fv
		}
		return x.String()
	}
	return v
}

// testAssets shares parsed files and package indexes across every engine
// the package's tests build: most of them load the same GOROOT sources,
// and parsing them per engine was ~30% of the package's CPU time.
var testAssets = minigo.WithAssetCache(minigo.NewAssetCache())

func newEngine(t *testing.T) *minigo.Engine {
	t.Helper()
	return minigo.NewEngine("..", testAssets)
}

func run(t *testing.T, e *minigo.Engine, ref, fn string, args ...runtime.Value) runtime.Value {
	t.Helper()
	v, err := e.Run(context.Background(), ref, fn, args...)
	if err != nil {
		t.Fatalf("Run(%s, %s): %v", ref, fn, err)
	}
	return v
}

func TestPromotedNilEmbeddedWriterPanics(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/hostio", map[string]runtime.Value{
		"WriteString": minigo.WrapFunc("hostio.WriteString", func(w io.Writer) {
			_, _ = io.WriteString(w, "x")
		}),
	})
	for _, fn := range []string{"NilWriteStringProvider", "NilWriteStringIface", "NilWriteProvider", "StdlibNilWriteStringProvider", "StdlibNilWriteStringIface"} {
		t.Run(fn, func(t *testing.T) {
			got := run(t, e, "../testdata/iopromoted", fn)
			if diff := cmp.Diff("panic", got); diff != "" {
				t.Fatalf("%s() mismatch (-want +got):\n%s", fn, diff)
			}
		})
	}
}

func TestEntryPoints(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		fn   string
		want any
	}{
		{"Answer", int64(67)}, // fib(10)=55 + Global=10 + B=2
		{"SumRange", int64(0 + 1 + 1 + 2 + 2 + 3 + 3 + 4)},
		{"Methods", int64(7)},
		{"Closure", int64(3)},
		{"Multi", int64(43)},
		{"Mapy", int64(5)},
		{"Consts", int64(6)},
		{"Strings", "hello!!!"},
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/t1", c.fn)
		if got != c.want {
			t.Errorf("%s: got %v (%T), want %v (%T)", c.fn, got, got, c.want, c.want)
		}
	}
}

func TestSwitchy(t *testing.T) {
	e := newEngine(t)
	for in, want := range map[int64]int64{1: 10, 2: 10, 3: 30, 99: -1} {
		got, err := e.Run(context.Background(), "../testdata/t1", "Switchy", in)
		if err != nil {
			t.Fatalf("Switchy(%d): %v", in, err)
		}
		if got != want {
			t.Errorf("Switchy(%d) = %v, want %d", in, got, want)
		}
	}
}

func TestCallArgs(t *testing.T) {
	e := newEngine(t)
	// host arguments adapt at the Call boundary like reflect-call
	// results already do: a []string arrives as a *runtime.Slice, an
	// int or int64 as a script int, a sized int keeping its width.
	for _, c := range []struct {
		fn   string
		args []runtime.Value
		want runtime.Value
	}{
		{"Len", []runtime.Value{[]string{"a", "b"}}, int64(2)},
		{"Sum", []runtime.Value{[]int{1, 2, 3}}, int64(6)},
		{"Sum64", []runtime.Value{[]int64{1, 2, 3}}, int64(6)},
		{"Pair", []runtime.Value{[2]int{3, 4}}, int64(7)},
		{"Bytes", []runtime.Value{[]byte("abc")}, int64(3)},
		{"Anys", []runtime.Value{[]any{1, "x"}}, int64(2)},
		{"IsNil", []runtime.Value{nil}, true},
		{"IsNil", []runtime.Value{[]string(nil)}, true},
		{"Num", []runtime.Value{5}, int64(6)},
		{"Num", []runtime.Value{int64(5)}, int64(6)},
		{"Small", []runtime.Value{int8(5)}, int64(6)},
		{"Any", []runtime.Value{int64(5)}, "int"},
		{"Any", []runtime.Value{int8(5)}, "int8"},
		// callers that boxed slices by hand keep working — script
		// values pass the boundary unchanged.
		{"Len", []runtime.Value{runtime.NewSlice([]runtime.Value{"a", "b"}, nil)}, int64(2)},
		// an unnamed host map arrives as a *runtime.Map snapshot:
		// index, len, range, and index-assign all work, nested maps too.
		{"MapGet", []runtime.Value{map[string]int{"k": 7}}, int64(7)},
		{"MapLen", []runtime.Value{map[string]int{"a": 1, "bb": 2}}, int64(2)},
		{"MapSum", []runtime.Value{map[string]int{"a": 1, "bb": 2}}, int64(6)},
		{"MapSet", []runtime.Value{map[string]int{"k": 7}}, int64(9)},
		{"IsNilM", []runtime.Value{map[string]int(nil)}, true},
		{"Nested", []runtime.Value{map[string]map[string]int{"a": {"b": 3}}}, int64(3)},
		{"NestedAny", []runtime.Value{map[string]any{"m": map[string]int{"k": 5}}}, int64(5)},
		// composite element types mint real typedef structure — a
		// []map[string]any arg adapts whichever way the param spells
		// the element interface (any / interface{} / interface {}),
		// and each element arrives a *runtime.Map: index, range, and
		// index-assign all work on it.
		{"MapSliceGet", []runtime.Value{[]map[string]any{{"k": 7}}}, int64(7)},
		{"MapSliceGetI", []runtime.Value{[]map[string]any{{"k": 7}}}, int64(7)},
		{"MapSliceGetS", []runtime.Value{[]map[string]any{{"k": 7}}}, int64(7)},
		{"MapSliceSum", []runtime.Value{[]map[string]any{{"a": 1}, {"b": 2}}}, int64(3)},
		{"MapSliceSet", []runtime.Value{[]map[string]any{{"k": 1}}}, int64(9)},
		// an `any`-typed element holding an anonymous map deep-unboxes
		// the same way — the .(map[string]any) assert spells it back.
		{"AnyElemGet", []runtime.Value{[]any{map[string]any{"k": 7}}}, int64(7)},
		{"AnyIfaceElem", []runtime.Value{map[string]any{"k": 7}}, int64(7)},
		{"DeepNest", []runtime.Value{map[string]any{"m": []map[string]any{{"k": 5}}}}, int64(5)},
	} {
		got := run(t, e, "../testdata/callargs", c.fn, c.args...)
		if got != c.want {
			t.Errorf("%s: got %v (%T), want %v", c.fn, got, got, c.want)
		}
	}
	// a map that contains itself through an `any` slot stops recursing:
	// the repeat lands as a boxed host map instead of hanging.
	cyc := map[string]any{}
	cyc["self"] = cyc
	if got := run(t, e, "../testdata/callargs", "MapSelf", cyc); got != "map[string]interface {}" {
		t.Errorf("MapSelf: got %v (%T)", got, got)
	}
	// a slice that contains itself through an `any` slot stops the same
	// way — the repeat lands as a boxed host slice instead of
	// overflowing the stack.
	cycs := make([]any, 1)
	cycs[0] = cycs
	if got := run(t, e, "../testdata/callargs", "SliceSelf", cycs); got != "[]interface {}" {
		t.Errorf("SliceSelf: got %v (%T)", got, got)
	}
	// a map<->slice cycle stops through the same guard: the outer slice
	// and its map element unbox, the repeated slice boxes at its repeat.
	cycm := map[string]any{}
	cycm["s"] = []any{cycm}
	if got := run(t, e, "../testdata/callargs", "SliceMapSelf", cycm["s"].([]any)); got != "[]interface {}" {
		t.Errorf("SliceMapSelf: got %v (%T)", got, got)
	}
	// a slice arg is a snapshot: callee writes through the alias must
	// not reach the caller's backing (the Engine.Call arg contract).
	ab := []byte("hello")
	run(t, e, "../testdata/callargs", "MutateB", ab)
	if diff := cmp.Diff("hello", string(ab)); diff != "" {
		t.Errorf("MutateB: caller slice changed (-want +got):\n%s", diff)
	}
	as := []string{"a", "b"}
	run(t, e, "../testdata/callargs", "MutateS", as)
	if diff := cmp.Diff("a", as[0]); diff != "" {
		t.Errorf("MutateS: caller slice changed (-want +got):\n%s", diff)
	}
	// a shared (non-cyclic) sub-slice still unboxes at every reference.
	shs := []int{1}
	if got := run(t, e, "../testdata/callargs", "SliceShared", []any{shs, shs}); got != int64(2) {
		t.Errorf("SliceShared: got %v (%T)", got, got)
	}
	// a shared (non-cyclic) submap still unboxes at every reference.
	same := map[string]int{"k": 1}
	if got := run(t, e, "../testdata/callargs", "Shared", map[string]any{"a": same, "b": same}); got != int64(2) {
		t.Errorf("Shared: got %v (%T)", got, got)
	}
	// an empty subslice shares the parent's base pointer but cannot
	// recurse — it unboxes to a real (empty) slice, not a boxed host
	// slice. s[0] = s[:0] would otherwise trip the cycle guard.
	es := make([]any, 1)
	es[0] = es[:0]
	if got := run(t, e, "../testdata/callargs", "Empty", es); got != int64(0) {
		t.Errorf("Empty: got %v (%T)", got, got)
	}
	// a named map keeps its box — member dispatch lives there, the same
	// rule named host slices follow — and indexing reads through it.
	type hostNamedMap map[string]int
	if got := run(t, e, "../testdata/callargs", "MapGet", hostNamedMap{"k": 7}); got != int64(7) {
		t.Errorf("MapGet(named): got %v (%T)", got, got)
	}
	// the same boundary holds inside composite args: a named host map
	// in an `any` slot keeps its box — only anonymous shapes unbox.
	if _, err := e.Run(context.Background(), "../testdata/callargs", "AnyElemGet", []any{hostNamedMap{"k": 7}}); err == nil {
		t.Errorf("AnyElemGet(named elem): want error, got nil")
	}
}

func TestCallArgsArrayKeyMap(t *testing.T) {
	e := newEngine(t)
	got := run(t, e, "../testdata/callargs", "ArrKey", map[[1]int]string{{1}: "x"})
	// DeepUnwrap on a map with array keys panicked "hash of unhashable
	// type []interface {}": the key must stay a comparable box.
	m, ok := runtime.DeepUnwrap(got).(map[any]any)
	if !ok {
		t.Fatalf("got %T, want map[any]any", got)
	}
	if len(m) != 1 {
		t.Fatalf("got %d entries, want 1", len(m))
	}
	for k, v := range m {
		if _, ok := k.(*runtime.Slice); !ok {
			t.Errorf("key is %T, want the boxed script array (*runtime.Slice)", k)
		}
		if v != "x" {
			t.Errorf("value = %v, want x", v)
		}
	}
}

func TestLazyImport(t *testing.T) {
	e := newEngine(t)
	// OK never references lazyboom -> its panicking init must not run
	if got := run(t, e, "../testdata/lazyuser", "OK"); got != int64(1) {
		t.Fatalf("OK: got %v", got)
	}
	// Bad touches lazyboom.Get -> package init runs -> panic surfaces
	_, err := e.Run(context.Background(), "../testdata/lazyuser", "Bad")
	if err == nil || !strings.Contains(err.Error(), "BOOM") {
		t.Fatalf("Bad: expected BOOM panic, got %v", err)
	}
}

func TestBlankImportInitializes(t *testing.T) {
	e := newEngine(t)
	_, err := e.Run(context.Background(), "../testdata/blankimport", "OK")
	if err == nil || !strings.Contains(err.Error(), "BOOM") {
		t.Fatalf("blank import must initialize before entry: %v", err)
	}
}

func TestDotImports(t *testing.T) {
	e := newEngine(t)
	for _, tc := range []struct {
		name string
		want runtime.Value
	}{
		{name: "Greeting", want: "hi x"},
		{name: "Number", want: int64(11)},
		{name: "CountDelta", want: int64(1)},
	} {
		got := run(t, e, "../testdata/dotimports", tc.name)
		if diff := cmp.Diff(tc.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", tc.name, diff)
		}
	}
	_, err := e.Run(context.Background(), "../testdata/dotimports", "TouchBoom")
	if err == nil || !strings.Contains(err.Error(), "BOOM") {
		t.Fatalf("dot-imported member must initialize its package: %v", err)
	}
}

func TestDepOrderAndFixes(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		fn   string
		want any
	}{
		{"Dep", int64(2)},          // var B = A+1 before var A — dep order
		{"ImportInit", "hi x"},     // import inside a package-level init expr
		{"ForContinue", int64(25)}, // 1+3+5+7+9
		{"RangeOne", int64(12)},    // single-var range yields indexes 0,1,2
		{"Redefine", int64(56)},    // x,y := keeps existing x binding
		{"StructCopy", int64(1)},   // b := a copies struct value
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/deporder", c.fn)
		if got != c.want {
			t.Errorf("%s: got %v (%T), want %v (%T)", c.fn, got, got, c.want, c.want)
		}
	}
}

func TestTrapOnCall(t *testing.T) {
	e := newEngine(t)
	// invariant: unsupported constructs compile fine, trap only when called
	if got := run(t, e, "../testdata/traponcall", "Good"); got != int64(7) {
		t.Fatalf("Good: got %v", got)
	}
	_, err := e.Run(context.Background(), "../testdata/traponcall", "Bad")
	if err == nil || !strings.Contains(err.Error(), "outside type switch") {
		t.Fatalf("Bad: expected .(type)-outside-switch trap, got %v", err)
	}
	_, err = e.Run(context.Background(), "../testdata/traponcall", "Channy")
	if err == nil || !strings.Contains(err.Error(), "label not defined") {
		t.Fatalf("Channy: expected undefined-label trap, got %v", err)
	}
	_, err = e.Run(context.Background(), "../testdata/traponcall", "EscapedYieldAfterPanic")
	if err == nil || !strings.Contains(err.Error(), "loop exited by panic") {
		t.Fatalf("EscapedYieldAfterPanic: expected escaped-yield trap, got %v", err)
	}
	// fallthrough + type assert work now: both old traps became real code
	if got := run(t, e, "../testdata/traponcall", "FallthroughAndAssert"); got != int64(16) {
		t.Fatalf("FallthroughAndAssert: got %v", got)
	}
}

func TestDeferRecover(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		fn   string
		want runtime.Value
	}{
		{"DeferOrder", int64(321)},        // defers run LIFO
		{"DeferArgCaptured", int64(1)},    // args evaluated at defer time
		{"NamedResultDefer", int64(15)},   // defer mutates named result
		{"RecoverValue", "boom"},          // defer+recover captures panic
		{"RecoverOutsideDefer", int64(1)}, // recover outside defer is nil
		{"StillPanic", runtime.NIL},       // recovered panic returns normally
		{"DeferBuiltinClose", int64(2)},   // deferred builtin runs at teardown
		{"DeferBuiltinRecover", int64(3)}, // defer func(){ defer recover() } catches
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/deferchan", c.fn)
		if diff := cmp.Diff(c.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", c.fn, diff)
		}
	}
	// `defer recover()` itself cannot recover: zero non-wrapper frames
	// sit between gorecover and gopanic, so the panic propagates like Go.
	_, err := e.Run(context.Background(), "../testdata/deferchan", "DeferBuiltinRecoverPanic")
	if err == nil || !strings.Contains(err.Error(), "swallowed") {
		t.Fatalf("DeferBuiltinRecoverPanic: expected 'swallowed' panic, got %v", err)
	}
	// a panic raised inside a defer propagates
	_, err = e.Run(context.Background(), "../testdata/deferchan", "ReraiseReplace")
	if err == nil || !strings.Contains(err.Error(), "second") {
		t.Fatalf("ReraiseReplace: expected 'second' panic, got %v", err)
	}
}

func TestChanSelect(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		fn   string
		want runtime.Value
	}{
		{"ChanQueue", int64(321)},     // FIFO send/receive
		{"ChanCommaOk", int64(1)},     // comma-ok on non-empty
		{"ChanClosedRecv", int64(42)}, // closed empty recv -> nil,false
		{"ChanRange", int64(60)},      // range drains the queue
		{"GoSync", int64(12)},         // go f() runs synchronously
		{"GoChanRoundtrip", int64(42)},
		{"SelectRecv", int64(5)},
		{"SelectDefault", int64(9)},
		{"SelectCommaOk", int64(3)},
		{"SelectSend", int64(11)},
		{"SelectConsumeBare", int64(2)},   // bare case <-ch consumes
		{"SelectEvalOrder", int64(11)},    // all operands eval on entry
		{"SelectSendEvalOrder", int64(7)}, // send chan+value eval too
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/deferchan", c.fn)
		if diff := cmp.Diff(c.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", c.fn, diff)
		}
	}
}

func TestInitOrderThroughFunc(t *testing.T) {
	e := newEngine(t)
	// var x = f() where f reads var y declared later: y must initialize first
	if got := run(t, e, "../testdata/initorder", "Answer"); got != int64(14) {
		t.Fatalf("Answer: got %v, want 14", got)
	}
}

func TestStdlibIntrinsics(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		fn   string
		want runtime.Value
	}{
		{"Sprintf", "hi 7"},                         // real fmt.Sprintf without GOROOT parse
		{"SprintfCycle", "map[string]interface {}"}, // cycle folds, no overflow
		{"SprintfArrKey", "map[[1]int]string"},      // array key stays boxed
		{"StrconvAtoi", int64(42)},                  // (val, err) tuple
		{"StringsJoin", "a,b,c"},
		{"ErrorsNew", "oops"},
		{"SortIntsInPlace", int64(123)}, // sort mutates the slice
		{"SlicesSortInPlace", "abc"},    // slices.Sort mutates too
		{"SortSearch", int64(6)},
		{"SortStableByLen", "adbbcc"},
		{"SortStableFuncByLen", "adbbcc"},
		{"BinarySearchHit", int64(2)},
		{"BinarySearchMiss", int64(2)},
		{"BinarySearchFunc", int64(3)},
		{"BinarySearchNamed", int64(1)}, // named-string elements
		{"RuntimeGOOS", true},
		{"RuntimeGoroutines", true},     // host goroutine count ≥ 1
		{"RuntimeGOMAXPROCS", int64(1)}, // read-only: setter arg is ignored
		{"UnsafeSizeofInt", int64(8)},
		{"UnsafeSizeofSlice", int64(24)},
		{"UnsafeAlignofEmpty", int64(1)},
		{"StringsSplitN", "b:c"},
		{"StringsTrim", "x"},
		{"StringsLastIndex", int64(3)},
		{"StringsTitle", "Hello World"},
		{"StrconvFormatUint", "ff"},
		{"StrconvIsPrint", true},
		{"BytesBuffer", "xyz"},
		{"BytesFields", "a"},
		{"Utf8Count", int64(5)},
		{"Utf8Encode", "3 ☺ [226 152 186 0]"},
		{"UnicodeDigit", true},
		{"MathRound", true},
		{"RegexpReplace", "bXc"},
		{"RegexpMatch", true},
		{"Base64Enc", "aGk="},
		{"Base64Dec", "hi"},
		{"HexEnc", "6869"},
		{"UrlEsc", "a+b%26c"},
		{"UrlJoin", "https://x.example/base/a/b.txt"},
		{"HtmlEsc", "&lt;b&gt;&amp;"},
		{"PathJoin", "a/b/c.txt"},
		{"PathSplit", "/a/b/|c.txt"},
		{"JsonMarshal", `{"x":1,"ys":["a","b"]}`},
		{"JsonMarshalStruct", `{"X":1,"Y":"a"}`},
		{"JsonUnmarshal", "ok"},
		{"JsonUnmarshalTypeErr", `json: cannot unmarshal bool into Go struct field Schema.ap of type main.BoolSchemaok<nil>|json: cannot unmarshal string into Go struct field .b of type main.MBool true 0|json: cannot unmarshal string into .s.1 of type int [1 0 3]|json: cannot unmarshal string into Go value of type int|json: cannot unmarshal number into Go struct field .B of type bool|1e1000<nil>|json: cannot unmarshal string "abc" into Go value of type json.Number: invalid syntax`},
		{"JsonUnmarshalArray", "<nil> [1 2]|<nil> [1 0 0 0]|json: cannot unmarshal string into .1 of type int [1 6]|<nil> [1 6]|json: cannot unmarshal string into Go value of type [2]int [1 6]"},
		{"JsonUnmarshalStringOpt", `json: cannot unmarshal string into Go struct field S.l of type []int 42 1.5 truex5[]|json: cannot unmarshal number x into Go struct field S.n of type int 0|json: cannot unmarshal number into Go struct field S.n of type int 0|json: cannot unmarshal string "no" into Go struct field S.b of type bool: invalid syntax false|json: cannot unmarshal string into Go struct field S.t of type string: invalid character '4' looking for beginning of object key string|{"n":"42","f":"1.5","b":"true","t":"\"x\"","p":null,"a":7,"l":[1]}|<nil> [1] map[k:2]|<nil> 7|{"v":7}|<nil> 7 true`},
		{"JsonUnmarshalMapKeys", `json: cannot unmarshal number x into Go struct field .x of type int map[3:1 5:3]|json: cannot unmarshal string into .3 of type int map[3:0 5:3 7:1]|json: cannot unmarshal number -1 into Go struct field .-1 of type uint map[8:2]|json: cannot unmarshal number x into Go struct field .x of type float64 map[1.5:1]|json: cannot unmarshal string into Go struct field .true of type bool map[]|<nil> 1|<nil> map[a:1]`},
		{"JsonUnmarshalEmbed", `<nil> 1 2 3 4|<nil> 0 0|{}|<nil> true 7 8|<nil> 1 2|{"in":{"X":1},"Y":2}|{"Y":2,"X":1,"M":3,"Z":4}|<nil> 7 true|{"X":7,"P":8}|{"X":9}|<nil> 7 0`},
		{"StrconvAppendInt", "ff"},
		{"BytesCut", "a|b"},
		{"IoReadAllScript", "proxy-ok"},
		{"IoReadFullCopy", "hello"},
		{"BufioOverScriptWriter", "buf"},
		{"AtomicInt64Ops", int64(2)},
		{"ContextCancel", true},
		{"AtomicAndOrOld", int64(1208)},
		{"SlicesSortedSeq", "a|b|c"},
		{"SlicesDeleteFuncAlias", "1 3 0"},
		{"IoMultiReaderEmpty", int64(0)},
		{"ContextAfterFunc", "ok"},
		{"IoCopyScriptPair", "copy-pair"},
		{"BufioReaderWriteToScript", "via-writeto"},
		{"JsonEncoderStream", "{\n  \"name\": \"n\"\n}\n"},
		{"JsonEncoderScriptWriter", "{\"x\":1}\n"},
		{"JsonEncoderMapStruct", "{\"r\":{\"name\":\"n\"}}\n"},
		{"JsonCycle", "json: unsupported value: encountered a cycle via map[string]interface {}"},
		{"JsonSliceCycle", "json: unsupported value: encountered a cycle via []interface {}"},
		{"JsonSharedSlice", `{"a":[1],"b":[1]}`},
		// go 1.27 overflows its stack on an any-pointer cycle; minigo
		// reports it with v1's "via <pointer type>" spelling instead.
		{"JsonPtrCycle", "json: unsupported value: encountered a cycle via *interface {}"},
		{"JsonEncoderPtrCycle", "json: unsupported value: encountered a cycle via *interface {}"},
		{"JsonTwoPtrCycle", "json: unsupported value: encountered a cycle via *interface {}"},
		// go 1.27 overflows its stack on `s.V = &s.V` too; minigo reports it.
		{"JsonRefCycle", "json: unsupported value: encountered a cycle via *interface {}"},
		{"PtrSelfCycle", "ok"},
		{"ExecCommandContext", "hi"},
		{"RuntimeAddCleanup", "ok"},
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/intrins", c.fn)
		if diff := cmp.Diff(c.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", c.fn, diff)
		}
	}
}

// TestNetHTTPRoundtrip serves and fetches a real HTTP request on
// loopback: net/http itself is interpreted from GOROOT source — vendored
// imports (golang.org/x/net/http/httpguts), //go:linkname bodiless decls
// (readMIMEHeader), script values crossing host io.Reader/Writer
// boundaries, and bound context/sync-atomic leaves all line up for a
// `200 OK` answer.
// Compile-time fact (M0-7): the operands' static types decide whether
// `==` lowers to an interface comparison (selPkgMemberOpTyp).
func TestNetHTTPRoundtrip(t *testing.T) {
	t.Parallel()
	checkNetHTTPRoundtrip(t, newEngine(t))
}

// The same roundtrip under forced-deferred facts (M4-7d): `rc ==
// NoBody` keeps lowering to an interface comparison because OpTypGate
// resolves the operand typedefs at run time.
func TestNetHTTPRoundtripDeferred(t *testing.T) {
	defer func(d bool) { compile.DeferFacts = d }(compile.DeferFacts)
	compile.DeferFacts = true
	checkNetHTTPRoundtrip(t, newEngine(t))
}

// The same roundtrip under strict lazy compilation (M4-8a): every
// indexed-fact query runs IndexedOnly, so the operand static types
// arrive through the deferred-fact path — the strict acceptance job
// exercises this compile-time-fact dependency directly.
func TestStrictLazyHTTPRoundtrip(t *testing.T) {
	t.Parallel()
	checkNetHTTPRoundtrip(t, minigo.NewEngine("..", testAssets, minigo.WithStrictLazyCompile()))
}

func checkNetHTTPRoundtrip(t *testing.T, e *minigo.Engine) {
	got := run(t, e, "../testdata/httpio", "Roundtrip")
	if diff := cmp.Diff("200 OK|hi /hello", got); diff != "" {
		t.Errorf("Roundtrip mismatch (-want +got):\n%s", diff)
	}
}

// TestHostRequestServeMux routes a host *http.Request through an
// interpreted http.ServeMux: ServeHTTP stamps the routing internals
// (Pattern, pat, matches) on the request itself, and the dispatched
// handler reads them back through PathValue and Pattern — the host
// request needs no script-side rebuild (issue #1082). SetPathValue's
// mutation is also observed, since it writes the same fields.
func TestHostRequestServeMux(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/issues/2/comments", nil)
	got := run(t, e, "../testdata/hostreq", "Dispatch",
		&runtime.GoValue{V: rec}, &runtime.GoValue{V: req})
	if diff := cmp.Diff("dispatched", got); diff != "" {
		t.Errorf("Dispatch mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff("id=3 pattern=POST /issues/{id}/comments", rec.Body.String()); diff != "" {
		t.Errorf("body mismatch (-want +got):\n%s", diff)
	}
}

// TestHostRequestMiddleware wraps dispatch in an interpreted
// middleware: r.WithContext returns a real host clone, the mux stamps
// that clone, and the handler sees both the wildcard and the context
// value installed upstream.
func TestHostRequestMiddleware(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/v/x", nil)
	got := run(t, e, "../testdata/hostreq", "DispatchMW",
		&runtime.GoValue{V: rec}, &runtime.GoValue{V: req})
	if diff := cmp.Diff("dispatched", got); diff != "" {
		t.Errorf("DispatchMW mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff("k=x ctxv=from-mw", rec.Body.String()); diff != "" {
		t.Errorf("body mismatch (-want +got):\n%s", diff)
	}
}

// TestHostRequestPostForm runs the storybook parseForm path on the host
// request itself: a script-side MaxBytesReader fills r.Body and
// ParseForm reads through it. urlencoded answers "hi"; multipart
// answers "" — compiled Go leaves PostFormValue empty once ParseForm
// ran, so the empty result locks standard semantics (issue #1084), not
// an interpreter divergence. Explicit ParseMultipartForm still parses.
func TestHostRequestPostForm(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	const mp = "--xxxboundary\r\n" +
		"Content-Disposition: form-data; name=\"body\"\r\n" +
		"\r\n" +
		"hi\r\n" +
		"--xxxboundary--\r\n"
	for _, c := range []struct {
		name, ct, body, want string
	}{
		{"urlencoded", "application/x-www-form-urlencoded",
			url.Values{"body": {"hi"}}.Encode(), `id=2 body="hi"`},
		{"multipart-after-parseform", "multipart/form-data; boundary=xxxboundary",
			mp, `id=2 body=""`},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/issues/2/comments", strings.NewReader(c.body))
		req.Header.Set("Content-Type", c.ct)
		got := run(t, e, "../testdata/hostreq", "PostForm",
			&runtime.GoValue{V: rec}, &runtime.GoValue{V: req})
		if diff := cmp.Diff("dispatched", got); diff != "" {
			t.Errorf("%s: PostForm mismatch (-want +got):\n%s", c.name, diff)
		}
		if diff := cmp.Diff(c.want, rec.Body.String()); diff != "" {
			t.Errorf("%s: body mismatch (-want +got):\n%s", c.name, diff)
		}
	}
}

// TestHostRequestExplicitMultipart parses multipart fields on the host
// request directly — ParseMultipartForm reads through the real body
// (issue #1084).
func TestHostRequestExplicitMultipart(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	const mp = "--xxxboundary\r\n" +
		"Content-Disposition: form-data; name=\"body\"\r\n" +
		"\r\n" +
		"hi\r\n" +
		"--xxxboundary--\r\n"
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/issues/2/comments", strings.NewReader(mp))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=xxxboundary")
	got := run(t, e, "../testdata/hostreq", "ExplicitMultipart",
		&runtime.GoValue{V: rec}, &runtime.GoValue{V: req})
	if diff := cmp.Diff("dispatched", got); diff != "" {
		t.Errorf("ExplicitMultipart mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(`body="hi"`, rec.Body.String()); diff != "" {
		t.Errorf("body mismatch (-want +got):\n%s", diff)
	}
}

// TestHostRequestPrivateField keeps the package-visibility rule on host
// fields: unexported writes/reads only succeed for code in the field's
// own package — interpreted net/http stamps r.pat, but a user package
// must still be rejected like gc's compile error.
func TestHostRequestPrivateField(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	req := httptest.NewRequest("GET", "/x", nil)
	for _, fn := range []string{"WritePrivateField", "ReadPrivateField"} {
		if _, err := e.Run(context.Background(), "../testdata/hostreq", fn,
			&runtime.GoValue{V: req}); err == nil {
			t.Errorf("%s: expected error", fn)
		}
	}
}

// TestHttptestBytesReaderBody is issue #1083: httptest.NewRequest's
// body type switch resolves *bytes.Reader through the bound bytes
// package.
func TestHttptestBytesReaderBody(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	got := run(t, e, "../testdata/hostreq", "ReaderBody")
	if diff := cmp.Diff("cl=7 body=body=hi", got); diff != "" {
		t.Errorf("ReaderBody mismatch (-want +got):\n%s", diff)
	}
}

// TestPanicTraceback locks the panic traceback shape: unwinding Panic
// carries exact "file:line:column" frames plus the source line and caret
// under each entry — for script panics, host (Go runtime) panics, and
// panics escaping deferred calls alike.
func TestPanicTraceback(t *testing.T) {
	e := newEngine(t)
	runErr := func(fn string) string {
		t.Helper()
		_, err := e.Run(context.Background(), "../testdata/traceback", fn)
		if err == nil {
			t.Fatalf("%s: expected error", fn)
		}
		return err.Error()
	}

	got := runErr("Wrap")
	for _, want := range []string{
		"panic: kaboom",
		"Traceback (most recent call first):",
		"in main.boom()",
		"in main.Wrap()",
		"traceback/main.go",
		"panic(\"kaboom\")", // source line under the boom frame
		"boom()",            // source line under the Wrap frame
		"at ./testdata/traceback/main.go:19:2 in panic() (builtin)\n\t\tpanic(\"kaboom\")\n\t\t^",
		"at ./testdata/traceback/main.go:19:2 in main.boom()\n\t\tpanic(\"kaboom\")\n\t\t^",
		"at ./testdata/traceback/main.go:23:15 in main.Wrap()\n\t\tfunc Wrap() { boom() }\n\t\t              ^",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Wrap traceback missing %q:\n%s", want, got)
		}
	}

	// a host panic (Go runtime error) records frames too
	got = runErr("Idx")
	for _, want := range []string{"panic: runtime error: index out of range", "in main.Idx()", "xs[10]"} {
		if !strings.Contains(got, want) {
			t.Errorf("Idx traceback missing %q:\n%s", want, got)
		}
	}

	// a panic escaping a deferred call names its registerer
	got = runErr("WithDefer")
	for _, want := range []string{"panic: in defer", "in main.DeferredCleanup()", "(deferred call)"} {
		if !strings.Contains(got, want) {
			t.Errorf("WithDefer traceback missing %q:\n%s", want, got)
		}
	}

	// a recover-then-repanic keeps the original panic site below the
	// deferred call (Go runs it on top of the panicking frames)
	got = runErr("Repanic")
	for _, want := range []string{"panic: assignment to entry in nil map", "in main.Repanic.func1()", "in main.repanicOrigin()", `m["x"] = 1`, "in main.Repanic()"} {
		if !strings.Contains(got, want) {
			t.Errorf("Repanic traceback missing %q:\n%s", want, got)
		}
	}
	if i, j := strings.Index(got, "Repanic.func1()"), strings.Index(got, "in main.repanicOrigin()"); i < 0 || j < i {
		t.Errorf("Repanic traceback: the deferred call must come before the origin:\n%s", got)
	}

	// a recovered-then-repanicked panic renders gc's chain: the
	// superseded panic first with ` [recovered]`, the new panic under a
	// leading tab — gc: `panic: old [recovered]` / `\tpanic: new`.
	got = runErr("RepanicChain")
	for _, want := range []string{"panic: chain-tail [recovered]", "\n\tpanic: chain-head"} {
		if !strings.Contains(got, want) {
			t.Errorf("RepanicChain traceback missing %q:\n%s", want, got)
		}
	}

	// a repanic without recover still chains — without the marker.
	got = runErr("RepanicPlain")
	for _, want := range []string{"panic: chain-old", "\n\tpanic: chain-new"} {
		if !strings.Contains(got, want) {
			t.Errorf("RepanicPlain traceback missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "[recovered]") {
		t.Errorf("RepanicPlain: unrecovered panic must not render [recovered]:\n%s", got)
	}

	// a panic inside a host builtin names the builtin itself and carries
	// the host goroutine stack (Panic.GoStack — issue #19)
	got = runErr("BoomViaBuiltin")
	for _, want := range []string{"negative Repeat count", "in strings.Repeat() (builtin)", "in main.BoomViaBuiltin()", "goroutine"} {
		if !strings.Contains(got, want) {
			t.Errorf("BoomViaBuiltin traceback missing %q:\n%s", want, got)
		}
	}

	// --- payload rendering (gc's printpanics contract) ---
	// a script error payload prints its Error() text, not a value dump.
	for _, c := range []struct {
		fn   string
		want string
	}{
		{"PanicErrorValue", "panic: script error text"},
		// a value whose Error() sits on the pointer receiver does not
		// implement error: gc renders `(type) 0xADDR` instead.
		{"PanicErrorValueRecv", "panic: (main.panicError) 0x"},
		{"PanicStringer", "panic: stringer text"},
		{"PanicNamedScalar", "panic: main.panicScalar(3)"},
		{"PanicStruct", "panic: (main.panicPoint) 0x"},
		{"PanicStructPtr", "panic: (*main.panicPoint) 0x"},
		{"PanicSlice", "panic: ([]int) 0x"},
		// a same-named Error/String with a non-`func() string`
		// signature does not implement the interface: gc renders
		// `(type) 0xADDR` without invoking the method.
		{"PanicErrorBadSig", "panic: (main.sigError) 0x"},
		{"PanicErrorBadParams", "panic: (main.sigErrorParams) 0x"},
		{"PanicStringerBadSig", "panic: (main.sigStringer) 0x"},
		// a script error payload panicking on another goroutine still
		// renders its Error() text: the panic kills the proc before the
		// error is formatted, so the probe must not depend on the
		// panicking VM's dead proc.
		{"PanicErrorGoroutine", "panic: goroutine error text"},
	} {
		got = runErr(c.fn)
		if !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: want prefix %q, got:\n%s", c.fn, c.want, got)
		}
		if strings.Contains(got, "&{") {
			t.Errorf("%s: payload still renders as a value dump:\n%s", c.fn, got)
		}
	}

	// a panic inside the payload's own Error() probe is fatal in gc
	// (panic inside printpanics): no `panic:` line prints — the fatal
	// message names the inner panic's runtime type.
	got = runErr("PanicErrorNilDeref")
	if !strings.HasPrefix(got, "fatal error: panic while printing panic value: type runtime.errorString") {
		t.Errorf("PanicErrorNilDeref: want fatal printpanics line, got:\n%s", got)
	}

	// a bounds panic inside the probe names the concrete gc type
	// (runtime.boundsError, not the generic errorString).
	got = runErr("PanicErrorBounds")
	if !strings.HasPrefix(got, "fatal error: panic while printing panic value: type runtime.boundsError") {
		t.Errorf("PanicErrorBounds: want boundsError fatal line, got:\n%s", got)
	}

	// a bare-string inner panic prints the string itself — no `type`.
	got = runErr("PanicErrorString")
	if !strings.HasPrefix(got, "fatal error: panic while printing panic value: inner-str") {
		t.Errorf("PanicErrorString: want raw-string fatal line, got:\n%s", got)
	}

	// a recovered-then-repanicked script-error payload renders gc's
	// chain: `panic: <Error() text> [recovered]` / `\tpanic: new`.
	got = runErr("PanicErrorChain")
	for _, want := range []string{"panic: chain-tail [recovered]", "\n\tpanic: chain-head"} {
		if !strings.Contains(got, want) {
			t.Errorf("PanicErrorChain missing %q:\n%s", want, got)
		}
	}

	// a generic frame renders its instantiation
	_, err := e.Run(context.Background(), "../testdata/traceback", "Id", int64(1))
	if err == nil {
		t.Fatal("Id: expected error")
	}
	got = err.Error()
	for _, want := range []string{"panic: in generic", "in main.Id[int]()"} {
		if !strings.Contains(got, want) {
			t.Errorf("Id traceback missing %q:\n%s", want, got)
		}
	}

	// missing arguments trap instead of binding nil
	if _, err := e.Run(context.Background(), "../testdata/traceback", "Add", int64(1)); err == nil ||
		!strings.Contains(err.Error(), "not enough arguments") {
		t.Errorf("Add(1): expected not-enough-arguments trap, got %v", err)
	}
}

// TestTrapTraceback locks the trap traceback shape: unsupported
// constructs fail with exact column-carrying frames plus source lines
// and carets, same as panics.
func TestTrapTraceback(t *testing.T) {
	e := newEngine(t)
	_, err := e.Run(context.Background(), "../testdata/traceback", "Unsupported")
	if err == nil {
		t.Fatal("expected error")
	}
	got := err.Error()
	for _, want := range []string{
		"runtime trap: .(type) outside type switch",
		"Traceback (most recent call first):",
		"in main.Unsupported()",
		"_ = x.(type)",
		"at ./testdata/traceback/main.go:36:6 in main.Unsupported()\n\t\t_ = x.(type)\n\t\t    ^",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Unsupported traceback missing %q:\n%s", want, got)
		}
	}
}

// TestInterpretedStdlibTracebackFolding locks the noisy-stdlib contract:
// frames inside a source-interpreted standard package fold behind a
// package marker by default, while MINIGO_TRACEBACK=all keeps them.
func TestInterpretedStdlibTracebackFolding(t *testing.T) {
	dir := t.TempDir()
	src := `package main
import (
	"os"
	"strings"
)
func main() {
	os.Unsetenv("MINIGO_TRACEBACK")
	_ = strings.Repeat("a", -1)
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o666); err != nil {
		t.Fatal(err)
	}
	e := minigo.NewEngine("..", testAssets, minigo.WithPackageModes(map[string]minigo.PackageMode{
		"strings": minigo.ModeSource,
	}))
	runErr := func() string {
		t.Helper()
		_, err := e.Run(context.Background(), dir, "main")
		if err == nil {
			t.Fatal("expected strings.Repeat to panic")
		}
		return err.Error()
	}

	t.Setenv("MINIGO_TRACEBACK", "")
	got := runErr()
	for _, want := range []string{"... 2 frames in strings ...", "in main.main()"} {
		if !strings.Contains(got, want) {
			t.Errorf("folded traceback missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "/strings/strings.go") {
		t.Errorf("folded traceback still shows interpreted stdlib internals:\n%s", got)
	}

	t.Setenv("MINIGO_TRACEBACK", "all")
	got = runErr()
	for _, want := range []string{"/strings/strings.go", "in strings.Repeat()", "in main.main()"} {
		if !strings.Contains(got, want) {
			t.Errorf("full traceback missing %q:\n%s", want, got)
		}
	}
}

func TestTracebackDirSurvivesScriptChdir(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o777); err != nil {
		t.Fatal(err)
	}
	src := `package main
import "os"
func main() {
	if err := os.Chdir("sub"); err != nil { panic(err) }
	panic("boom")
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o666); err != nil {
		t.Fatal(err)
	}
	e := minigo.NewEngine(dir, testAssets)
	_, err := e.Run(context.Background(), dir, "main")
	if err == nil {
		t.Fatal("expected panic")
	}
	got := err.Error()
	if !strings.Contains(got, "at ./main.go:") {
		t.Errorf("traceback did not stay relative to the invocation dir:\n%s", got)
	}
	if strings.Contains(got, filepath.ToSlash(dir)+"/main.go") {
		t.Errorf("traceback fell back to an absolute in-cwd path after chdir:\n%s", got)
	}
}

func TestTracebackQualifiesReceiverMatchingPackage(t *testing.T) {
	dir := t.TempDir()
	src := `package matching
type matching int
func (matching) Boom() { panic("boom") }
func Call() { var m matching; m.Boom() }
`
	if err := os.WriteFile(filepath.Join(dir, "matching.go"), []byte(src), 0o666); err != nil {
		t.Fatal(err)
	}
	e := minigo.NewEngine(dir, testAssets)
	_, err := e.Run(context.Background(), dir, "Call")
	if err == nil {
		t.Fatal("expected panic")
	}
	if got := err.Error(); !strings.Contains(got, "in matching.matching.Boom()") {
		t.Errorf("receiver method is not fully package-qualified:\n%s", got)
	}
}

func TestConstAssignTraps(t *testing.T) {
	e := newEngine(t)
	_, err := e.Run(context.Background(), "../testdata/constreassign", "AssignConst")
	if err == nil {
		t.Fatal("expected a cannot-assign-to-const trap")
	}
	if !strings.Contains(err.Error(), "cannot assign") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestMismatchedImportedAliasTraps: an imported alias compares as its
// target, so an operand of another concrete type is still a mismatch.
// The accepted comparisons are pinned in difffuzz cmp_imported_alias.
func TestMismatchedImportedAliasTraps(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.24\n",
		"r/r.go": "package r\n\ntype Int = int\ntype B struct{}\ntype PB = *B\ntype W struct{}\ntype Value = any\n",
		"main.go": `package main

import "example.com/m/r"

func one() r.Int { return 1 }
func ptr() r.PB  { return nil }

func IntString() bool { s := "a"; return one() == s }
func Pointer() bool   { w := &r.W{}; return ptr() == w }
func PtrPtr() bool    { b, w := &r.B{}, &r.W{}; return b == w }
func PtrIface() bool  { var p *r.Value; var q *int; return p == q }
func PtrInt() bool    { b, i := &r.B{}, 1; return b == i }
`,
	})
	for name, opts := range map[string][]minigo.Option{
		"default":     {testAssets},
		"strict lazy": {minigo.WithStrictLazyCompile()},
	} {
		for fn, want := range map[string]string{
			"IntString": "nt and string", // r.Int, or int once resolved at run time
			"Pointer":   " and *r.W",     // r.PB, or *r.B once resolved at run time,
			"PtrPtr":    "mismatched types *r.B and *r.W",
			"PtrIface":  "mismatched types *any and *int",
			"PtrInt":    "mismatched types *r.B and int",
		} {
			// a new engine each time: r is not loaded yet when fn compiles
			_, err := minigo.NewEngine(dir, opts...).Run(context.Background(), dir, fn)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %s: want %q, got %v", name, fn, want, err)
			}
		}
	}
}

// TestImportedAliasIfaceCompare: comparing an operand of an imported alias
// of an interface compares dynamic types, so a float64(1) is not an int 1.
// Strict lazy compile does not know the alias yet (TODO.md).
func TestImportedAliasIfaceCompare(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.24\n",
		"r/r.go": "package r\n\ntype Value = any\n\ntype A = B\ntype B = A\n\nfunc Cycle() A { return 1 }\n",
		"main.go": `package main

import "example.com/m/r"

func value(x any) r.Value { return x }

func Eql() bool { f, n := 1.0, 1; return value(f) == n }
func Neq() bool { f, n := 1.0, 1; return value(f) != n }
func Same() bool { n := 1; return value(n) == n }
func Switch() bool {
	f, n := 1.0, 1
	switch value(f) {
	case n:
		return true
	}
	return false
}

// not valid Go: compiling it must end
func Cycle() bool { x := 1; return x == 2 && r.Cycle() == x }
`,
	})
	e := minigo.NewEngine(dir, testAssets)
	for fn, want := range map[string]bool{"Eql": false, "Neq": true, "Same": true, "Switch": false, "Cycle": false} {
		if diff := cmp.Diff(want, run(t, e, dir, fn)); diff != "" {
			t.Errorf("%s() mismatch (-want +got):\n%s", fn, diff)
		}
	}
}

func TestMismatchedOpTraps(t *testing.T) {
	// the operand-assignability check gc runs at compile time — the
	// interpreter is a Go subset here: programs `go build` rejects trap
	// at the operation instead of evaluating under divergent semantics.
	// `==`/`!=` and bare-numeric operands keep evaluating (an any- or
	// under-typed operand is indistinguishable at run time).
	e := newEngine(t)
	traps := []struct {
		fn   string
		want string
	}{
		{"NamedNamedAdd", "invalid operation: mismatched types duration and int64"},
		{"NamedNamedOrder", "invalid operation: mismatched types duration and int64"},
		{"NamedNamedStr", "invalid operation: mismatched types mystr and yourstr"},
		{"NamedBareCrossDomain", "invalid operation: mismatched types mystr and int"},
		{"NamedBareBool", "invalid operation: mismatched types string and bool"},
		{"ConstStringIntoNum", "invalid operation: mismatched types duration and string"},
		{"ConstRuneIntoStr", "invalid operation: mismatched types mystr and rune"},
		{"AppendConstOverflow", "constant 300 overflows byte"},
		{"EqlMismatchEval", "invalid operation: mismatched types duration and int64"},
		{"EqlMismatchStrEval", "invalid operation: mismatched types mystr and string"},
		{"OrderBareNumEval", "invalid operation: mismatched types duration and int"},
	}
	for _, c := range traps {
		if _, err := e.Run(context.Background(), "../testdata/mismatchedops", c.fn); err == nil {
			t.Errorf("%s: expected a trap", c.fn)
		} else if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: expected %q, got %v", c.fn, c.want, err)
		}
	}
	evals := []struct {
		fn   string
		want runtime.Value
	}{
		{"ConvertEscape", true},
		{"NamedConstAdopt", int64(6)},
		{"SameTypedefAdd", int64(7)},
		{"PkgConstAdopt", false},
		{"IfaceCarriedEql", true},
		{"ConstAwareBuiltins", "1.5 [1 120]"},
	}
	for _, c := range evals {
		if got := run(t, e, "../testdata/mismatchedops", c.fn); got != c.want {
			t.Errorf("%s: got %v, want %v", c.fn, got, c.want)
		}
	}
}

func TestMapElemLvalueTraps(t *testing.T) {
	// Writing through m[k] when the element reads as a copy (array,
	// struct, scalar) is invalid Go and must trap — only
	// reference-shaped elements may write through.
	e := newEngine(t)
	for _, tc := range []struct {
		fn   string
		want string
	}{
		{"MapArrIndex", "index assign"},
		{"MapStructField", "set field"},
		{"MapNamedArrIndex", "index assign"},
		{"MapScalarIndex", "index assign"},
		{"MapStructSliceFieldAssign", "set field"},
		{"MapStructArrFieldIndex", "index assign"},
		{"MapStructInnerField", "set field"},
		{"MapStructMapElemField", "set field"},
	} {
		_, err := e.Run(context.Background(), "../testdata/maplval", tc.fn)
		if err == nil {
			t.Fatalf("%s: expected a trap", tc.fn)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: unexpected error: %v", tc.fn, err)
		}
	}
}

func TestMapElemLvalueWrites(t *testing.T) {
	// Interior writes that land in storage shared with the map element
	// are legal Go: stored pointers, and slice/map/pointer fields of a
	// copied struct element. Each pin performs one write and returns
	// the mutated cell.
	e := newEngine(t)
	for _, tc := range []struct {
		fn   string
		want int64
	}{
		{"PtrArrElemIndex", 9},
		{"StructSliceFieldIndex", 9},
		{"StructMapFieldIndex", 7},
		{"StructPtrFieldX", 42},
		{"StructPtrFieldDeref", 5},
		{"StructArrSliceField", 22},
		{"StructSliceOfStruct", 33},
		{"StructInnerSlice", 8},
		{"StructArrPtrField", 9},
		{"StructPtrArrField", 9},
	} {
		got, err := e.Run(context.Background(), "../testdata/maplval", tc.fn)
		if err != nil {
			t.Fatalf("%s: %v", tc.fn, err)
		}
		if diff := cmp.Diff(tc.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", tc.fn, diff)
		}
	}
}

func TestEvalExpr(t *testing.T) {
	e := newEngine(t)
	pkg, err := e.Package(context.Background(), "../testdata/t1")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	expr, err := parser.ParseExprFrom(fset, "eval.go", "Global + 2", 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.EvalExpr(context.Background(), pkg, nil, expr)
	if err != nil {
		t.Fatalf("EvalExpr: %v", err)
	}
	if diff := cmp.Diff(int64(12), got); diff != "" {
		t.Errorf("EvalExpr mismatch (-want +got):\n%s", diff)
	}
}

func TestAllowedRoots(t *testing.T) {
	// Roots pinned to ./testdata: t1 lives inside and must run, /tmp refuses.
	td, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	e := minigo.NewEngine("..", testAssets, minigo.WithAllowedRoots(td))
	if _, err := e.Run(context.Background(), "../testdata/t1", "Answer"); err != nil {
		t.Fatalf("inside allowed root should run: %v", err)
	}
	outside := filepath.Dir(os.TempDir())
	if strings.HasPrefix(td, outside+string(filepath.Separator)) || td == outside {
		outside = "/"
	}
	if _, err := e.Run(context.Background(), outside, "main"); err == nil ||
		!strings.Contains(err.Error(), "outside the allowed roots") {
		t.Fatalf("expected outside-root rejection, got %v", err)
	}
}

func TestEmbedAllowedRoots(t *testing.T) {
	t.Parallel()
	// //go:embed must not escape the package directory — a symlinked
	// file is an irregular file (like cmd/go reports) and a glob match
	// through a symlinked dir resolves outside the package. These hold
	// even before AllowedRoots, which stays as a second gate on the
	// read path.
	root := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(oldname, newname string) {
		t.Helper()
		if err := os.Symlink(oldname, newname); err != nil {
			t.Fatal(err)
		}
	}
	mainGo := func(pat string) string {
		return "package main\n\nimport _ \"embed\"\n\n//go:embed " + pat + "\nvar s string\n\nfunc main() {}\n"
	}

	// out/ lives inside the allowed root but outside the package dir.
	write(filepath.Join(root, "out", "x.txt"), "out\n")
	write(filepath.Join(root, "secret.txt"), "secret\n")

	pkg := func(name, pat string) string {
		dir := filepath.Join(root, name)
		write(filepath.Join(dir, "main.go"), mainGo(pat))
		return dir
	}
	good := pkg("good", "hello.txt")
	write(filepath.Join(good, "hello.txt"), "hi\n")

	symfile := pkg("symfile", "link.txt")
	write(filepath.Join(symfile, "real.txt"), "real\n")
	link("real.txt", filepath.Join(symfile, "link.txt"))

	symdir := pkg("symdir", "extlink/x.txt")
	link(filepath.Join("..", "out"), filepath.Join(symdir, "extlink"))

	symesc := pkg("symesc", "esc.txt")
	link(filepath.Join("..", "secret.txt"), filepath.Join(symesc, "esc.txt"))

	for _, tc := range []struct {
		name    string
		dir     string
		wantErr string // empty = must succeed
	}{
		{"regular file embeds", good, ""},
		{"symlink file is irregular", symfile, "irregular file"},
		{"glob through symlinked dir stays in package", symdir, "outside the package directory"},
		{"symlink escaping package is irregular", symesc, "irregular file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// the embed package import resolves GOROOT — allow it too,
			// so the package dir is the only escape the embed path
			// itself must police.
			goroot, err := exec.Command("go", "env", "GOROOT").Output()
			if err != nil {
				t.Fatalf("go env GOROOT: %v", err)
			}
			e := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root, filepath.Join(strings.TrimSpace(string(goroot)), "src")))
			_, err = e.Run(context.Background(), tc.dir, "main")
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("embed inside the package dir must run: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected %q rejection, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestLazyInitMode(t *testing.T) {
	// LazyInit answers function/type queries without running initializers:
	// lazyboom's panicking init must NOT run when we only ask for its Func.
	e := minigo.NewEngine("..", testAssets, minigo.WithInitMode(minigo.LazyInit))
	pkg, err := e.Package(context.Background(), "../testdata/lazyboom")
	if err != nil {
		t.Fatal(err)
	}
	stub := func(p *runtime.Package, d runtime.IndexedDecl) (runtime.Value, error) {
		return runtime.NIL, nil
	}
	if _, err := runtime.Member(pkg, "Get", stub); err != nil {
		t.Fatalf("Member(Get): %v", err)
	}
	if pkg.State() == runtime.Ready {
		t.Fatal("LazyInit Member must not initialize the package")
	}
	// GoCompatibleInit (default) surfaces the panic at member touch.
	e2 := newEngine(t)
	pkg2, err := e2.Package(context.Background(), "../testdata/lazyboom")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Member(pkg2, "Get", stub); err == nil || !strings.Contains(err.Error(), "BOOM") {
		t.Fatalf("eager mode should surface init panic, got %v", err)
	}
}

func TestPNGRegistrationKeepsImageLoadLazy(t *testing.T) {
	e := newEngine(t)
	if _, err := e.Package(context.Background(), "image/png"); err != nil {
		t.Fatal(err)
	}
	img, err := e.Package(context.Background(), "image")
	if err != nil {
		t.Fatal(err)
	}
	if img.State() == runtime.Ready {
		t.Fatal("loading image beside host-bound png must not initialize it")
	}
}

func TestConstMemberSkipsInit(t *testing.T) {
	// A const member binds without running the package initializer —
	// constinit's Touched panics on init, so reading its consts must
	// leave the package un-initialized.
	e := newEngine(t)
	pkg, err := e.Package(context.Background(), "../testdata/constinit")
	if err != nil {
		t.Fatal(err)
	}
	stub := func(p *runtime.Package, d runtime.IndexedDecl) (runtime.Value, error) {
		return runtime.NIL, nil
	}
	for name, want := range map[string]any{
		"Lit":     "cloudwatch",
		"Derived": int64(2),
		"Iota1":   int64(1),
		"Typed":   int64(7),
	} {
		v, err := runtime.Member(pkg, name, stub)
		if err != nil {
			t.Fatalf("Member(%s): %v", name, err)
		}
		if got := constScalar(v); got != want {
			t.Errorf("Member(%s) = %#v, want %#v", name, got, want)
		}
	}
	if pkg.State() == runtime.Ready {
		t.Error("const member access must not initialize the package")
	}
}

func TestConstMemberVarFallback(t *testing.T) {
	// A const initializer referencing a package var needs the full
	// initializer — len(Arr) evaluates the var, so init runs.
	e := newEngine(t)
	pkg, err := e.Package(context.Background(), "../testdata/constinitvar")
	if err != nil {
		t.Fatal(err)
	}
	stub := func(p *runtime.Package, d runtime.IndexedDecl) (runtime.Value, error) {
		return runtime.NIL, nil
	}
	v, err := runtime.Member(pkg, "N", stub)
	if err != nil {
		t.Fatalf("Member(N): %v", err)
	}
	if got := constScalar(v); got != int64(4) {
		t.Errorf("Member(N) = %#v, want 4", got)
	}
	if pkg.State() != runtime.Ready {
		t.Error("var-dependent const must run the full initializer")
	}
}

func TestConstMemberThenVMReadInits(t *testing.T) {
	// Reading a constant binds it without init, from the host and from
	// running code alike, but its cell in Globals must not masquerade as
	// an initialized package: in-VM access to a variable still completes
	// the initializer before serving the value.
	e := newEngine(t)
	pkg, err := e.Package(context.Background(), "../testdata/consttheninit")
	if err != nil {
		t.Fatal(err)
	}
	stub := func(p *runtime.Package, d runtime.IndexedDecl) (runtime.Value, error) {
		return runtime.NIL, nil
	}
	v, err := runtime.Member(pkg, "C", stub)
	if err != nil {
		t.Fatalf("Member(C): %v", err)
	}
	if got := constScalar(v); got != int64(7) {
		t.Fatalf("Member(C) = %#v, want 7", got)
	}
	if pkg.State() == runtime.Ready {
		t.Fatal("host const read must not initialize the package")
	}
	// in-VM member access passes the calling VM's runner — the
	// non-nil run is what distinguishes it from a host lookup.
	v, err = runtime.MemberV(pkg, "C", stub, pkg.RunInit)
	if err != nil {
		t.Fatalf("MemberV(C): %v", err)
	}
	if got := constScalar(v); got != int64(7) {
		t.Fatalf("MemberV(C) = %#v, want 7", got)
	}
	if pkg.State() == runtime.Ready {
		t.Fatal("in-VM const read must not initialize the package")
	}
	if _, err := runtime.MemberV(pkg, "Inited", stub, pkg.RunInit); err != nil {
		t.Fatalf("MemberV(Inited): %v", err)
	}
	if pkg.State() != runtime.Ready {
		t.Fatal("in-VM variable access must complete the package initializer")
	}
	if iv, ok := pkg.Globals.Get("Inited"); !ok || iv.(*runtime.Cell).Elem != true {
		t.Error("init() side effect did not run")
	}
}

func TestInitFailureSurfaces(t *testing.T) {
	// An initializer that panics after registering some globals must not
	// leave partial state answerable: Member returns the init error.
	e := newEngine(t)
	pkg, err := e.Package(context.Background(), "../testdata/initfail")
	if err != nil {
		t.Fatal(err)
	}
	stub := func(p *runtime.Package, d runtime.IndexedDecl) (runtime.Value, error) {
		return runtime.NIL, nil
	}
	if _, err := runtime.Member(pkg, "Good", stub); err == nil ||
		!strings.Contains(err.Error(), "init went wrong") {
		t.Fatalf("partial init state must surface the failure, got %v", err)
	}
	if _, err := e.Run(context.Background(), "../testdata/initfail", "Use"); err == nil ||
		!strings.Contains(err.Error(), "init went wrong") {
		t.Fatalf("Run on a failed package must surface the init error, got %v", err)
	}
}

func TestInitFailEmbedAssert(t *testing.T) {
	// resolving an embedded type is a type-only query: it materializes
	// the declaration without running the package's init, so a package
	// whose init WOULD fail still answers the assertion with a definite
	// method set (false here) instead of an "unsure" set that lets every
	// interface assertion succeed.
	e := newEngine(t)
	got, err := e.Run(context.Background(), "../testdata/initembed", "Assert")
	if err != nil {
		t.Fatalf("Assert: %v", err)
	}
	if got != false {
		t.Fatalf("assertion over a lazily-materialized embed must answer false, got %v", got)
	}
}

func TestOsHostSurface(t *testing.T) {
	// Restricted engines (AllowedRoots set) do not get os.Getenv/os.Args.
	td, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	e := minigo.NewEngine("..", testAssets, minigo.WithAllowedRoots(td))
	if _, err := e.Run(context.Background(), "../testdata/hostenv", "Read"); err == nil {
		t.Fatal("os.Getenv must be unbound under AllowedRoots")
	}
	// os.Exit surfaces as a process exit at the Call boundary — nonzero
	// codes report `exit status N`; the host process is never terminated.
	if _, err := newEngine(t).Run(context.Background(), "../testdata/hostenv", "Exit"); err == nil ||
		!strings.Contains(err.Error(), "exit status") {
		t.Fatalf("os.Exit must report an exit status, got %v", err)
	}
}

func TestFSIntrinsics(t *testing.T) {
	e := newEngine(t)
	dir := t.TempDir()
	for _, c := range []struct {
		fn   string
		args []runtime.Value
		want runtime.Value
	}{
		{"WriteThenRead", []runtime.Value{dir}, "hello"},
		{"StatSize", []runtime.Value{dir}, int64(3)},
		{"IsNotExistHit", []runtime.Value{dir}, true},
		{"ListDir", []runtime.Value{dir}, "inner,x.txt,y.txt|dirs=1"},
		{"GlobMatch", []runtime.Value{dir}, filepath.Join(dir, "a.txt")},
		{"WalkCollect", []runtime.Value{dir}, int64(1)},
		{"FileWrite", []runtime.Value{dir}, "rw"},
		{"MatchHit", nil, true},
	} {
		// each case gets its own directory so writes do not leak between runs
		args := make([]runtime.Value, len(c.args))
		for i, a := range c.args {
			if s, ok := a.(string); ok {
				a = filepath.Join(s, c.fn)
				if err := os.MkdirAll(a.(string), 0755); err != nil {
					t.Fatal(err)
				}
			}
			args[i] = a
		}
		want := c.want
		if ws, ok := want.(string); ok && strings.HasPrefix(ws, dir+string(filepath.Separator)) {
			want = filepath.Join(dir, c.fn, filepath.Base(ws))
		}
		got, err := e.Run(context.Background(), "../testdata/fsops", c.fn, args...)
		if err != nil {
			t.Fatalf("%s: %v", c.fn, err)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", c.fn, diff)
		}
	}
}

func TestVirtualCwd(t *testing.T) {
	e := newEngine(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// script chdirs into dir, writes relatively, then restores: the file
	// lands inside dir and the engine cwd comes back to the repo root.
	got := run(t, e, "../testdata/fsops", "ChdirRoundtrip", dir)
	want := filepath.Join(dir, "rel.txt")
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("ChdirRoundtrip mismatch (-want +got):\n%s", diff)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("relative write did not land in the virtual cwd: %v", err)
	}
	cwd, _ := os.Getwd()
	if strings.HasPrefix(cwd, dir+string(filepath.Separator)) {
		t.Fatal("script chdir leaked into the host process cwd")
	}
}

func TestExecIntrinsics(t *testing.T) {
	e := newEngine(t)
	dir := t.TempDir()
	if got := run(t, e, "../testdata/fsops", "ExecEcho"); got != "hi" {
		t.Fatalf("ExecEcho: got %v", got)
	}
	// exec.Cmd.Dir defaults to the engine's virtual cwd
	wantCwd := e.WorkingDir()
	if got := run(t, e, "../testdata/fsops", "CmdDirField"); got != wantCwd {
		t.Fatalf("CmdDirField: got %v, want %v", got, wantCwd)
	}
	// field set on a host struct: cmd.Dir = dir, then pwd reports it.
	// A subprocess's getcwd may keep symlink components of the path it
	// was entered through (darwin returns /var/... for /private/var/...),
	// so directory identity is compared after resolving both sides.
	got := run(t, e, "../testdata/fsops", "ExecDirField", dir)
	// Directory identity, not string equality: a subprocess's getcwd may
	// keep symlink components (darwin /var vs /private/var) or 8.3-short
	// vs long components (Windows ADMINI~1 vs Administrator).
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	gotInfo, err := os.Stat(got.(string))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(dirInfo, gotInfo) {
		t.Fatalf("ExecDirField: got %q, want dir %q", got, dir)
	}
	// A relative Dir anchors at the engine's virtual cwd, matching Go's
	// process-cwd semantics under minigo's virtual process state.
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	got = run(t, e, "../testdata/fsops", "ExecDirRelative", dir)
	subInfo, err := os.Stat(sub)
	if err != nil {
		t.Fatal(err)
	}
	gotInfo, err = os.Stat(got.(string))
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(subInfo, gotInfo) {
		t.Fatalf("ExecDirRelative: got %q, want dir %q", got, sub)
	}
	// exec.LookPath with a separator-bearing relative name anchors at the
	// engine's virtual cwd, not the host process's cwd
	tool := filepath.Join(dir, "tool.bin")
	if err := os.WriteFile(tool, []byte("#!"), 0755); err != nil {
		t.Fatal(err)
	}
	if got := run(t, e, "../testdata/fsops", "LookPathLocal", dir); got != "./tool.bin" {
		t.Fatalf("LookPathLocal: got %v", got)
	}
}

func TestFSRestricted(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	script := `package main

import (
	"os"
	"path/filepath"
	"strings"
)

func WriteInside(name string) string {
	if err := os.WriteFile(name, "x", 0644); err != nil {
		return "v:" + err.Error()
	}
	return filepath.Base(name)
}

func ReadOutside(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "v:" + err.Error()
	}
	return string(data)
}

func WriteOutside(path string) string {
	if err := os.WriteFile(path, "x", 0644); err != nil {
		return "v:" + err.Error()
	}
	return "wrote"
}

func GlobStar() string {
	m, err := filepath.Glob("*/e.txt")
	if err != nil {
		return "caught"
	}
	return strings.Join(m, ",")
}
`
	fname := filepath.Join(root, "taskfile.go")
	if err := os.WriteFile(fname, []byte(script), 0644); err != nil {
		t.Fatal(err)
	}
	e := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	// inside-root relative write anchors at the virtual cwd and succeeds
	if got, err := e.RunFile(context.Background(), fname, "WriteInside", "inside.txt"); err != nil || got != "inside.txt" {
		t.Fatalf("WriteInside: got %v, err %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(root, "inside.txt")); err != nil {
		t.Fatalf("inside-root write missing: %v", err)
	}
	// escape attempts fail the call itself — per-call path checks
	out := filepath.Join(outside, "x.txt")
	if err := os.WriteFile(out, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		fn   string
		args []runtime.Value
	}{
		{"ReadOutside", []runtime.Value{out}},
		{"WriteOutside", []runtime.Value{filepath.Join(outside, "y.txt")}},
	} {
		if _, err := e.RunFile(context.Background(), fname, tc.fn, tc.args...); err == nil ||
			!strings.Contains(err.Error(), "outside the allowed roots") {
			t.Fatalf("%s: expected outside-root rejection, got %v", tc.fn, err)
		}
	}
	// A write follows a dangling link and would create the outside target.
	target := filepath.Join(outside, "new.txt")
	link := filepath.Join(root, "dangling")
	testSymlink(t, target, link)
	if _, err := e.RunFile(context.Background(), fname, "WriteInside", "dangling"); err == nil ||
		!strings.Contains(err.Error(), "outside the allowed roots") {
		t.Fatalf("dangling link: expected outside-root rejection, got %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("unexpected outside target: %v", err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	// a glob whose matches escape through an in-root symlink must fail:
	// the pattern itself sits inside the roots, but expansion follows the
	// link, so each match is re-checked per call
	if err := os.WriteFile(filepath.Join(outside, "e.txt"), []byte("e"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	// the escape surfaces as the call's error value — script-catchable —
	// never as out-of-root match names
	if got, err := e.RunFile(context.Background(), fname, "GlobStar"); err != nil || got != "caught" {
		t.Fatalf("GlobStar: expected script-caught rejection, got %v, %v", got, err)
	}
	// Reject the directory traversal even when the final name is absent.
	if err := os.Remove(filepath.Join(outside, "e.txt")); err != nil {
		t.Fatal(err)
	}
	if got, err := e.RunFile(context.Background(), fname, "GlobStar"); err != nil || got != "caught" {
		t.Fatalf("GlobStar without matches: got %v, %v", got, err)
	}
	os.Remove(filepath.Join(root, "link"))

	// os/exec must not be bound at all under AllowedRoots
	execScript := `package main

import (
	"os/exec"
)

func Probe() string {
	return exec.Command("echo").Dir
}
`
	execFile := filepath.Join(root, "execfile.go")
	if err := os.WriteFile(execFile, []byte(execScript), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.RunFile(context.Background(), execFile, "Probe"); err == nil {
		t.Fatal("os/exec must be unbound under AllowedRoots")
	}
}

func TestSymlinkAllowedRoots(t *testing.T) {
	// an in-root link must not point outside the roots: a later read
	// would follow it past the policy. The target checks the way a
	// reader resolves it — absolute verbatim, relative to the link dir.
	root := t.TempDir()
	outside := t.TempDir()
	script := `package main

import "os"

func LinkInside() error {
	if err := os.Mkdir("d", 0755); err != nil {
		return err
	}
	if err := os.WriteFile("d/f.txt", []byte("x"), 0644); err != nil {
		return err
	}
	return os.Symlink("f.txt", "d/lnk")
}

func LinkAbs(path string) error {
	return os.Symlink(path, "abs")
}

func LinkRel() error {
	return os.Symlink("../../../../..", "rel")
}

func ReadIt() string {
	b, err := os.ReadFile("abs")
	if err != nil {
		return "v:" + err.Error()
	}
	return string(b)
}
`
	fname := filepath.Join(root, "taskfile.go")
	if err := os.WriteFile(fname, []byte(script), 0644); err != nil {
		t.Fatal(err)
	}
	e := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	for _, tc := range []struct {
		fn   string
		args []runtime.Value
	}{
		{"LinkAbs", []runtime.Value{filepath.Join(outside, "secret.txt")}},
		{"LinkRel", nil},
	} {
		if _, err := e.RunFile(context.Background(), fname, tc.fn, tc.args...); err == nil ||
			!strings.Contains(err.Error(), "outside the allowed roots") {
			t.Fatalf("%s: expected outside-root rejection, got %v", tc.fn, err)
		}
	}
	// the in-root link still works and reads through
	if _, err := e.RunFile(context.Background(), fname, "LinkInside"); err != nil {
		t.Fatalf("LinkInside: %v", err)
	}
	t2, err := os.Readlink(filepath.Join(root, "d", "lnk"))
	if err != nil {
		t.Fatalf("Readlink: %v", err)
	}
	if diff := cmp.Diff("f.txt", t2); diff != "" {
		t.Fatalf("link target (-want +got): %s", diff)
	}
}

func TestUnrestrictedFSPathKeepsSymlinkDotdotSemantics(t *testing.T) {
	root := t.TempDir()
	realdir := filepath.Join(root, "realdir")
	subdir := filepath.Join(realdir, "sub")
	if err := os.MkdirAll(subdir, 0755); err != nil {
		t.Fatal(err)
	}
	realTarget := filepath.Join(realdir, "target")
	if err := os.WriteFile(realTarget, []byte("real"), 0644); err != nil {
		t.Fatal(err)
	}
	lexicalTarget := filepath.Join(root, "target")
	if err := os.WriteFile(lexicalTarget, []byte("lexical"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(subdir, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	spelled := filepath.Join(root, "link") + string(filepath.Separator) + ".." + string(filepath.Separator) + "target"
	script := fmt.Sprintf(`package main

import "os"

func TruncateIt() error {
	return os.Truncate(%q, 0)
}
`, spelled)
	fname := filepath.Join(root, "taskfile.go")
	if err := os.WriteFile(fname, []byte(script), 0644); err != nil {
		t.Fatal(err)
	}
	e := minigo.NewEngine(root, testAssets)
	if _, err := e.RunFile(context.Background(), fname, "TruncateIt"); err != nil {
		t.Fatalf("TruncateIt: %v", err)
	}
	if b, err := os.ReadFile(realTarget); err != nil || len(b) != 0 {
		t.Fatalf("kernel-resolved target content = %q, err %v; want empty", b, err)
	}
	if b, err := os.ReadFile(lexicalTarget); err != nil || string(b) != "lexical" {
		t.Fatalf("lexically-resolved target content = %q, err %v; want lexical", b, err)
	}
}

func TestAllowedRootsRejectSymlinkDotdotEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	subdir := filepath.Join(outside, "sub")
	if err := os.MkdirAll(subdir, 0755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(outside, "new.txt")
	if err := os.Symlink(subdir, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	spelled := filepath.Join(root, "link") + string(filepath.Separator) + ".." + string(filepath.Separator) + filepath.Base(target)
	script := fmt.Sprintf(`package main

import "os"

func WriteIt() error {
	return os.WriteFile(%q, []byte("escape"), 0644)
}
`, spelled)
	fname := filepath.Join(root, "taskfile.go")
	if err := os.WriteFile(fname, []byte(script), 0644); err != nil {
		t.Fatal(err)
	}
	e := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	if _, err := e.RunFile(context.Background(), fname, "WriteIt"); err == nil ||
		!strings.Contains(err.Error(), "outside the allowed roots") {
		t.Fatalf("expected outside-root rejection, got %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("outside target exists or stat failed: %v", err)
	}
}

func spelledPath(parts ...string) string {
	return strings.Join(parts, string(filepath.Separator))
}

func mustMkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatal(err)
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func testSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func writeTaskfile(t *testing.T, root, script string) string {
	t.Helper()
	fname := filepath.Join(root, "taskfile.go")
	if err := os.WriteFile(fname, []byte(script), 0644); err != nil {
		t.Fatal(err)
	}
	return fname
}

func mkdirAllErrorTaskfile(path string) string {
	return fmt.Sprintf(`package main

import "os"

func MakeIt() string {
	if err := os.MkdirAll(%q, 0755); err != nil {
		return err.Error()
	}
	return ""
}
`, path)
}

func walkErrorTaskfile(root string) string {
	return fmt.Sprintf(`package main

import (
	"os"
	"path/filepath"
)

func WalkIt() string {
	err := filepath.Walk(%q, func(path string, info os.FileInfo, err error) error {
		return err
	})
	if err == nil {
		return ""
	}
	return err.Error()
}
`, root)
}

func TestAllowedRootsMkdirAllRecursiveResolution(t *testing.T) {
	tests := []struct {
		name    string
		arrange func(t *testing.T, base string) (root, spelled, check string)
		reject  bool
	}{
		{
			name: "reject through missing dotdot",
			arrange: func(t *testing.T, root string) (string, string, string) {
				outside := t.TempDir()
				subdir := filepath.Join(outside, "sub")
				mustMkdirAll(t, subdir)
				testSymlink(t, subdir, filepath.Join(root, "link"))
				testSymlink(t, root, filepath.Join(outside, "back"))
				return root, spelledPath(filepath.Join(root, "link"), "..", "missing", "..", "back", "new"), filepath.Join(outside, "missing")
			},
			reject: true,
		},
		{
			name: "reject escape through created dotdot",
			arrange: func(t *testing.T, parent string) (string, string, string) {
				root := filepath.Join(parent, "root")
				if err := os.Mkdir(root, 0755); err != nil {
					t.Fatal(err)
				}
				return root, spelledPath(filepath.Join(root, "missing"), "..", "..", "escape"), filepath.Join(parent, "escape")
			},
			reject: true,
		},
		{
			name: "reject symlink after created dotdot",
			arrange: func(t *testing.T, root string) (string, string, string) {
				outside := t.TempDir()
				testSymlink(t, outside, filepath.Join(root, "linkout"))
				return root, spelledPath(filepath.Join(root, "missing"), "..", "linkout", "new"), filepath.Join(outside, "new")
			},
			reject: true,
		},
		{
			name: "allow inside through created dotdot",
			arrange: func(t *testing.T, root string) (string, string, string) {
				return root, spelledPath(filepath.Join(root, "missing"), "..", "deep", "new"), filepath.Join(root, "deep", "new")
			},
		},
		{
			name: "allow reentering the root",
			arrange: func(t *testing.T, parent string) (string, string, string) {
				root := filepath.Join(parent, "project")
				if err := os.Mkdir(root, 0755); err != nil {
					t.Fatal(err)
				}
				return root, spelledPath("..", "project", "cache"), filepath.Join(root, "cache")
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root, spelled, check := tc.arrange(t, t.TempDir())
			script := mkdirAllErrorTaskfile(spelled)
			fname := writeTaskfile(t, root, script)
			e := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
			got, err := e.RunFile(context.Background(), fname, "MakeIt")
			msg, _ := got.(string)
			if !tc.reject {
				if err != nil || msg != "" {
					t.Fatalf("MakeIt result = %v, %v", got, err)
				}
				if st, statErr := os.Stat(check); statErr != nil || !st.IsDir() {
					t.Fatalf("inside target stat = %v, %v", st, statErr)
				}
				return
			}
			rejected := err != nil && strings.Contains(err.Error(), "outside the allowed roots")
			if err == nil {
				rejected = strings.Contains(msg, "outside the allowed roots")
			}
			if !rejected {
				t.Fatalf("MakeIt result = %v, %v; want outside-root rejection", got, err)
			}
			if _, statErr := os.Stat(check); !os.IsNotExist(statErr) {
				t.Fatalf("outside target exists or stat failed: %v", statErr)
			}
		})
	}
}

func TestAllowedRootsMkdirAllReportsBrokenSymlink(t *testing.T) {
	root := t.TempDir()
	testSymlink(t, filepath.Join(root, "missing"), filepath.Join(root, "link"))
	script := mkdirAllErrorTaskfile(filepath.Join(root, "link"))
	fname := writeTaskfile(t, root, script)
	e := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	got, err := e.RunFile(context.Background(), fname, "MakeIt")
	if err != nil {
		t.Fatalf("MakeIt: %v", err)
	}
	if msg, _ := got.(string); !strings.Contains(msg, "file exists") {
		t.Fatalf("MakeIt error = %q, want file exists", got)
	}
}

func TestAllowedRootsWalkIgnoresOutboundChildSymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "zfile"), "inside")
	testSymlink(t, outside, filepath.Join(root, "aalink"))
	script := walkErrorTaskfile(root)
	fname := writeTaskfile(t, root, script)
	e := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	got, err := e.RunFile(context.Background(), fname, "WalkIt")
	if err != nil {
		t.Fatalf("WalkIt: %v", err)
	}
	if msg, _ := got.(string); msg != "" {
		t.Fatalf("WalkIt error = %q, want success", got)
	}
}

func TestAllowedRootsRejectWalkEscapeThroughLexicalDescendant(t *testing.T) {
	root := t.TempDir()
	outsideA := t.TempDir()
	outsideB := t.TempDir()
	realdir := filepath.Join(root, "real")
	mustMkdirAll(t, realdir)
	mustWriteFile(t, filepath.Join(realdir, "x"), "inside")
	mustMkdirAll(t, filepath.Join(outsideA, "sub"))
	mustWriteFile(t, filepath.Join(outsideB, "x"), "outside")
	for link, target := range map[string]string{
		filepath.Join(root, "link"):     filepath.Join(outsideA, "sub"),
		filepath.Join(outsideA, "back"): realdir,
		filepath.Join(root, "back"):     outsideB,
	} {
		testSymlink(t, target, link)
	}

	spelled := spelledPath(filepath.Join(root, "link"), "..", "back", ".")
	script := walkErrorTaskfile(spelled)
	fname := writeTaskfile(t, root, script)
	e := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	got, err := e.RunFile(context.Background(), fname, "WalkIt")
	if err != nil {
		t.Fatalf("WalkIt: %v", err)
	}
	if msg, _ := got.(string); !strings.Contains(msg, "outside the allowed roots") {
		t.Fatalf("WalkIt error = %q, want outside-root rejection", got)
	}
}

func TestAllowedRootsRejectRelativeSymlinkTargetAtKernelParent(t *testing.T) {
	root := t.TempDir()
	deep := filepath.Join(root, "a", "b")
	mustMkdirAll(t, deep)
	mustMkdirAll(t, filepath.Join(root, "c"))
	testSymlink(t, filepath.Join(root, "c"), filepath.Join(deep, "link"))

	spelled := spelledPath(filepath.Join(deep, "link"), "..", "newlink")
	script := fmt.Sprintf(`package main

import "os"

func LinkIt() error {
	return os.Symlink("../../victim", %q)
}
`, spelled)
	fname := writeTaskfile(t, root, script)
	e := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	if _, err := e.RunFile(context.Background(), fname, "LinkIt"); err == nil ||
		!strings.Contains(err.Error(), "outside the allowed roots") {
		t.Fatalf("expected outside-root rejection, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "newlink")); !os.IsNotExist(err) {
		t.Fatalf("escaped symlink exists or stat failed: %v", err)
	}
}

func TestCreateTempPreservesSymlinkDotdotSpelling(t *testing.T) {
	root := t.TempDir()
	realdir := filepath.Join(root, "realdir")
	subdir := filepath.Join(realdir, "sub")
	mustMkdirAll(t, subdir)
	mustMkdirAll(t, filepath.Join(realdir, "x"))
	testSymlink(t, subdir, filepath.Join(root, "link"))

	dir := spelledPath("link", "..", "x")
	script := fmt.Sprintf(`package main

import "os"

func TempName() string {
	f, err := os.CreateTemp(%q, "f")
	if err != nil {
		return err.Error()
	}
	defer f.Close()
	return f.Name()
}
`, dir)
	fname := writeTaskfile(t, root, script)
	e := minigo.NewEngine(root, testAssets)
	got, err := e.RunFile(context.Background(), fname, "TempName")
	if err != nil {
		t.Fatalf("TempName: %v", err)
	}
	wantPrefix := dir + string(filepath.Separator) + "f"
	if name, _ := got.(string); !strings.HasPrefix(name, wantPrefix) {
		t.Fatalf("TempName = %q, want prefix %q", got, wantPrefix)
	}
}

func runGlobIt(t *testing.T, scriptDir, engineCwd, pattern string) any {
	t.Helper()
	script := fmt.Sprintf(`package main

import "path/filepath"

func GlobIt() string {
	m, err := filepath.Glob(%q)
	if err != nil || len(m) == 0 {
		return ""
	}
	return m[0]
}
`, pattern)
	fname := writeTaskfile(t, scriptDir, script)
	e := minigo.NewEngine(engineCwd, testAssets)
	got, err := e.RunFile(context.Background(), fname, "GlobIt")
	if err != nil {
		t.Fatalf("GlobIt: %v", err)
	}
	return got
}

func TestGlobPreservesRelativeSymlinkDotdotSpelling(t *testing.T) {
	root := t.TempDir()
	realdir := filepath.Join(root, "realdir")
	subdir := filepath.Join(realdir, "sub")
	mustMkdirAll(t, subdir)
	xdir := filepath.Join(realdir, "x")
	mustMkdirAll(t, xdir)
	mustWriteFile(t, filepath.Join(xdir, "file"), "real")
	testSymlink(t, subdir, filepath.Join(root, "link"))

	pattern := spelledPath("link", "..", "x") + string(filepath.Separator) + "file"
	if got := runGlobIt(t, root, root, pattern); got != pattern {
		t.Fatalf("GlobIt = %q, want %q", got, pattern)
	}
}

func TestGlobParentRelativeWildcardStaysRelative(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(parent, "notes.txt"), "x")
	want := spelledPath("..", "notes.txt")
	if got := runGlobIt(t, root, root, "../"+`*`+".txt"); got != want {
		t.Fatalf("GlobIt = %q, want %q", got, want)
	}
}

func TestGlobDotWildcardMatchesHostShape(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "notes.txt"), "x")
	if got := runGlobIt(t, root, root, "./"+`*`+".txt"); got != "notes.txt" {
		t.Fatalf("GlobIt = %q, want %q", got, "notes.txt")
	}
}

func TestGlobRecursiveWildcardAcrossCwdSymlink(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	cwdtarget := filepath.Join(real, "a", "b")
	nested := filepath.Join(base, "nested")
	mustMkdirAll(t, cwdtarget)
	mustMkdirAll(t, nested)
	mustWriteFile(t, filepath.Join(real, "notes.txt"), "good")
	testSymlink(t, real, filepath.Join(nested, "link"))
	cwd := filepath.Join(nested, "link", "a", "b")

	pattern := spelledPath("..", "..", "..") + string(filepath.Separator) + "*" + string(filepath.Separator) + "notes.txt"
	want := spelledPath("..", "..", "..", "real", "notes.txt")
	if got := runGlobIt(t, cwdtarget, cwd, pattern); got != want {
		t.Fatalf("GlobIt = %q, want %q", got, want)
	}
}

func TestHostStubPackage(t *testing.T) {
	e := newEngine(t)
	// the in-repo stub path resolves to intrinsics, never the stub bodies
	if got := run(t, e, "../testdata/hostpkg", "EnvPath"); got == "" {
		t.Fatal("host.Getenv(PATH) should return the host PATH")
	}
	if got := run(t, e, "../testdata/hostpkg", "Argc"); got.(int64) < 1 {
		t.Fatalf("host.Args should be non-empty, got %v", got)
	}
	if got := run(t, e, "../testdata/hostpkg", "Host"); got == "" || got == "err" {
		t.Fatalf("host.Hostname: got %v", got)
	}
	if got := run(t, e, "../testdata/hostpkg", "Cwd"); got != "ok" {
		t.Fatalf("host.Getwd: got %v", got)
	}
	if diff := cmp.Diff("foo|foo1|baz.T", run(t, e, "../testdata/importmgr", "AliasRun")); diff != "" {
		t.Fatalf("importmanager aliases (-want +got): %s", diff)
	}
	if diff := cmp.Diff("ok", run(t, e, "../testdata/importmgr", "ManagerRef")); diff != "" {
		t.Fatalf("importmanager type reference (-want +got): %s", diff)
	}
	if diff := cmp.Diff("12|{\"x\":[1,2]}|json: unknown field \"zzz\"|9007199254740993|bis|1e2|json: unknown field \"bad\"|2|7|{\"u\":18446744073709551615}|json: cannot unmarshal number 1e309 into Go value of type float64|inf|s|json: cannot unmarshal number 1e300 into Go struct field .f of type main.F32|json: unknown field \"bad\"|json: unknown field \"bad\"|ok|{\"k\":1}", run(t, e, "../testdata/jsondec", "main")); diff != "" {
		t.Fatalf("bound json decoder/rawmessage (-want +got): %s", diff)
	}
	// host.Exit never terminates the host, like os.Exit
	_, err := e.Run(context.Background(), "../testdata/hostpkg", "Exit")
	if err == nil || !strings.Contains(err.Error(), "cannot terminate the host") {
		t.Fatalf("host.Exit must trap, got %v", err)
	}
	// restricted engines drop the environment surface
	td, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	re := minigo.NewEngine("..", testAssets, minigo.WithAllowedRoots(td))
	if _, err := re.Run(context.Background(), "../testdata/hostpkg", "EnvPath"); err == nil {
		t.Fatal("host.Getenv must be unbound under AllowedRoots")
	}
}

func TestFeatures(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		fn   string
		want runtime.Value
	}{
		// spread calls
		{"Spread", int64(36)},
		// compound assign & ++/-- on fields, indices, derefs
		{"CompoundOps", int64(172)},
		{"PtrOps", int64(12)},
		// labels, break/continue L, goto
		{"LabeledBreak", int64(3)},
		{"LabeledContinue", int64(16)},
		{"GotoSkip", int64(5)},
		{"LabeledSwitch", int64(3)},
		{"SelectLabel", int64(2)},
		// interfaces: dispatch, embedding, satisfaction
		{"InterfaceDispatch", int64(16)},
		{"EmbeddedMethod", int64(25)},
		{"IfaceHolds", int64(1)},
		// assertions + type switches
		{"AssertFail", false},
		{"TypeSwitch", int64(120)},
		{"TypeSwitchBind", "hey!"},
		{"AssertPanic", int64(99)},
		{"NilAssert", int64(1)},
		// nil-slice semantics + comma-ok zero + elided literal types
		{"NilRange", int64(0)},
		{"AppendNil", int64(4)},
		{"CommaOkZero", int64(5)},
		{"ElidedLits", int64(19)},
		{"NamedElided", int64(5)},
		// named types over composite literals
		{"NamedCompArr", int64(3)},
		{"NamedCompSlice", int64(4)},
		{"NamedCompMap", int64(5)},
		{"NamedCompPtrElided", int64(3)},
		// generics
		{"GenericFns", int64(42)},
		{"GenericConvert", int64(42)},
		{"GenericType", int64(42)},
		// range-over-func (iter.Seq/Seq2)
		{"SeqIter", int64(60)},
		{"SeqIter2", int64(5)},
		{"SeqBreak", int64(10)},
		{"SeqContinue", int64(40)},
		{"SeqReturn", "early exit"},
		{"SeqGenerator", int64(10)},
		{"SeqNoVars", int64(3)},
		{"SeqNested", int64(90)},
		{"SeqBodyPanic", int64(42)},
		{"SeqYieldAfterFalse", int64(7)},
		{"SeqDefer", int64(9)},
		{"SeqNamed", int64(6)},
		{"SeqLabelBreak", int64(1)},
		{"SeqGotoLoop", int64(9)},
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/features", c.fn)
		if diff := cmp.Diff(c.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", c.fn, diff)
		}
	}
	// comma-ok assert returns a tuple
	got := run(t, e, "../testdata/features", "AssertOK")
	tp, ok := got.(*runtime.Tuple)
	if !ok || len(tp.Elems) != 2 || tp.Elems[0] != int64(2) || tp.Elems[1] != true {
		t.Fatalf("AssertOK: got %v", got)
	}
}

func TestSpecialForms(t *testing.T) {
	e := minigo.NewEngine("..", testAssets)
	e.Bind("example.com/dsl", map[string]runtime.Value{})

	twice := func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
		v, err := ctx.Eval(call.Call.Args[0])
		if err != nil {
			return nil, err
		}
		n, ok := v.(int64)
		if !ok {
			return nil, ctx.Errorf(call.Call, "Twice arg is %T, want int", v)
		}
		return n * 2, nil
	}
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/dsl", Name: "Twice"}, twice)
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/dsl", Name: "Show"},
		func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
			// the quoted arg renders as source, never evaluated
			return ctx.Format(call.Call.Args[0]), nil
		})
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/dsl", Name: "Skipped"},
		func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
			return int64(42), nil // arg never evaluated -> no panic
		})
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/dsl", Name: "SymOf"},
		func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
			id, err := ctx.ResolveSymbol(call.Call.Args[0])
			if err != nil {
				return nil, err
			}
			return id.PackagePath + "::" + id.Name, nil
		})
	// Resolve maps a symbol expr to its value lazily — call it to prove
	// the materialized function arrived intact.
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/dsl", Name: "ResOf"},
		func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
			v, err := ctx.Resolve(call.Call.Args[0])
			if err != nil {
				return nil, err
			}
			return ctx.Call(v, []runtime.Value{"go"})
		})
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/dsl", Name: "ResOf0"},
		func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
			v, err := ctx.Resolve(call.Call.Args[0])
			if err != nil {
				return nil, err
			}
			return ctx.Call(v, nil)
		})
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/dsl", Name: "ResIdent"},
		func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
			return ctx.Resolve(call.Call.Args[0])
		})
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/dsl", Name: "TypeName"},
		func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
			td, err := ctx.ResolveType(call.Call.Args[0])
			if err != nil {
				return nil, err
			}
			return td.Name, nil
		})
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/dsl", Name: "TypeKind"},
		func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
			td, err := ctx.ResolveType(call.Call.Args[0])
			if err != nil {
				return nil, err
			}
			return int64(td.Kind), nil
		})

	cases := []struct {
		fn   string
		want runtime.Value
	}{
		{"TwiceIt", int64(44)}, // Eval sees caller's local x=21
		{"Quoted", "y + 1"},    // quoted, unevaluated source
		{"Lazy", int64(42)},    // handler never Evals -> boom() never runs
		// ResolveSymbol resolves through the import table only: lazyboom's
		// panicking init must not run, proving index-level laziness.
		{"SymPkg", "github.com/podhmo/minigo/testdata/lazyboom::Get"},
		{"SymGreet", "github.com/podhmo/minigo/testdata/greet::Hello"},
		// Resolve maps the symbol to its value; ResOf calls it.
		{"ResGreet", "hi go"},
		{"ResSelf", int64(44)},
		{"ResLocal", int64(33)},
		// ResolveType answers type queries on quoted type expressions.
		{"TypeNamed", "Point"},
		{"TypeBuiltin", "int"},
		{"TypeSlice", int64(runtime.KindSlice)},
		{"TypePtr", int64(runtime.KindPointer)},
		{"TypeParamInt", "int"},
		{"TypeParamInfer", "int"},
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/special", c.fn)
		if diff := cmp.Diff(c.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", c.fn, diff)
		}
	}
	// a bare ident resolves to a member of the caller's own package
	got := run(t, e, "../testdata/special", "SymSelf")
	s, ok := got.(string)
	if !ok || !strings.HasSuffix(s, "::TwiceIt") {
		t.Fatalf("SymSelf: got %v", got)
	}
	// a local variable is not a package symbol — the handler's error
	// surfaces through Run
	_, err := e.Run(context.Background(), "../testdata/special", "SymLocal")
	if err == nil || !strings.Contains(err.Error(), "local variable") {
		t.Fatalf("SymLocal: expected local-variable error, got %v", err)
	}
	// a local variable shadowing an import alias is not a package symbol
	_, err = e.Run(context.Background(), "../testdata/special", "SymShadow")
	if err == nil || !strings.Contains(err.Error(), "local variable") {
		t.Fatalf("SymShadow: expected local-variable error, got %v", err)
	}
}

func TestHostPolicy(t *testing.T) {
	// deny the whole os package: bound but empty — script sees "undefined"
	e := minigo.NewEngine("..", testAssets, minigo.WithHostPolicy(func(path, sym string) bool {
		return path != "os"
	}))
	if got := run(t, e, "../testdata/hostpolicy", "PolicyOK"); got != "OK" {
		t.Fatalf("PolicyOK: got %v", got)
	}
	_, err := e.Run(context.Background(), "../testdata/hostpolicy", "PolicyDenied")
	if err == nil || !strings.Contains(err.Error(), "Getenv") {
		t.Fatalf("os.Getenv must be denied by policy, got %v", err)
	}
}

func TestBoundPackages(t *testing.T) {
	e := minigo.NewEngine("..", testAssets, minigo.WithHostPolicy(func(path, sym string) bool {
		return !(path == "example.com/probe" && sym == "Denied")
	}))
	e.Bind("example.com/probe", map[string]runtime.Value{
		"B": int64(2), "A": int64(1), "Denied": int64(3),
	})

	paths := e.BoundPackages()
	for _, want := range []string{"encoding/json", "example.com/probe", "fmt"} {
		if !slices.Contains(paths, want) {
			t.Errorf("BoundPackages missing %q: %v", want, paths)
		}
	}
	if !slices.IsSorted(paths) {
		t.Errorf("BoundPackages not sorted: %v", paths)
	}
	if got := repl.New(e).BoundPackages(); !slices.Contains(got, "example.com/probe") {
		t.Errorf("REPL session must inherit user binds: %v", got)
	}

	syms, ok := e.BoundSymbols("example.com/probe")
	if !ok {
		t.Fatal("BoundSymbols: example.com/probe should be bound")
	}
	if diff := cmp.Diff([]string{"A", "B"}, syms); diff != "" {
		t.Errorf("BoundSymbols (-want +got):\n%s", diff)
	}
	if _, ok := e.BoundSymbols("encoding/base32"); ok {
		t.Error("BoundSymbols: encoding/base32 is not bound")
	}
}

func TestDeclTypes(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		fn   string
		want runtime.Value
	}{
		{"ZeroStruct", int64(0)},
		{"PkgLevelTypedZero", int64(1)},
		{"TypedNils", int64(304)},
		{"NilOps", int64(1)},
		{"PtrNil", int64(1)},
		{"IfaceNilBoxes", int64(1)},
		{"FuncNil", int64(1)},
		{"LocalType", int64(5)},
		{"LocalTypeAssert", int64(3)},
		{"PtrElems", int64(16)},
		{"NamedPtrVar", int64(1)},
		{"MapKeyIdent", int64(10)},
		{"ArrKeyIdent", int64(16)},
		{"NamedReturnNil", int64(1)},
		{"ReturnNilTyped", int64(1)},
		{"ParamIfaceBox", int64(1)},
		{"InferCalls", int64(42)},
		{"GenericZero", int64(1)},
		{"ConstraintOK", int64(42)},
		{"SliceElemBox", int64(1)},
		{"SliceAlias", int64(1)},
		{"VarargZero", int64(8)}, // 0+1 from empty rest; 3+4 from 3 elems
		{"MapMissZero", int64(1)},
		{"NamedZero", int64(1)},
		{"MultiReturnBox", int64(1)},
		{"NamedIdent", 36.5*9/5 + 32}, // Celsius keeps its declared type
		{"NamedOps", "a!"},
		{"NamedStore", int64(42)},
		{"NamedAssert", int64(4)},
		{"MapBindZero", int64(1)},
		{"FieldHoleZero", int64(1)},
		{"AssignOK", int64(42)},
		{"IfaceNilOK", int64(1)},
		{"NamedPtrIface", int64(6)},
		{"NamedUnary", int64(-4)},
		{"AliasBindOK", int64(1)},
		{"StructAliasOK", int64(3)},
		{"AnonStructOK", int64(4)},
		{"PtrElemOK", int64(7)},
		{"BoxStoreOK", int64(5)},
		{"MapAliasOK", int64(9)},
		{"SliceElemTyped", int64(7)},
		{"ChanElemTyped", int64(3)},
		{"ConstTyped", int64(6)},
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/decltypes", c.fn)
		if diff := cmp.Diff(c.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", c.fn, diff)
		}
	}
}

func TestDeclAssignability(t *testing.T) {
	e := newEngine(t)
	// `var x T = v` and `x = v` enforce assignability at bind/store time —
	// named types, basic families, interface method sets and typed-nil
	// shapes all check like the Go type checker, but only when the
	// statement actually runs (the compiler stays total).
	bads := []struct {
		fn  string
		sub string
	}{
		{"AssignBadInt", "cannot use"},
		{"AssignBadNamed", "cannot use"},
		{"AssignMix", "mismatched types"},
		{"IfaceBad", "cannot use"},
		{"NilBadShape", "cannot use"},
		{"MapBindTrap", "cannot use"},
		{"NoInheritBad", "no field or method"},
		{"IfaceNilBad", "cannot use"},
		{"ChainHoleBad", "cannot use"},
		{"StructNamedBad", "cannot use"},
		{"PtrElemBad", "cannot use"},
		{"BoxStoreBad", "cannot use"},
		{"MapRebindBad", "cannot use"},
		{"SliceRebindBad", "cannot use"},
	}
	for _, c := range bads {
		if _, err := e.Run(context.Background(), "../testdata/decltypes", c.fn); err == nil ||
			!strings.Contains(err.Error(), c.sub) {
			t.Fatalf("%s: expected %q trap, got %v", c.fn, c.sub, err)
		}
	}
}

func TestConstraintRejects(t *testing.T) {
	e := newEngine(t)
	// TakesNum[bool]: bool does not satisfy ~int|~string — the type
	// instantiation itself traps, like the Go type checker.
	_, err := e.Run(context.Background(), "../testdata/decltypes", "ConstraintBad")
	if err == nil || !strings.Contains(err.Error(), "constraint") {
		t.Fatalf("ConstraintBad: expected constraint trap, got %v", err)
	}
	// A bare `~T` constraint term spells itself (~[]int), not *ast.UnaryExpr.
	_, err = e.Run(context.Background(), "../testdata/decltypes", "ConstraintTildeBad")
	if err == nil || !strings.Contains(err.Error(), "~[]int") ||
		strings.Contains(err.Error(), "UnaryExpr") {
		t.Fatalf("ConstraintTildeBad: expected ~[]int in trap, got %v", err)
	}
}

func TestCompositeConstraintDeclarationContext(t *testing.T) {
	e := newEngine(t)
	got, err := e.Run(context.Background(), "../testdata/constraintcomposite", "Positive")
	if err != nil {
		t.Fatalf("Positive: %v", err)
	}
	if diff := cmp.Diff(int64(7), got); diff != "" {
		t.Fatalf("Positive mismatch (-want +got):\n%s", diff)
	}

	bads := []struct {
		fn  string
		sub string
	}{
		// WrongS's element is main.N, not the clib.N named by the constraint.
		{"WrongTildeNamed", "~[]N"},
		{"WrongTildeAnon", "~[]N"},
		{"WrongExactFunc", "func()"},
		{"WrongExactAnon", "[]N"},
		// A defined type is not the unnamed exact type []N even when its
		// underlying type is.
		{"ExactNamed", "[]N"},
		// ~[]int would require the element itself to erase to int; N stays named.
		{"TildeInt", "~[]int"},
		// An explicitly bound E must be substituted before []E is compared.
		{"FullyBoundTildeInt", "type argument S"},
		// Underlying comparison must preserve the channel direction.
		{"ChanBidirectionalAsRecv", "~<-chan N"},
		{"ChanRecvAsBidirectional", "~chan N"},
	}
	for _, c := range bads {
		_, err := e.Run(context.Background(), "../testdata/constraintcomposite", c.fn)
		if err == nil || !strings.Contains(err.Error(), "does not satisfy constraint") ||
			!strings.Contains(err.Error(), c.sub) {
			t.Fatalf("%s: expected %q constraint trap, got %v", c.fn, c.sub, err)
		}
	}
}

func TestGo1267(t *testing.T) {
	e := newEngine(t)
	// Go 1.26/1.27 language deltas; every expected value was verified
	// against go1.27.1 running the same program.
	cases := []struct {
		fn   string
		want runtime.Value
	}{
		// 1.26: new(expr) — allocates a copy, not an alias
		{"NewTypeForm", int64(0)},
		{"NewExprVar", int64(5)},
		{"NewExprCall", int64(42)},
		{"NewExprStruct", int64(7)},
		{"NewExprSelector", int64(3)},
		{"NewExprSlice", int64(3)},
		{"NewExprSliceAssign", int64(10)},
		{"NewExprNamedSlice", int64(4)},
		{"NewExprMapAssign", int64(41)},
		{"NewExprGenericCall", int64(42)},
		// 1.26: self-referential type constraints (A Adder[A])
		{"SelfRefCons", int64(7)},
		{"SelfRefConsInfer", int64(5)},
		// a named constraint's type set constrains, not just its methods
		{"NamedConsTypeSet", int64(38)},
		// 1.27: promoted fields as composite-literal keys
		{"PromotedLitKey", int64(11)},
		{"PromotedLitNested", int64(7)},
		{"PromotedLitShadow", int64(3)},
		{"PromotedLitGeneric", int64(6)},
		{"PromotedReadWrite", int64(9)},
		{"PromotedAddrIdentity", int64(8)},
		{"PromotedStoreRhsFirst", int64(7)},        // RHS runs before the nil panic at the store
		{"PromotedIndexStoreRhsFirst", int64(905)}, // nil *PRA2 pins the path — the deeper PRBB.In is not written
		// 1.27: generalized inference — a generic function infers from
		// the func-typed slot it is bound to
		{"InferAssign", int64(42)},
		{"InferComposite", int64(42)},
		{"InferSend", int64(42)},
		{"InferConvert", int64(42)},
		{"InferArg", int64(42)},
		{"InferReturn", int64(42)},
		// a receiver may rename its type's parameters
		{"RecvRename", int64(5)},
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/go1267", c.fn)
		if diff := cmp.Diff(c.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", c.fn, diff)
		}
	}
	bads := []struct {
		fn  string
		sub string
	}{
		{"SelfRefConsBad", "does not satisfy"},      // Plain lacks Add — Adder rejects it
		{"NamedConsTypeSetBad", "does not satisfy"}, // string is not ~int|~float64
		{"AmbigLitBad", "ambiguous"},                // X lives on both embeds
		{"PromotedPtrPanic", "nil pointer"},         // promoted field through nil *E1
		{"PromotedDeepPtrPanic", "nil pointer"},     // deeper field, still a nil deref
		{"PromotedNilMethodAmbig", "ambiguous"},     // field ties a nil-path method
		{"PromotedPtrWritePanic", "nil pointer"},    // promoted write through nil *E1
		{"PromotedPtrAddrPanic", "nil pointer"},     // &p.V through nil *E1
	}
	for _, c := range bads {
		if _, err := e.Run(context.Background(), "../testdata/go1267", c.fn); err == nil ||
			!strings.Contains(err.Error(), c.sub) {
			t.Fatalf("%s: expected %q error, got %v", c.fn, c.sub, err)
		}
	}
}

func TestGo127(t *testing.T) {
	// Method type parameters (`func (l List[E]) Reduce[R any]`) are a
	// hard parse error in go/parser before go1.27, so the fixture only
	// loads when the host toolchain is new enough.
	if !toolchainAtLeast(1, 27) {
		t.Skip("generic-method syntax needs go1.27+ go/parser")
	}
	e := newEngine(t)
	// 1.27: generic methods — explicit instantiation, arg inference,
	// method expressions, non-generic receivers, promotion through
	// embedding, binding to a func-typed slot.
	cases := []struct {
		fn   string
		want runtime.Value
	}{
		{"GenMethodInfer", int64(6)},
		{"GenMethodExplicit", int64(10)},
		{"GenMethodExpr", int64(9)},
		{"GenMethodConcreteRecv", int64(22)},
		{"GenMethodPromoted", int64(6)},
		{"InferMethodAssign", int64(13)},
		{"GenMethodInstCache", "main.GA/main.GB main.GB/main.GB main.GA/main.GA int/main.GB main.GB/[]main.GA;" +
			"main.GA/main.GB main.GB/main.GB main.GA/main.GA int/main.GB main.GB/[]main.GA;"},
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/go127", c.fn)
		if diff := cmp.Diff(c.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", c.fn, diff)
		}
	}
	// generic methods leave the interface method set: Impl has
	// Call[T any] but does not satisfy `interface{ Call(int) int }`.
	if _, err := e.Run(context.Background(), "../testdata/go127", "GenMethodIfaceBad"); err == nil ||
		!strings.Contains(err.Error(), "cannot use") {
		t.Fatalf("GenMethodIfaceBad: expected cannot-use error, got %v", err)
	}
}

func TestPromotedMethodResolution(t *testing.T) {
	e := newEngine(t)
	// Go's promotion rule is breadth-first: the shallowest embed depth
	// wins and a same-depth collision is an ambiguous selector. The
	// promoted method walk used to be DFS first-wins — a deeper method
	// could shadow a shallower one — and is now unified with the field
	// walk. Values verified against `go run` (see fixture comments).
	goods := []struct {
		fn   string
		want runtime.Value
	}{
		{"ShadowOrder", "shallow"},
		{"ShadowMethodExpr", "shallow"},
		{"ShadowBoundMethod", "shallow"},
		{"ShadowIface", "shallow"},
		{"IfaceOnlyDispatch", "shallow"},
		{"NilEmbedPtrRecv", "nil-recv"},
		{"NilEmbedPtrRecvMid", "nil-recv"},
		{"RecField", int64(3)},
	}
	for _, c := range goods {
		got := run(t, e, "../testdata/methoddepth", c.fn)
		if diff := cmp.Diff(c.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", c.fn, diff)
		}
	}
	// Same-depth collisions trap "ambiguous selector" — the runtime
	// stand-in for Go's compile-time rejection — and nil-embed value
	// receivers panic on the implicit dereference.
	bads := []struct {
		fn  string
		sub string
	}{
		{"Ambig", "ambiguous"},
		{"IfaceAmbig", "ambiguous"},
		{"IfaceMethodAmbig", "ambiguous"},
		{"NilEmbedPtrRecvDeep", "nil pointer"},
		{"NilEmbedValRecv", "nil pointer"},
		{"NilEmbedValRecvDeep", "nil pointer"},
		{"MissingPromotedMethodExpr", "type *MexOuter has no method Missing"},
		{"MissingPromotedValueMethodExpr", "type MexOuter has no method Missing"},
		{"NilPromotedMethodExpr", "nil pointer"},
		{"MissingIfaceMethodExpr", "type *MexIfaceOuter has no method Missing"},
		{"NilIfacePromotedMethodExpr", "nil pointer"},
		{"MissingPrivateMethodExpr", "has no method privateReview"},
		{"RecNoMember", "has no field or method"},
	}
	for _, c := range bads {
		if _, err := e.Run(context.Background(), "../testdata/methoddepth", c.fn); err == nil ||
			!strings.Contains(err.Error(), c.sub) {
			t.Fatalf("%s: expected %q error, got %v", c.fn, c.sub, err)
		}
	}
	if _, err := e.Run(context.Background(), "../testdata/methoddepth", "MissingPromotedMethodExpr"); err != nil {
		var trap *runtime.Trap
		if !errors.As(err, &trap) || trap.StableCode() != runtime.TrapCodeUndefined {
			t.Fatalf("MissingPromotedMethodExpr trap code = %v, want %s (err %v)", trap, runtime.TrapCodeUndefined, err)
		}
	}
}

func TestInitOrderIssue1535(t *testing.T) {
	e := newEngine(t)
	for _, tc := range []struct {
		fn   string
		want any
	}{
		{"FPromotedDirect", int64(7)},
		{"FPromotedInit", true},
		{"FPreinitAddress", "true 1 1"},
		{"FPreinitValue", "0 1"},
		{"FGenericFalseDep", "1 2"},
		{"FGenericMissingDep", true},
		{"FGenericMissingDepOrder", int64(1)},
		{"FGenericOwnMethodDep", "42 42"},
		{"FGenericEnvScope", "42 42"},
		{"FPreinitWriteNoInit", "7 7"},
		{"FPreinitWriteExplicitZero", "7 0"},
		{"FAliasDefinedChainDep", "42 42"},
		{"FGenericNoDoubleSubst", "42 42"},
		{"FGenericPromotedValueDep", "42 42"},
		{"FPreinitLazyCell", "init;|true 42 42"},
		{"FPreinitLazyZero", "read;init;|1 42"},
		{"FPreinitLazyPointerZero", "read;init;|1 42"},
		{"FPreinitLazyTypeOp", "read;init;|*int 42"},
		{"FPreinitLazyConcurrentRead", "0 3"},
		{"FPreinitLazyConcurrentPrepareFrame", "10000 3"},
		{"FGenericBindingDepthDep", "42 42"},
		{"FGenericDefinedChainDep", "42 42 99"},
		{"FGenericAliasDefinedChainDep", "42 42"},
		{"FGenericAliasOwnMethodDep", "42 42"},
	} {
		t.Run(tc.fn, func(t *testing.T) {
			if diff := cmp.Diff(tc.want, run(t, e, "../testdata/initorder1535", tc.fn)); diff != "" {
				t.Fatalf("%s() mismatch (-want +got):\n%s", tc.fn, diff)
			}
		})
	}
	if _, err := e.Run(context.Background(), "../testdata/initorder1535", "FDefinedChainNoBaseMethod"); err == nil ||
		!strings.Contains(err.Error(), "wrap0 has no field or method own") {
		t.Fatalf("FDefinedChainNoBaseMethod: expected base-method rejection, got %v", err)
	}
}

func TestMethodSetDepthContests(t *testing.T) {
	e := newEngine(t)
	// The shared method set must answer the same depth contests the
	// value walk did — each case verified against `go run`:
	// an interface requirement at depth 1 beats a deeper same-name
	// promotion, and a defined type promotes through its underlying
	// struct's anonymous fields (see fixture comments in msetchk).
	if got := run(t, e, "../testdata/msetchk", "F2"); got != "u" {
		t.Errorf("F2: want %q, got %v", "u", got)
	}
	if got := run(t, e, "../testdata/msetchk", "F3"); got != "inner" {
		t.Errorf("F3: want %q, got %v", "inner", got)
	}
	for _, fn := range []string{"F1", "F4"} {
		if _, err := e.Run(context.Background(), "../testdata/msetchk", fn); err == nil ||
			!strings.Contains(err.Error(), "ambiguous") {
			t.Fatalf("%s: expected \"ambiguous\" error, got %v", fn, err)
		}
	}
	// a requirement promoted through two embeds keeps its signature:
	// W00's M is M() int — it satisfies I0 but not an M() string
	// requirement, and a recursive generic embed reaches the same
	// fixpoint gc does.
	if got := run(t, e, "../testdata/msetchk", "F5ok"); got != "ok" {
		t.Errorf("F5ok: want %q, got %v", "ok", got)
	}
	if got := run(t, e, "../testdata/msetchk", "F9"); got != "ok" {
		t.Errorf("F9: want %q, got %v", "ok", got)
	}
	// a promoted host FIELD wins the selector but is no method, and a
	// defined pointer type promotes nothing its pointee carries.
	if got := run(t, e, "../testdata/msetchk", "F6sel"); got != "0" {
		t.Errorf("F6sel: want %q, got %v", "0", got)
	}
	for fn, want := range map[string]string{
		"F5":  "missing method M",
		"F6":  "missing method Port",
		"F8":  "missing method M",
		"F8b": "missing method M",
		// one level out the winning host field contests the same-depth
		// method — gc calls the member ambiguous, so the interface is
		// not implemented.
		"F7": "missing method Port",
	} {
		if got := run(t, e, "../testdata/msetchk", fn); !strings.Contains(got.(string), want) {
			t.Errorf("%s: want a recover string containing %q, got %v", fn, want, got)
		}
	}
	// parenthesized underlying expressions resolve, and two defined
	// pointer types' nils are not the same nil.
	if got := run(t, e, "../testdata/msetchk", "F10"); got != "0 <nil> <nil>" {
		t.Errorf("F10: want %q, got %v", "0 <nil> <nil>", got)
	}
	if got := run(t, e, "../testdata/msetchk", "F11"); got != "false" {
		t.Errorf("F11: want %q, got %v", "false", got)
	}
	if got := run(t, e, "../testdata/msetchk", "F12"); got != "true true true false" {
		t.Errorf("F12: want %q, got %v", "true true true false", got)
	}
	if got := run(t, e, "../testdata/msetchk", "F13"); got != "7" {
		t.Errorf("F13: want %q, got %v", "7", got)
	}
	// a mutual embed cycle queried from one side first must not cache
	// the other side's path-cut approximation as its method set.
	if got := run(t, e, "../testdata/msetchk", "F14"); got != "true true true true" {
		t.Errorf("F14: want %q, got %v", "true true true true", got)
	}
}

// toolchainAtLeast reports whether the host Go toolchain is >= major.minor
// — the parsed language surface (go/parser) depends on it.
func toolchainAtLeast(major, minor int) bool {
	v := strings.TrimPrefix(goruntime.Version(), "go")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) < 2 {
		return false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return maj > major || (maj == major && min >= minor)
}

func TestGotoViolations(t *testing.T) {
	e := newEngine(t)
	if got := run(t, e, "../testdata/gotoviol", "Good"); got != int64(7) {
		t.Fatalf("Good: got %v", got)
	}
	if got := run(t, e, "../testdata/gotoviol", "Fine"); got != int64(3) {
		t.Fatalf("Fine: got %v", got)
	}
	_, err := e.Run(context.Background(), "../testdata/gotoviol", "IntoBlock")
	if err == nil || !strings.Contains(err.Error(), "jumps into a block") {
		t.Fatalf("IntoBlock: expected into-block trap, got %v", err)
	}
	_, err = e.Run(context.Background(), "../testdata/gotoviol", "OverDecl")
	if err == nil || !strings.Contains(err.Error(), "jumps over declaration") {
		t.Fatalf("OverDecl: expected over-decl trap, got %v", err)
	}
	_, err = e.Run(context.Background(), "../testdata/gotoviol", "Shadow")
	if err == nil || !strings.Contains(err.Error(), "jumps over declaration of x") {
		t.Fatalf("Shadow: expected over-decl trap, got %v", err)
	}
}

// TestScriptProfiler: a script profile names script functions the way
// Go's pprof does, charges a busy loop to its line, and leaves out time a
// goroutine spends parked on a channel.
func TestScriptProfiler(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go tool pprof needed")
	}
	p := minigo.NewScriptProfiler(5 * time.Millisecond)
	e := minigo.NewEngine("..", testAssets, minigo.WithScriptProfiler(p))
	run(t, e, "../testdata/scriptprof", "Main")
	run(t, e, "../testdata/scriptprof", "Closure")
	run(t, e, "../testdata/scriptprof", "MethodClosure")
	recvMs, _ := run(t, e, "../testdata/scriptprof", "Ops").(int64)
	p.Stop()
	path := filepath.Join(t.TempDir(), "script.pprof")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.WriteTo(f); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("go", "tool", "pprof", "-top", "-lines", "-unit=ms", "-sample_index=time", path).CombinedOutput()
	if err != nil {
		t.Fatalf("go tool pprof: %v\n%s", err, out)
	}
	top := string(out)
	// Parked wait is identified at LINE granularity: ticks landing in
	// parked's post-unpark send or its return are real run time the
	// sampler legitimately charges to the frame. The `<-ch` line may also
	// hold the run time before the wait, so only a share of spin's 300ms
	// means parked time leaked into the profile.
	recvLine := funcLineOf(t, "../testdata/scriptprof/main.go", "func parked", "	<-ch")
	// spin's samples land on its loop: the condition or the body line.
	spinCond := funcLineOf(t, "../testdata/scriptprof/main.go", "func (t *T) spin", "	for time.Now().Before(end) {")
	spinBody := funcLineOf(t, "../testdata/scriptprof/main.go", "func (t *T) spin", "		t.n++")
	got := map[string]bool{
		"spin loop line":  profHasFuncAtLine(top, "main.(*T).spin", spinCond) || profHasFuncAtLine(top, "main.(*T).spin", spinBody),
		"parked excluded": profFlatMsAtLine(top, "main.parked", recvLine) < 150,
		"closure name":    strings.Contains(top, " main.Closure.func1 "),
		// a closure inside a pointer-receiver method names it Go-style
		"method closure": strings.Contains(top, "main.(*T).methodClosure.func1"),
		// the deferred Sleep lands on the defer statement's line
		"deferred host call": profFlatMs(top, "main.slowDefer ") >= 100,
		// non-blocking channel ops are run time, not parked time
		"quick channel ops": profFlatMs(top, "main.recvLoop ") >= float64(recvMs)/2,
		// a host join (WaitGroup.Wait) parks like a channel op: its
		// 300ms wait must stay out of the profile
		"host join excluded": profFlatMs(top, "main.joinWait ") < 150,
	}
	want := map[string]bool{"spin loop line": true, "parked excluded": true, "closure name": true, "method closure": true, "deferred host call": true, "quick channel ops": true, "host join excluded": true}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("profile mismatch (-want +got):\n%s\n%s", diff, top)
	}

	// the calls view carries exact per-function counts: marker ran
	// exactly seven times — a fact the samples view cannot express.
	out, err = exec.Command("go", "tool", "pprof", "-top", "-sample_index=calls", path).CombinedOutput()
	if err != nil {
		t.Fatalf("go tool pprof -sample_index=calls: %v\n%s", err, out)
	}
	callsTop := string(out)
	gotCalls := map[string]int{
		"main.marker":   profFlatCount(callsTop, "main.marker"),
		"main.recvLoop": profFlatCount(callsTop, "main.recvLoop"),
	}
	wantCalls := map[string]int{"main.marker": 7, "main.recvLoop": 1}
	if diff := cmp.Diff(wantCalls, gotCalls); diff != "" {
		t.Fatalf("call counts mismatch (-want +got):\n%s\n%s", diff, callsTop)
	}

	// the allocs view attributes interpreter allocations to the script
	// stack: cellHolder's escaping local makes a fresh cells block on
	// each of its seven calls.
	out, err = exec.Command("go", "tool", "pprof", "-top", "-sample_index=allocs", "-nodefraction=0", path).CombinedOutput()
	if err != nil {
		t.Fatalf("go tool pprof -sample_index=allocs: %v\n%s", err, out)
	}
	allocsTop := string(out)
	if n := profFlatCount(allocsTop, "main.cellHolder"); n < 7 {
		t.Fatalf("cellHolder allocs: got %d, want >= 7\n%s", n, allocsTop)
	}
}

// funcLineOf finds the 1-based line of needle inside the function that
// starts with fnPrefix — the profiler's per-line attribution makes an
// exact line the only unambiguous name for the instruction under test.
func funcLineOf(t *testing.T, file, fnPrefix, needle string) int {
	t.Helper()
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	inFn := false
	for i, line := range strings.Split(string(src), "\n") {
		if strings.HasPrefix(line, fnPrefix) {
			inFn = true
		} else if inFn && strings.HasPrefix(line, "func ") {
			inFn = false
		}
		if inFn && line == needle {
			return i + 1
		}
	}
	t.Fatalf("%s: line %q not found inside %s", file, needle, fnPrefix)
	return 0
}

// profHasFuncAtLine reports whether any pprof -top -lines row names fn
// sampled at main.go:line.
func profHasFuncAtLine(top, fn string, line int) bool {
	suffix := fmt.Sprintf(":%d", line)
	for _, row := range strings.Split(top, "\n") {
		// -lines rows end in file:line; a suffix match keeps :13 from
		// matching :130
		if strings.Contains(row, fn) && strings.HasSuffix(strings.TrimSpace(row), suffix) {
			return true
		}
	}
	return false
}

// profFlatCount sums the flat column of the `go tool pprof -top` rows
// whose name column is exactly fn — the calls view's exact counts.
func profFlatCount(top, fn string) int {
	var total int
	for _, line := range strings.Split(top, "\n") {
		fs := strings.Fields(line)
		if len(fs) < 6 || fs[5] != fn {
			continue
		}
		if v, err := strconv.Atoi(fs[0]); err == nil {
			total += v
		}
	}
	return total
}

// profFlatMs sums the flat ms of the `go tool pprof -top -unit=ms` rows
// whose name column starts with fn.
func profFlatMs(top, fn string) float64 { return profFlatMsAtLine(top, fn, 0) }

// profFlatMsAtLine is profFlatMs over the rows at one source line (any
// line if 0).
func profFlatMsAtLine(top, fn string, at int) float64 {
	var total float64
	for _, line := range strings.Split(top, "\n") {
		if at != 0 && !strings.HasSuffix(strings.TrimSpace(line), fmt.Sprintf(":%d", at)) {
			continue
		}
		fs := strings.Fields(line)
		if len(fs) < 6 || !strings.Contains(line, " "+fn) {
			continue
		}
		if v, err := strconv.ParseFloat(strings.TrimSuffix(fs[0], "ms"), 64); err == nil {
			total += v
		}
	}
	return total
}

// TestScriptProfilerReleasesPackages: a stopped profiler must not keep a
// finished engine's packages alive.
func TestScriptProfilerReleasesPackages(t *testing.T) {
	p := minigo.NewScriptProfiler(time.Millisecond)
	wp := func() weak.Pointer[runtime.Package] {
		e := minigo.NewEngine("..", testAssets, minigo.WithScriptProfiler(p))
		pkg, err := e.Package(context.Background(), "../testdata/scriptprof")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Call(context.Background(), pkg, "Closure"); err != nil {
			t.Fatal(err)
		}
		return weak.Make(pkg)
	}()
	p.Stop()
	p = nil
	for range 5 {
		goruntime.GC()
	}
	if diff := cmp.Diff(false, wp.Value() != nil); diff != "" {
		t.Fatalf("package retained after the profiler stopped (-want +got):\n%s", diff)
	}
}

// TestHostEncodeScriptValue: a bound host func calling Encode on a
// script-made json.Encoder receives script values already projected to
// host shapes; Encode must recover them and keep the struct tags.
func TestHostEncodeScriptValue(t *testing.T) {
	type encoder interface{ Encode(any) error }
	e := newEngine(t)
	e.Bind("example.com/hostenc", map[string]runtime.Value{
		"Call": &runtime.GoValue{V: func(enc encoder, x any) error { return enc.Encode(x) }},
	})
	got := run(t, e, "../testdata/hostencode", "Encode")
	want := "{\"name\":\"hello\"}\n[{\"name\":\"a\"},{\"name\":\"b\",\"age\":2}]\n"
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("Encode mismatch (-want +got):\n%s", diff)
	}
}

// hostTree is a host type that contains itself.
type hostTree []hostTree

// TestHostRecursiveType: `t := hosttree.Make()` keeps the type of a
// recursive host slice, whose element walk must end.
func TestHostRecursiveType(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/hosttree", map[string]runtime.Value{
		"Make": &runtime.GoValue{V: func() hostTree { return hostTree{nil, nil} }},
	})
	if diff := cmp.Diff(any(int64(3)), run(t, e, "../testdata/hosttree", "Len")); diff != "" {
		t.Fatalf("Len mismatch (-want +got):\n%s", diff)
	}
}

// TestHostReplacesMapElem: a bound host func that replaces a map element
// of a slice arg must hand the new map back to the script as a script map,
// while an element it left alone keeps the caller's script map.
func TestHostReplacesMapElem(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/hostwb", map[string]runtime.Value{
		"Change": &runtime.GoValue{V: func(rows []map[string]int) { rows[0] = map[string]int{"new": 2} }},
	})
	got := run(t, e, "../testdata/hostwriteback", "Change")
	want := "[{\"new\":2},{\"keep\":3}]\n[{\"new\":2,\"x\":5},{\"keep\":3,\"more\":4}]"
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("Change mismatch (-want +got):\n%s", diff)
	}
}

type hostNamedArray [2]int

func (a hostNamedArray) Total() int { return int(a[0] + a[1]) }

// TestHostArrayTypedefs pins unnamed host arrays' element identity in type
// assertions and named host arrays' method dispatch through generic zeros.
func TestHostArrayTypedefs(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/hostarray", map[string]runtime.Value{
		"Pair":  &runtime.GoValue{V: func() [2]time.Duration { return [2]time.Duration{time.Second, 2 * time.Second} }},
		"Named": &runtime.GoValue{V: func() hostNamedArray { return hostNamedArray{3, 4} }},
	})
	if got := run(t, e, "../testdata/hostarray", "ArrAssert"); got != true {
		t.Fatalf("ArrAssert = %v; want true", got)
	}
	if got := run(t, e, "../testdata/hostarray", "GenericNamedZero"); got != int64(0) {
		t.Fatalf("GenericNamedZero = %v; want 0", got)
	}
}

// TestHostMapInPlaceWrites: a bound host func's in-place writes to a
// script map arg — add, rewrite, delete — propagate to the caller's map,
// including writes into a map nested in a slice arg.
func TestHostMapInPlaceWrites(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/hostwb", map[string]runtime.Value{
		"Touch": &runtime.GoValue{V: func(m map[string]int, rows []map[string]int) {
			m["keep"] = 9
			m["new"] = 7
			delete(m, "gone")
			rows[0]["a"] = 11
		}},
	})
	got := run(t, e, "../testdata/hostwriteback", "Touch")
	want := "{\"keep\":9,\"new\":7,\"old\":3} [{\"a\":11},{\"b\":2}]"
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("Touch mismatch (-want +got):\n%s", diff)
	}
}

// TestHostAnyRoundTripTypes: host scalars living in a []any keep their
// concrete type through script writes — reversing or passing the slice
// back must not degrade int8/int64 payloads to gc's default int.
func TestHostAnyRoundTripTypes(t *testing.T) {
	var held []any
	var notes []string
	e := newEngine(t)
	e.Bind("example.com/hostanytypes", map[string]runtime.Value{
		"Make": &runtime.GoValue{V: func() []any {
			held = []any{int8(5), int64(9), "x", 1.5, uint(1) << 63}
			return held
		}},
		"Pass": &runtime.GoValue{V: func(s []any) {}},
		"Pass2": &runtime.GoValue{V: func(s []any) {
			notes = append(notes, fmt.Sprintf("%T", s[0]))
		}},
		"Types": &runtime.GoValue{V: func() string {
			out := ""
			for _, e := range held {
				out += fmt.Sprintf("%T ", e)
			}
			return out
		}},
		"Note": &runtime.GoValue{V: func(s string) { notes = append(notes, s) }},
	})
	run(t, e, "../testdata/hostanytypes", "")
	want := []string{
		"in-script: int8 int64 string float64 uint",
		"uint float64 string int64 int8 ",
		"uint float64 string int64 int8 ",
		"int",
	}
	if diff := cmp.Diff(want, notes); diff != "" {
		t.Fatalf("round-trip types mismatch (-want +got):\n%s", diff)
	}
}

// TestHostMapCyclicAndIntKey: a self-referential map arg survives a
// read-only host call without hanging, and a map[any]int key marshaled
// with a different host spelling stays present.
func TestHostMapCyclicAndIntKey(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/hostwb", map[string]runtime.Value{
		"Cyc":  &runtime.GoValue{V: func(m map[string]any) {}},
		"Peek": &runtime.GoValue{V: func(x any) {}},
		"Alias": &runtime.GoValue{V: func(m map[string]any) {
			m["a"] = m["b"]
			m["a"].(map[string]any)["x"] = 1
		}},
	})
	got := run(t, e, "../testdata/hostwriteback", "Cyc")
	if diff := cmp.Diff("1 true", got); diff != "" {
		t.Fatalf("Cyc mismatch (-want +got):\n%s", diff)
	}
	got = run(t, e, "../testdata/hostwriteback", "IntKey")
	if diff := cmp.Diff("true 2", got); diff != "" {
		t.Fatalf("IntKey mismatch (-want +got):\n%s", diff)
	}
	got = run(t, e, "../testdata/hostwriteback", "Alias")
	if diff := cmp.Diff("map[k:2 x:1] map[k:2 x:1]", got); diff != "" {
		t.Fatalf("Alias mismatch (-want +got):\n%s", diff)
	}
}

// TestSessionInheritsBinds: user-bound host packages must resolve in a
// NewSession the same as on the parent engine.
func TestSessionInheritsBinds(t *testing.T) {
	e := newEngine(t)
	e.Bind("myhost/lib", map[string]runtime.Value{
		"Magic": &runtime.BuiltinFunc{
			Name: "Magic",
			Fn: func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
				return int64(42), nil
			},
		},
	})
	got := run(t, e.NewSession(), "../testdata/sessbind", "Main")
	if diff := cmp.Diff(int64(42), got); diff != "" {
		t.Fatalf("Main mismatch (-want +got):\n%s", diff)
	}
}

// bindAsScript imports a bound package by its declared name, which differs
// from the last import-path element. It is written at test time: kept
// under testdata, `make format` (goimports) would drop the unresolvable
// import.
const bindAsScript = `package main

import "example.com/goldmark-alert"

func Main() int {
	return alert.Magic()
}
`

func writeBindAsScript(t *testing.T) string {
	t.Helper()
	fname := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(fname, []byte(bindAsScript), 0o644); err != nil {
		t.Fatal(err)
	}
	return fname
}

// TestBindAs: a bound package whose declared name differs from the last
// import-path element is reachable by that name, on the engine and on a
// session forked from it.
func TestBindAs(t *testing.T) {
	fname := writeBindAsScript(t)
	e := newEngine(t)
	e.Bind("example.com/goldmark-alert", map[string]runtime.Value{
		"Magic": &runtime.BuiltinFunc{
			Name: "Magic",
			Fn: func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
				return int64(42), nil
			},
		},
	}, minigo.BindAs("alert"))
	if diff := cmp.Diff("alert", e.BoundOf("example.com/goldmark-alert").Name); diff != "" {
		t.Fatalf("bound name mismatch (-want +got):\n%s", diff)
	}
	for name, eng := range map[string]*minigo.Engine{"engine": e, "session": e.NewSession()} {
		got, err := eng.RunFile(context.Background(), fname, "Main")
		if err != nil {
			t.Fatalf("%s: RunFile: %v", name, err)
		}
		if diff := cmp.Diff(int64(42), got); diff != "" {
			t.Fatalf("%s: Main mismatch (-want +got):\n%s", name, diff)
		}
	}
}

// TestBindDefaultName: without BindAs the bound package keeps the last
// import-path element as its name, so the declared name is undefined.
func TestBindDefaultName(t *testing.T) {
	fname := writeBindAsScript(t)
	e := newEngine(t)
	e.Bind("example.com/goldmark-alert", map[string]runtime.Value{})
	if diff := cmp.Diff("goldmark-alert", e.BoundOf("example.com/goldmark-alert").Name); diff != "" {
		t.Fatalf("bound name mismatch (-want +got):\n%s", diff)
	}
	if _, err := e.RunFile(context.Background(), fname, "Main"); err == nil || !strings.Contains(err.Error(), "undefined: alert") {
		t.Fatalf("expected undefined: alert, got %v", err)
	}
}

// TestBindPlainGoValues: Bind accepts plain Go values as symbols — funcs
// are wrapped with WrapFunc, other values convert with ValueOf — so a host
// package binds without a WrapFunc per entry.
func TestBindPlainGoValues(t *testing.T) {
	fname := filepath.Join(t.TempDir(), "main.go")
	src := `package main

import "example.com/lib"

func Upper() string { return lib.Upper("abc") }

func Join() string { return lib.Join([]string{"a", "b"}, "-") }

func Sum() int { return lib.Sum(1, 2, 3) + lib.N }

func Pi() float64 { return lib.Pi }

func Replacer() string { return lib.Replacer.Replace("a.b") }

func Fail() error {
	_, err := lib.Atoi("x")
	return err
}

func Raw() int { return lib.Raw() }
`
	if err := os.WriteFile(fname, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newEngine(t)
	e.Bind("example.com/lib", map[string]runtime.Value{
		"Upper": strings.ToUpper,
		"Join":  strings.Join,
		"Sum": func(xs ...int) int {
			n := 0
			for _, x := range xs {
				n += x
			}
			return n
		},
		"Atoi":     strconv.Atoi,
		"N":        10,         // int widens to int64
		"Pi":       float32(3), // float32 widens to float64
		"Replacer": strings.NewReplacer(".", "/"),
		"Raw": &runtime.BuiltinFunc{Name: "Raw", Fn: func(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
			return int64(7), nil
		}},
	})
	for name, eng := range map[string]*minigo.Engine{"engine": e, "session": e.NewSession()} {
		for fn, want := range map[string]runtime.Value{
			"Upper":    "ABC",
			"Join":     "a-b",
			"Sum":      int64(16),
			"Pi":       float64(3),
			"Replacer": "a/b",
			"Raw":      int64(7),
		} {
			got, err := eng.RunFile(context.Background(), fname, fn)
			if err != nil {
				t.Fatalf("%s: %s: %v", name, fn, err)
			}
			if diff := cmp.Diff(want, runtime.DeepUnwrap(got)); diff != "" {
				t.Errorf("%s: %s mismatch (-want +got):\n%s", name, fn, diff)
			}
		}
		// WrapFunc turns a trailing error result into the call's error
		if _, err := eng.RunFile(context.Background(), fname, "Fail"); err == nil || !strings.Contains(err.Error(), "invalid syntax") {
			t.Errorf("%s: Fail: expected the Atoi error, got %v", name, err)
		}
	}
	bf, ok := e.BoundOf("example.com/lib").Globals.Get("Upper")
	if !ok {
		t.Fatal("Upper not bound")
	}
	if diff := cmp.Diff("lib.Upper", bf.(*runtime.BuiltinFunc).Name); diff != "" {
		t.Errorf("wrapped name mismatch (-want +got):\n%s", diff)
	}
}

// hostTwinEntryScript never imports time, yet a time.Time arrives from
// the bound context package — member calls on it resolve through the
// time typedef, which hostPackageOf (the install entry, P2-11)
// guarantees is installed before the typedef search. Written at test
// time like bindAsScript.
const hostTwinEntryScript = `package main

import "context"

func Main() int {
	dl, _ := context.Background().Deadline()
	return dl.Year()
}
`

// TestHostTwinInstallEntry (P2-11): a script that never imports time
// receives a time.Time from another bound package (ctx.Deadline()) and
// still gets its typedef — a registered path is guaranteed installed
// before the typedef search. Zero time's year is 1.
func TestHostTwinInstallEntry(t *testing.T) {
	fname := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(fname, []byte(hostTwinEntryScript), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newEngine(t)
	got, err := e.RunFile(context.Background(), fname, "Main")
	if err != nil {
		t.Fatalf("RunFile: %v", err)
	}
	if diff := cmp.Diff(int64(1), got); diff != "" {
		t.Fatalf("Main mismatch (-want +got):\n%s", diff)
	}
}

// TestSessionInheritsPackageModes: a WithPackageModes policy applies to a
// NewSession the same as on the parent engine — a denied import must fail
// in both.
func TestSessionInheritsPackageModes(t *testing.T) {
	e := minigo.NewEngine("..", testAssets, minigo.WithPackageModes(map[string]minigo.PackageMode{
		"strings": minigo.ModeDeny,
	}))
	if _, err := e.Run(context.Background(), "../testdata/sessdeny", "Main"); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("parent: expected deny error, got %v", err)
	}
	if _, err := e.NewSession().Run(context.Background(), "../testdata/sessdeny", "Main"); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("session: expected deny error, got %v", err)
	}
}

// TestSessionInheritsArgs: a session must see the same script argv the
// parent engine was configured with — os.Args binds at installStdlib
// time, so a dropped e.args silently reports the host argv instead.
func TestSessionInheritsArgs(t *testing.T) {
	e := minigo.NewEngine("..", testAssets, minigo.WithArgs([]string{"./testdata/fuzzfix", "-v", "x"}))
	got := run(t, e.NewSession(), "../testdata/fuzzfix", "OsArgs")
	if got != "./testdata/fuzzfix,-v,x" {
		t.Errorf("OsArgs = %v", got)
	}
}

func TestImportByDeclaredName(t *testing.T) {
	e := newEngine(t)
	// the package clause wins over the import path's last element
	got := run(t, e, "../testdata/pkgname", "Use")
	if diff := cmp.Diff(int64(7), got); diff != "" {
		t.Fatalf("Use mismatch (-want +got):\n%s", diff)
	}
}

func TestWithOutput(t *testing.T) {
	var buf strings.Builder
	e := minigo.NewEngine("..", testAssets, minigo.WithOutput(&buf))
	run(t, e, "../testdata/intrins", "Prints")
	if got := buf.String(); got != "hello 42\n" {
		t.Fatalf("output: got %q", got)
	}
}

func TestWithOutputBuiltinPrint(t *testing.T) {
	var buf strings.Builder
	e := minigo.NewEngine("..", testAssets, minigo.WithOutput(&buf))
	run(t, e, "../testdata/intrins", "BuiltinPrints")
	if diff := cmp.Diff("builtin-printbuiltin-println\n", buf.String()); diff != "" {
		t.Fatalf("builtin output mismatch (-want +got):\n%s", diff)
	}
}

type outputWriteRecord struct {
	text      string
	task      *runtime.Task
	taskAware bool
}

type taskRecordingWriter struct {
	records []outputWriteRecord
}

var _ minigo.TaskOutputWriter = (*taskRecordingWriter)(nil)

func (w *taskRecordingWriter) Write(p []byte) (int, error) {
	w.records = append(w.records, outputWriteRecord{text: string(p)})
	return len(p), nil
}

func (w *taskRecordingWriter) WriteTask(task *runtime.Task, p []byte) (int, error) {
	w.records = append(w.records, outputWriteRecord{text: string(p), task: task, taskAware: true})
	return len(p), nil
}

func TestWithOutputTaskAttribution(t *testing.T) {
	w := &taskRecordingWriter{}
	e := minigo.NewEngine("..", testAssets, minigo.WithOutput(w))
	run(t, e, "../testdata/intrins", "OutputAttribution")
	wantTexts := []string{
		"child-fmt\n",
		"child-file\n",
		"child-builtin\n",
		"child-copy\n",
		"root-fmt\n",
		"root-file\n",
		"root-builtin\n",
	}
	if len(w.records) != len(wantTexts) {
		t.Fatalf("output write count = %d, want %d: %#v", len(w.records), len(wantTexts), w.records)
	}
	for i, want := range wantTexts {
		rec := w.records[i]
		if rec.text != want || !rec.taskAware {
			t.Fatalf("output record %d = %#v, want task-aware %q", i, rec, want)
		}
		if i < 4 && rec.task == nil {
			t.Fatalf("child output record %d has no task: %#v", i, rec)
		}
		if i >= 4 && rec.task != nil {
			t.Fatalf("root output record %d has task: %#v", i, rec)
		}
	}
	if w.records[0].task != w.records[1].task || w.records[1].task != w.records[2].task || w.records[2].task != w.records[3].task {
		t.Fatalf("child output task mismatch: %#v", w.records[:4])
	}
}

type writeStringErrorWriter struct{}

func (writeStringErrorWriter) Write(p []byte) (int, error) { return len(p), nil }

func (writeStringErrorWriter) WriteString(string) (int, error) {
	return 0, errors.New("write string failed")
}

func TestStdoutIOWriteStringPreservesWriterError(t *testing.T) {
	e := minigo.NewEngine("..", testAssets, minigo.WithOutput(writeStringErrorWriter{}))
	got := run(t, e, "../testdata/intrins", "IoWriteStringError")
	if diff := cmp.Diff("write string failed", got); diff != "" {
		t.Fatalf("IoWriteStringError mismatch (-want +got):\n%s", diff)
	}
}

type readFromErrorWriter struct{}

func (readFromErrorWriter) Write(p []byte) (int, error) { return len(p), nil }

func (readFromErrorWriter) ReadFrom(io.Reader) (int64, error) {
	return 0, errors.New("read from failed")
}

func TestStdoutIOCopyPreservesReadFromError(t *testing.T) {
	e := minigo.NewEngine("..", testAssets, minigo.WithOutput(readFromErrorWriter{}))
	got := run(t, e, "../testdata/intrins", "IoCopyReadFromError")
	if diff := cmp.Diff("read from failed", got); diff != "" {
		t.Fatalf("IoCopyReadFromError mismatch (-want +got):\n%s", diff)
	}
}

func TestWithOutputCompositeWritersDoNotCaptureCreationTask(t *testing.T) {
	w := &taskRecordingWriter{}
	e := minigo.NewEngine("..", testAssets, minigo.WithOutput(w))
	run(t, e, "../testdata/intrins", "OutputCompositeAttribution")
	want := map[string]bool{"child-multi\n": false, "child-tee\n": false}
	for _, rec := range w.records {
		if _, ok := want[rec.text]; !ok {
			continue
		}
		want[rec.text] = true
		if rec.taskAware && rec.task == nil {
			t.Fatalf("composite output captured root task attribution: %#v", rec)
		}
	}
	for text, seen := range want {
		if !seen {
			t.Fatalf("composite output %q was not recorded: %#v", text, w.records)
		}
	}
}

func TestWithOutputReflectWrite(t *testing.T) {
	// os.Stdout via the reflect method expression must reach the
	// engine's configured output like a plain Write — the facade
	// method dispatches on the concrete value, not the unwrapped
	// *os.File's.
	var buf strings.Builder
	e := minigo.NewEngine("..", testAssets, minigo.WithOutput(&buf))
	run(t, e, "../testdata/intrins", "StdoutReflectWrite")
	if diff := cmp.Diff("reflect 7\n", buf.String()); diff != "" {
		t.Fatalf("output mismatch (-want +got):\n%s", diff)
	}
}

func TestResultAs(t *testing.T) {
	e := newEngine(t)
	r, err := e.RunResult(context.Background(), "../testdata/decltypes", "TypedNils")
	if err != nil {
		t.Fatalf("RunResult: %v", err)
	}
	var n int64
	if err := r.As(&n); err != nil {
		t.Fatalf("As: %v", err)
	}
	if n != 304 {
		t.Fatalf("As: got %d", n)
	}
}

func TestResultAsCompactBytesDefinedElem(t *testing.T) {
	type octet uint8

	e := newEngine(t)
	r, err := e.RunResult(context.Background(), "../testdata/decltypes", "CompactBytes")
	if err != nil {
		t.Fatalf("RunResult: %v", err)
	}
	var out []octet
	if err := r.As(&out); err != nil {
		t.Fatalf("As: %v", err)
	}
	if diff := cmp.Diff([]octet{'a', 'b', 'c'}, out); diff != "" {
		t.Fatalf("As mismatch (-want +got):\n%s", diff)
	}
}

// ---- file-level entries + the convert-define shape (plan §12) ----

// spyResolver counts Locate/LocateDir calls to prove laziness claims: a
// package the engine materializes always shows up as a resolver hit.
type spyResolver struct {
	inner   resolve.Resolver
	located []string
	dirs    []string
}

func (s *spyResolver) Locate(ctx context.Context, fromDir, importPath string) (*resolve.PackageMeta, error) {
	s.located = append(s.located, importPath)
	return s.inner.Locate(ctx, fromDir, importPath)
}

func (s *spyResolver) LocateDir(ctx context.Context, dir string) (*resolve.PackageMeta, error) {
	s.dirs = append(s.dirs, dir)
	return s.inner.LocateDir(ctx, dir)
}

func TestLoadFile(t *testing.T) {
	ctx := context.Background()
	e := newEngine(t)

	// defs.go carries //go:build codegen: directory-mode loading filters it
	// out; LoadFile takes the named file regardless.
	pkg, err := e.LoadFile(ctx, "../testdata/dslfile/defs.go")
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if len(pkg.Files) != 1 {
		t.Fatalf("single-file package: got %d files", len(pkg.Files))
	}
	if got := pkg.Files[0].AST.Name.Name; got != "main" {
		t.Errorf("package name: got %q, want main", got)
	}
	// the untagged sibling other.go is not part of the package
	if _, err := e.Call(ctx, pkg, "OtherOnly"); err == nil {
		t.Errorf("OtherOnly must be absent: only defs.go makes the package")
	}
	pkg2, err := e.LoadFile(ctx, "../testdata/dslfile/defs.go")
	if err != nil || pkg2 != pkg {
		t.Errorf("LoadFile must cache by path: %v", err)
	}
}

// TestSpecialFormsConvertDefineStyle is the §12 acceptance test: a
// convert-define-shaped DSL file runs through SPECIAL_CALL with every
// import quoted — none of example.com/{define,convutil,source,destination}
// exists on disk, so any materialization attempt fails the run.
func TestSpecialFormsConvertDefineStyle(t *testing.T) {
	ctx := context.Background()

	res, err := resolve.NewGoScanResolver("..", resolve.BuildConfig{})
	if err != nil {
		t.Fatalf("resolver: %v", err)
	}
	spy := &spyResolver{inner: res}
	e := minigo.NewEngine("..", testAssets).WithResolver(spy)

	importPathOf := func(ctx runtime.SpecialContext, name string) string {
		return ctx.Package().Scopes[ctx.File()][name].Path
	}
	typeExpr := func(ctx runtime.SpecialContext, expr ast.Expr) string {
		if star, ok := expr.(*ast.StarExpr); ok {
			expr = star.X
		}
		sel := expr.(*ast.SelectorExpr)
		return importPathOf(ctx, sel.X.(*ast.Ident).Name) + "." + sel.Sel.Name
	}

	var records []string
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/define", Name: "Rule"},
		func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
			sel := call.Call.Args[0].(*ast.SelectorExpr)
			records = append(records, "Rule "+importPathOf(ctx, sel.X.(*ast.Ident).Name)+"."+sel.Sel.Name)
			return runtime.NIL, nil
		})
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/define", Name: "Convert"},
		func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
			fn := call.Call.Args[0].(*ast.FuncLit)
			dst := fn.Type.Params.List[1].Type
			src := fn.Type.Params.List[2].Type
			records = append(records, "Convert "+typeExpr(ctx, dst)+" <- "+typeExpr(ctx, src))
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				ce, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := ce.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				switch sel.Sel.Name {
				case "Map", "Convert", "Compute":
					var args []string
					for _, a := range ce.Args {
						args = append(args, ctx.Format(a))
					}
					records = append(records, "  "+sel.Sel.Name+"("+strings.Join(args, ", ")+")")
				}
				return true
			})
			return runtime.NIL, nil
		})

	pkg, err := e.LoadFile(ctx, "../testdata/dslfile/defs.go")
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if _, err := e.Call(ctx, pkg, "main"); err != nil {
		t.Fatalf("main: %v", err)
	}

	want := []string{
		"Rule example.com/convutil.TimeToString",
		"Rule example.com/convutil.PtrTimeToString",
		"Convert example.com/destination.DstUser <- example.com/source.SrcUser",
		"  Map(dst.UserID, src.ID)",
		"  Convert(dst.Contact, src.ContactInfo, convutil.ConvertContact)",
		"  Compute(dst.FullName, convutil.MakeFullName(src.FirstName, src.LastName))",
		"Convert example.com/destination.DstAddress <- example.com/source.SrcAddress",
		"  Map(dst.FullStreet, src.Street)",
	}
	if diff := cmp.Diff(want, records); diff != "" {
		t.Errorf("records mismatch (-want +got):\n%s", diff)
	}
	// the laziness claim: quoting an import never locates the package —
	// define (special), convutil/source/destination (quoted args) never hit
	// the resolver at all.
	if len(spy.located) != 0 {
		t.Errorf("materialized packages: %v", spy.located)
	}
	if len(spy.dirs) != 0 {
		t.Errorf("directories located: %v", spy.dirs)
	}
}

func TestVet(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/dsl", map[string]runtime.Value{
		"Registered": &runtime.BuiltinFunc{Name: "dsl.Registered", Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			return nil, nil
		}},
	})
	got, err := e.Vet(context.Background(), "../testdata/vetmain")
	if err != nil {
		t.Fatalf("Vet: %v", err)
	}
	var resolved []string
	for _, r := range got {
		resolved = append(resolved, r.Resolved)
	}
	want := []string{
		"example.com/dsl.Unregistered",
		"github.com/podhmo/minigo/testdata/vetstub.Unreg",
		"example.com/dsl.Cfg",
		"github.com/podhmo/minigo/testdata/vetstub2.Unreg2",
		"github.com/podhmo/minigo/testdata/vetstub2.Unreg2",
	}
	if diff := cmp.Diff(want, resolved); diff != "" {
		t.Errorf("findings mismatch (-want +got):\n%s", diff)
	}
	if len(got) == len(want) && !strings.HasSuffix(got[0].Pos.Filename, "vetmain/main.go") {
		t.Errorf("finding position: got %v", got[0].Pos)
	}
}

func TestVetNames(t *testing.T) {
	e := newEngine(t)
	findings, err := e.Vet(context.Background(), "../testdata/vetnames")
	if err != nil {
		t.Fatalf("Vet: %v", err)
	}
	var got []string
	for _, r := range findings {
		if r.Kind != minigo.VetKindUndefined || r.IsHint() {
			t.Errorf("unexpected finding: %v", r)
		}
		_, msg, _ := strings.Cut(r.String(), "main.go:")
		got = append(got, msg)
	}
	want := []string{
		"42:2: undefined: undefinedThing",
		"43:14: undefined: undefinedValue",
		"43:38: undefined: strings.NoSuch",
		"44:6: undefined: sub.Missing",
		"45:6: cannot refer to unexported name sub.private",
		"46:8: bytes.FieldsFuncSeq exists in Go but is not bound to the host (see minigo help discovery)",
		"47:2: undefined: nopkg",
		"48:8: undefined: NoType",
		"49:38: undefined: noKey",
		"49:46: undefined: noIndex",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("findings mismatch (-want +got):\n%s", diff)
	}
}

// The arguments of a special form are syntax, not names to resolve.
func TestVetNamesInSpecialForm(t *testing.T) {
	dir := t.TempDir()
	writeFile := func(name, src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("go.mod", "module m\n\ngo 1.27\n")
	writeFile("main.go", "package main\n\nimport \"example.com/dsl\"\n\nfunc main() {\n\tdsl.Rule(anything, other.Name)\n\tdsl.Rule[int](anything)\n\t(dsl.Rule[int, string])(anything)\n}\n")
	e := minigo.NewEngine(dir)
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/dsl", Name: "Rule"},
		func(runtime.SpecialContext, *runtime.QuotedCall) (runtime.Value, error) { return nil, nil })
	got, err := e.Vet(context.Background(), dir)
	if err != nil {
		t.Fatalf("Vet: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("unexpected findings: %v", got)
	}
}

// A package that runs from source has the names of its source.
func TestVetNamesModeSource(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":  "module m\n\ngo 1.27\n",
		"main.go": "package main\n\nimport \"bytes\"\n\nfunc main() { _ = bytes.FieldsFuncSeq }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for mode, want := range map[minigo.PackageMode]int{minigo.ModeAuto: 1, minigo.ModeSource: 0} {
		e := minigo.NewEngine(dir, minigo.WithPackageModes(map[string]minigo.PackageMode{"bytes": mode}))
		got, err := e.Vet(context.Background(), dir)
		if err != nil {
			t.Fatalf("Vet: %v", err)
		}
		if len(got) != want {
			t.Errorf("mode %v: findings %v, want %d", mode, got, want)
		}
	}
}

func TestVetReadFileHint(t *testing.T) {
	e := newEngine(t)
	got, err := e.Vet(context.Background(), "../testdata/vethint")
	if err != nil {
		t.Fatalf("Vet: %v", err)
	}
	var hints []string
	for _, r := range got {
		if r.IsHint() {
			hints = append(hints, r.Resolved)
		} else {
			t.Errorf("unexpected non-hint finding: %v", r)
		}
	}
	want := []string{
		"b from os.ReadFile is only read as text — io.Copy(&strings.Builder{}, r) keeps the bytes on the host",
		"b from os.ReadFile is only read as text — io.Copy(&strings.Builder{}, r) keeps the bytes on the host",
		"b from os.ReadFile is only read as text — io.Copy(&strings.Builder{}, r) keeps the bytes on the host",
	}
	if diff := cmp.Diff(want, hints); diff != "" {
		t.Errorf("hints mismatch (-want +got):\n%s", diff)
	}
}

type natPoint struct{ X int }

func TestNativeBindings(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/nat", map[string]runtime.Value{
		"Add":       minigo.WrapFunc("nat.Add", func(a, b int) int { return a + b }),
		"Upper":     minigo.WrapFunc("nat.Upper", strings.ToUpper),
		"Concat":    minigo.WrapFunc("nat.Concat", func(parts ...string) string { return strings.Join(parts, "") }),
		"Pair":      minigo.WrapFunc("nat.Pair", func() (int, string) { return 7, "x" }),
		"Shift":     minigo.WrapFunc("nat.Shift", func(v uint) uint { return v << 1 }),
		"NonFunc":   minigo.WrapFunc("nat.NonFunc", 42),
		"Version":   minigo.ValueOf("v2"),
		"Join":      minigo.WrapFunc("nat.Join", strings.Join),
		"Count":     minigo.WrapFunc("nat.Count", func(m map[string]int) int { return m["k"] }),
		"MakePoint": minigo.WrapFunc("nat.MakePoint", func() natPoint { return natPoint{X: 5} }),
		"XOf":       minigo.WrapFunc("nat.XOf", func(p natPoint) int { return p.X }),
		"Point":     &runtime.TypeDef{Name: "Point", Kind: runtime.KindNamedBasic, Pkg: &runtime.Package{Path: "example.com/nat", Name: "nat"}},
	})
	cases := []struct {
		fn   string
		want runtime.Value
	}{
		{"Add", int64(3)},
		{"Upper", "GO"},
		{"Concat", "abc"},
		{"Pair", int64(7)},
		{"Shift", int64(6)},
		{"Version", "v2"},
		{"Join", "a-b"},
		{"Count", int64(3)},
		{"MkPoint", int64(5)},
	}
	// uint64 above MaxInt64 keeps its exact value boxed rather than
	// wrapping to a negative int64
	if got := minigo.ValueOf(uint64(math.MaxUint64)); true {
		if _, ok := got.(*runtime.GoValue); !ok {
			t.Errorf("ValueOf(MaxUint64) = %T, want *runtime.GoValue", got)
		}
	}
	if got := minigo.ValueOf(uint64(42)); got != int64(42) {
		t.Errorf("ValueOf(42) = %v, want int64", got)
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/native", c.fn)
		if diff := cmp.Diff(c.want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", c.fn, diff)
		}
	}
	// a WrapFunc over a non-function errors at call time, not bind time
	_, err := e.Run(context.Background(), "../testdata/native", "NonFunc")
	if err == nil || !strings.Contains(err.Error(), "not a function") {
		t.Errorf("NonFunc: want not-a-function error, got %v", err)
	}
}

// A builtin declaring RetainsArgs gets a private args copy: without it
// the slice is the caller frame's reusable arg buffer, which that
// frame's next call rewrites — the same bug TestTaskFArgRetention pins
// for task.F.
func TestBuiltinRetainsArgs(t *testing.T) {
	var kept []runtime.Value
	e := newEngine(t)
	e.Bind("example.com/keep", map[string]runtime.Value{
		"Hold": &runtime.BuiltinFunc{
			Name:        "keep.Hold",
			RetainsArgs: true,
			Fn: func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
				if args[0] == "first" {
					kept = args // keep only the first call's slice
				}
				return runtime.NIL, nil
			},
		},
	})
	run(t, e, "../testdata/keepargs", "Main")
	if len(kept) != 2 || kept[0] != "first" || kept[1] != int64(1) {
		t.Fatalf("retained args = %v, want [first 1]", kept)
	}
}

// A package's init() side effects must be visible when its members are
// used — Go runs every imported package's init before use, and the
// default GoCompatibleInit mode reproduces that on first member access,
// including purely indirect chains (main -> helper -> inittable).
func TestInitOnMemberAccess(t *testing.T) {
	e := newEngine(t)
	for fn, want := range map[string]runtime.Value{
		"ViaFunc":     int64(5), // func init() populated Table before Lookup ran
		"ViaIndirect": int64(5), // same through an intermediate package
		"ViaHook":     int64(7), // an init() writing into a not-yet-initialized import
	} {
		got := run(t, e, "../testdata/inituser", fn)
		if got != want {
			t.Errorf("%s = %v, want %v", fn, got, want)
		}
	}
}

// Regressions found by the language-surface fuzz experiment — each case
// pins one previously-wrong behavior (see docs/sketch/ja/fuzz-language.md).
func TestFuzzFixes(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	cases := []struct {
		fn   string
		want any
	}{
		{"MapElidedKey", "x"},
		{"MapArrayKey", int64(9)},
		{"AnonStructEq", true},
		{"ArraySliceShare", int64(99)},
		{"ArraySliceCap", int64(3)},
		{"ArrayCopy", int64(1)},
		{"SliceToArray", "[1 2 3] 7"},
		{"HostNilSliceToArray", int64(0)},
		{"UnarySizedInt", int64(251)},
		{"ParenCompoundAssign", int64(12)},
		{"AndNotAssign", int64(8)},
		{"CopyFromString", `3 "hel"`},
		{"IfaceTypedNilMethod", int64(-1)},
		{"MethodExprPtr", int64(5)},
		{"NilSliceIndexMsg", "runtime error: index out of range [0] with length 0"},
		{"CallNilFuncMsg", "runtime error: invalid memory address or nil pointer dereference"},
		{"AssertMissMsg", "interface conversion: interface {} is string, not int"},
		{"FmtVerbs", `"hel" []int map[string]int A`},
		{"FmtPkgType", "main.K main.K{X:1, Y:2}"},
		{"InitDepOrder", "bac"},
		{"ErrorfWrap", "o: x x true 7"},
		{"PanicNilType", "*runtime.PanicNilError runtime error: panic called with nil argument"},
		{"NamedUnary", "251"},
		{"ConvSizedInt", "251 251 uint8"},
		{"ConstFoldShift", int64(1) << 50},
		{"ConstDestType", "1.5 1.5 0.75|float32 main.CF int64 int main.CI8"},
		{"ConstIntDiv", int64(9)},
		{"RuntimeFloatDivZero", "+Inf -Inf NaN"},
		{"RuntimeIntDivZero", "runtime error: integer divide by zero"},

		// use-case-fuzz leftovers (PR-30; docs/sketch/ja/fuzz-usecase.md)
		{"UnsignedOps", "1152921504606846976 0 250 28 4"},
		{"ShiftUintCount", "0 0"},
		{"ShiftNegCount", "runtime error: negative shift amount"},
		{"PtrConv", "y main.SV string"},
		{"PtrConvShared", "b"},
		{"SliceIfaceMethod", "4"},
		{"ChanAnyMap", "8"},
		{"ChanAnySlice", "[1 2 3]"},
		{"IoReadAll", "payload <nil>"},
		{"IoReadFullEOF", `0 "\x00\x00\x00\x00"`},
		{"IoReadFullFill", `8 "abcdefgh" <nil>`},
		{"IoCopy", "2 xy <nil>"},
		{"Sha256Bind", "2cf24dba 2cf24dba"},
		{"Sha256ArrayAssign", true},
		{"CsvBind", "[[a b]] <nil>"},
		{"BufioBind", "[a b] <nil>"},
		{"TemplateBind", "hi ann <nil>"},

		// fuzz-round leftovers (docs/sketch/ja/fuzz-language.md)
		{"ThreeIndexSlice", "[2 3] 2 3"},
		{"Float32Narrow", "0.3 0.1 0.1 float32"},
		{"AssertStaticName", "interface conversion: main.asI is main.asT, not main.asT2"},
		{"AssertMissingMethod", "interface conversion: *errors.errorString is not io.Writer: missing method Write"},
		{"AssertWrongSig", "interface conversion: main.asSigT is not main.asSigI: missing method MSig"},
		{"AssertPtrRecv", "interface conversion: main.asPtrT is not main.asSigI: missing method MSig"},
		{"AssertBasicMissingMethod", "interface conversion: int is not io.Writer: missing method Write"},
		{"AssertNilIface", "interface conversion: interface {} is nil, not io.Writer"},
		{"PtrConvAnonLit", "{1}"},
		{"PtrConvHostUnderlying", "false *net.IPMask"},
		{"AssertPtrRecvOK", "ok"},
		{"ErrAsCrossPkg", "true false"},
		{"ByteRuneElemTyp", "uint8 int32 uint8"},
		{"UConstRuneDefault", "int32 int32 98"},
		{"UConstBigConstExpr", "0 true"},
		{"UConstNamedRune", "main.ufRune 97 97"},
		{"UConstRuneConv", "a [120 121]"},
		{"PctTDefaults", "int64 int8 int32"},
		{"ComplexOps", "1 2 3 4 (2+4i) (-7+24i) (1+5i) complex128 (1.5+2.5i)"},
		{"ComplexDecl", "main.ufC64 (1+2i)"},
		{"ComplexMapKey", "5 0"},
	}
	for _, c := range cases {
		got := run(t, e, "../testdata/fuzzfix", c.fn)
		if got != c.want {
			t.Errorf("%s: got %v (%T), want %v (%T)", c.fn, got, got, c.want, c.want)
		}
	}
	_, err := e.Run(context.Background(), "../testdata/fuzzfix", "ConstDivZero")
	if err == nil || !strings.Contains(err.Error(), "division by zero") {
		t.Fatalf("ConstDivZero: expected division-by-zero trap, got %v", err)
	}
	traps := []struct{ fn, want string }{
		{"UConstBigTrap", "overflows int"},
		{"UConstFloatOverflow", "overflows float64"},
		{"ComplexMixedWidth", "mismatched types complex64 and complex128"},
		{"ComplexOrdered", "complex numbers are not ordered"},
		{"BodilessCall", "no implementation for bodiless decl"},
		{"PtrConvDeclBad", "cannot convert *int to *SS"},
		{"PtrConvSliceBad", "cannot convert *SA to *SB"},
		{"PtrConvHostBad", "cannot convert *strings.Builder to *strings.Reader"},
	}
	for _, c := range traps {
		_, err := e.Run(context.Background(), "../testdata/fuzzfix", c.fn)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%s: expected %q trap, got %v", c.fn, c.want, err)
		}
	}
}

// A function that a package implements in assembly cannot run. A call stops
// with its name, also when it returns nothing: the caller would go on with
// data that was never written.
func TestAssemblyFuncTraps(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(dir, "go.mod"), "module asm\n\ngo 1.24\n")
	mustWriteFile(t, filepath.Join(dir, "lib", "lib.go"), "package lib\n\nfunc Fill(p []byte)\n")
	mustWriteFile(t, filepath.Join(dir, "lib", "lib.s"), "")
	mustWriteFile(t, filepath.Join(dir, "main.go"), `package asm

import "asm/lib"

func Call() byte { p := make([]byte, 1); lib.Fill(p); return p[0] }

func Defer() { defer lib.Fill(nil) }

func Value() { f := lib.Fill; f(nil) }
`)
	e := minigo.NewEngine(dir)
	for _, fn := range []string{"Call", "Defer", "Value"} {
		_, err := e.Run(context.Background(), "asm", fn)
		if err == nil || !strings.Contains(err.Error(), "no implementation for bodiless decl lib.Fill") {
			t.Errorf("%s: got error %v", fn, err)
		}
	}
}

// WithArgs makes `minigo run dir -- args` visible to the script as
// os.Args (the script dir is argv[0], like a compiled program).
func TestScriptArgs(t *testing.T) {
	e := minigo.NewEngine("..", testAssets, minigo.WithArgs([]string{"./testdata/fuzzfix", "-v", "x"}))
	got := run(t, e, "../testdata/fuzzfix", "OsArgs")
	if got != "./testdata/fuzzfix,-v,x" {
		t.Errorf("OsArgs = %v", got)
	}
}

type typedSpecialErr struct{ code int }

func (e *typedSpecialErr) Error() string { return fmt.Sprintf("typed failure %d", e.code) }

// TestSpecialFormErrorUnwrap pins that a handler's own error value
// survives the VM: the trap keeps it as Err (Unwrap), so a host can
// errors.As its typed error — and still read the trap's DSL frames.
func TestSpecialFormErrorUnwrap(t *testing.T) {
	e := minigo.NewEngine("..", testAssets)
	e.Bind("example.com/dsl", map[string]runtime.Value{})
	e.RegisterSpecial(runtime.SymbolID{PackagePath: "example.com/dsl", Name: "Fail"},
		func(ctx runtime.SpecialContext, call *runtime.QuotedCall) (runtime.Value, error) {
			return nil, &typedSpecialErr{code: 7}
		})

	_, err := e.Run(context.Background(), "../testdata/special", "FailTyped")
	var typed *typedSpecialErr
	if !errors.As(err, &typed) || typed.code != 7 {
		t.Fatalf("want *typedSpecialErr{7} through the trap, got %T: %v", err, err)
	}
	var trap *runtime.Trap
	if !errors.As(err, &trap) {
		t.Fatalf("want a *runtime.Trap, got %T", err)
	}
	if diff := cmp.Diff("typed failure 7", trap.Reason); diff != "" {
		t.Errorf("Reason mismatch (-want +got):\n%s", diff)
	}
	var names []string
	for _, f := range trap.Frames {
		// `at <path>:<line>[:<column>] in <name>()` (+ an indented source line)
		if i := strings.Index(f, " in "); i >= 0 {
			names = append(names, strings.SplitN(f[i+len(" in "):], "(", 2)[0])
		}
	}
	if diff := cmp.Diff([]string{"main.failVia", "main.FailTyped"}, names); diff != "" {
		t.Errorf("frames mismatch (-want +got):\n%s", diff)
	}
}

// TestLangGate: files under a module carry that module's `go` directive as
// their -lang, exactly like `go build`; a file's own `//go:build go1.x`
// constraint replaces it (floored at go1.21). Feature use newer than the
// effective lang is a compile-time error with gc's wording.
func TestLangGate(t *testing.T) {
	e := newEngine(t)
	runLangFiles := func(dir, fn string) (runtime.Value, error) {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			return nil, err
		}
		return e.RunFiles(context.Background(), files, fn)
	}
	runLang := func(dir, fn string) runtime.Value {
		t.Helper()
		v, err := runLangFiles(dir, fn)
		if err != nil {
			t.Fatalf("RunFiles(%s, %s): %v", dir, fn, err)
		}
		return v
	}
	rejects := []struct {
		dir string
		sub string
	}{
		{"../testdata/langgate/g117", "type parameter requires go1.18 or later (-lang was set to go1.17; check go.mod)"},
		{"../testdata/langgate/u117", "embedding interface element ~int | ~float64 requires go1.18 or later"},
		{"../testdata/langgate/a117", "predeclared any requires go1.18 or later"},
		{"../testdata/langgate/n125", "new(42) requires go1.26 or later (-lang was set to go1.25; check go.mod)"},
		{"../testdata/langgate/r121", "cannot range over 10 (untyped int constant): requires go1.22 or later"},
		{"../testdata/langgate/b117", "built-in min requires go1.21 or later"},
		// a local is in scope only where the spec says: the RHS of :=
		// and var, a range expression, and a signature still see the
		// predeclared name
		{"../testdata/langgate/ms117", "built-in min requires go1.21 or later"},    // min := min(1, 2)
		{"../testdata/langgate/vm120", "built-in min requires go1.21 or later"},    // var min = min(1, 2)
		{"../testdata/langgate/rm120", "built-in min requires go1.21 or later"},    // for min := range []int{min(1, 2)}
		{"../testdata/langgate/pa117", "predeclared any requires go1.18 or later"}, // func F(any int) any
		{"../testdata/langgate/i117", "type instantiation requires go1.18 or later"},
		// versioned names and instantiation inside builtin-call arguments
		// and conversions, plus instantiation through a selector
		{"../testdata/langgate/mk117", "predeclared any requires go1.18 or later"},      // make([]any, 0)
		{"../testdata/langgate/nw117", "predeclared any requires go1.18 or later"},      // new([]any)
		{"../testdata/langgate/cv117", "predeclared any requires go1.18 or later"},      // []any(nil)
		{"../testdata/langgate/sel", "function instantiation requires go1.18 or later"}, // lib.Id[[]int]
		{"../testdata/langgate/im117", "implicit function instantiation requires go1.18 or later"},
		// a go.mod with no `go` directive compiles at go1.16, like the
		// toolchain's documented default
		{"../testdata/langgate/nd16", "type parameter requires go1.18 or later (-lang was set to go1.16; check go.mod)"},
		// //go:build go1.19 in a go1.17 module: effective lang is
		// max(1.19, 1.21) = 1.21 — range-over-int (1.22) still fails and
		// the error reports the module's -lang, like gc.
		{"../testdata/langgate/tfl", "cannot range over 10 (untyped int constant): requires go1.22 or later (-lang was set to go1.17; check go.mod)"},
	}
	for _, c := range rejects {
		_, err := runLangFiles(c.dir, "main")
		if err == nil || !strings.Contains(err.Error(), c.sub) {
			t.Fatalf("%s: expected %q error, got %v", c.dir, c.sub, err)
		}
	}

	// Method type parameters are a hard parse error in go/parser before
	// go1.27, so the generic-method gate cases can only run on a new
	// enough host toolchain (same gate as TestGo127).
	if toolchainAtLeast(1, 27) {
		rejects27 := []struct {
			dir string
			sub string
		}{
			{"../testdata/langgate/m126", "generic method requires go1.27 or later (-lang was set to go1.26; check go.mod)"},
			// //go:build go1.26 in a go1.25 module: effective lang is
			// 1.26 — generic methods (1.27) fail and the error names
			// the file's own declared version, like gc.
			{"../testdata/langgate/tdc", "generic method requires go1.27 or later (file declares //go:build go1.26)"},
		}
		for _, c := range rejects27 {
			_, err := runLangFiles(c.dir, "main")
			if err == nil || !strings.Contains(err.Error(), c.sub) {
				t.Fatalf("%s: expected %q error, got %v", c.dir, c.sub, err)
			}
		}
	}

	// a go1.18 build tag lifts a go1.17 module's file to go1.18: generics OK.
	if got := runLang("../testdata/langgate/tok", "Answer"); got != int64(42) {
		t.Fatalf("tok/Answer: got %v", got)
	}
	// x.f[k] on a field/method selection with a selector or binary index
	// is indexing, not instantiation: a go1.16 module accepts it.
	if got := runLang("../testdata/langgate/fx116", "F"); got != int64(17) {
		t.Fatalf("fx116/F: got %v", got)
	}
	// package-declared `any`/`min`/`new` shadow the predeclared names:
	// the gate must not flag them (gc doesn't).
	if got := runLang("../testdata/langgate/sh117", "M"); got != int64(1) {
		t.Fatalf("sh117/M: got %v", got)
	}
	// a parameter or local shadows a package-level function or type that it
	// shares its name with, so indexing it is no instantiation.
	if got := runLang("../testdata/langgate/ix117", "Local"); got != int64(7) {
		t.Fatalf("ix117/Local: got %v", got)
	}
	// so is indexing a table of another package with a selector, a
	// dereference or an operation.
	if got := runLang("../testdata/langgate/ix117", "Table"); got != int64(1) {
		t.Fatalf("ix117/Table: got %v", got)
	}
	// function-level declarations shadow them too, scoped to their
	// block: locals `min`/`new`/`clear`, params, and local `type any`.
	lo := []struct {
		fn   string
		want runtime.Value
	}{
		{"Lo", int64(1)},  // min := func(a,b int) int
		{"Pm2", int64(2)}, // param `min func(a,b int) int`
		{"Ty", int64(5)},  // local `type any = int`
		{"If", int64(7)},  // if-init `new := func(int) *int`
		{"Sel", int64(0)}, // local `clear` func over a map
	}
	for _, c := range lo {
		if got := runLang("../testdata/langgate/lo117", c.fn); got != c.want {
			t.Fatalf("lo117/%s: got %v", c.fn, got)
		}
	}

	// outside any module there is no -lang at all — everything goes,
	// like `go run` on module-less files.
	dir := t.TempDir()
	src := `package main

func Id[T any](x T) T { return x }

func Answer() int { return Id(42) }
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	e2 := minigo.NewEngine(dir, testAssets)
	if got := run(t, e2, dir, "Answer"); got != int64(42) {
		t.Fatalf("unbounded/Answer: got %v", got)
	}
}

func TestRunFile(t *testing.T) {
	// like `go run gen.go`: an explicit file is a one-file package —
	// build constraints are ignored and siblings are not read — and it
	// never replaces its directory's package.
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("gen.go", "//go:build ignore\n\npackage main\n\nfunc Name() string { return \"gen\" }\n")
	write("lib.go", "package lib\n\nfunc Name() string { return \"lib\" }\n")
	e := newEngine(t)
	if got := run(t, e, filepath.Join(dir, "gen.go"), "Name"); got != "gen" {
		t.Errorf("file: got %v, want gen", got)
	}
	if got := run(t, e, dir, "Name"); got != "lib" {
		t.Errorf("dir after file: got %v, want lib", got)
	}
	if _, err := e.Run(context.Background(), filepath.Join(dir, "missing.go"), "Name"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing file: got %v, want a not-found error", err)
	}
}

func TestLenientIndexIsolation(t *testing.T) {
	t.Parallel()
	// inspect.DirOf builds leniently (it must enumerate decls that would
	// not compile, like duplicate methods). The lenient package must not
	// leak into the canonical caches: a strict load of the same dir still
	// reports the redeclare, and DirOf still works after a strict load
	// has failed.
	e := newEngine(t)
	if got := run(t, e, "../testdata/inspectuse", "MethodsDup"); got != "ok" {
		t.Fatalf("DirOf lenient build: %v", got)
	}
	if _, err := e.Package(context.Background(), "../testdata/dupmethods"); err == nil {
		t.Fatalf("strict load after lenient build must reject the redeclare")
	} else if !strings.Contains(err.Error(), "already declared") {
		t.Fatalf("want a method redeclared error, got %v", err)
	}

	e2 := newEngine(t)
	if _, err := e2.Package(context.Background(), "../testdata/dupmethods"); err == nil {
		t.Fatalf("strict load must reject the redeclare")
	}
	if got := run(t, e2, "../testdata/inspectuse", "MethodsDup"); got != "ok" {
		t.Fatalf("DirOf after failed strict load: %v", got)
	}
}

func TestDirScopeFilenameVisibility(t *testing.T) {
	// LoadDirScope keeps go/build's FILENAME invisibility: a _GOOS/_GOARCH
	// suffixed sibling is never read, while //go:build-excluded files still
	// contribute (task-runner conventions).
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "//go:build task\n\npackage main\n\nfunc main() {}\n")
	write("helpers.go", "//go:build task\n\npackage main\n\nfunc helper() string { return \"posix\" }\n")
	write("win_windows.go", "//go:build task\n\npackage main\n\nfunc helper() string { return \"windows\" }\n")
	e := newEngine(t)
	p, err := e.LoadDirScope(context.Background(), filepath.Join(dir, "main.go"))
	if err != nil {
		t.Fatalf("LoadDirScope: %v", err)
	}
	v, err := e.Call(context.Background(), p, "helper")
	if err != nil {
		t.Fatalf("call helper: %v", err)
	}
	if v != "posix" {
		t.Fatalf("helper: got %v, want posix (a _windows.go sibling must be invisible)", v)
	}
}

func TestDirWalkSkipsCgo(t *testing.T) {
	// cgo files are invisible to directory walks like _test.go files:
	// the resolver drops them from GoFiles, so a package that carries
	// `import "C"` files still loads. Only an explicitly named file
	// reports "cgo is not supported" at index time.
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ok.go", "package foo\n\nfunc OK() int { return 1 }\n")
	write("cgo.go", "package foo\n\nimport \"C\"\n\nfunc FromC() int { return 2 }\n")

	e := newEngine(t)
	ctx := context.Background()
	p, err := e.Package(ctx, dir)
	if err != nil {
		t.Fatalf("Package(%s): %v", dir, err)
	}
	if len(p.Files) != 1 {
		t.Fatalf("the cgo file must be skipped: got %d files", len(p.Files))
	}
	if runtime.ConcreteIndex(p.Index).Funcs["FromC"] != nil {
		t.Error("FromC must not index — its file imports \"C\"")
	}
	v, err := e.Call(ctx, p, "OK")
	if err != nil || v != int64(1) {
		t.Fatalf("call OK: %v, %v", v, err)
	}

	// an explicitly named cgo file still fails, loudly
	if _, err := e.LoadFile(ctx, filepath.Join(dir, "cgo.go")); err == nil ||
		!strings.Contains(err.Error(), "cgo is not supported") {
		t.Fatalf("LoadFile on a cgo file must fail: got %v", err)
	}

	// a directory holding only cgo files has no buildable Go files —
	// the error must name why
	only := t.TempDir()
	if err := os.WriteFile(filepath.Join(only, "cgo.go"), []byte("package bar\n\nimport \"C\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Package(ctx, only); err == nil ||
		!strings.Contains(err.Error(), "cgo") {
		t.Fatalf("all-cgo dir must fail naming cgo: got %v", err)
	}
}

type boundIssue struct {
	ID    int64
	Title string
	Done  bool
}

// TestBoundStructLiteral binds a host struct type through HostTypeOf:
// a script `store.Issue{...}` literal mints a real *issue, so the bound
// html/template sees its fields, field reads/writes land on the box,
// and the value round-trips into the bound package's own functions
// (#1068).
func TestBoundStructLiteral(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/store", map[string]runtime.Value{
		"Issue": minigo.HostTypeOf(boundIssue{}),
		"Describe": minigo.WrapFunc("store.Describe", func(i boundIssue) string {
			return fmt.Sprintf("%d:%s:%v", i.ID, i.Title, i.Done)
		}),
		"SumIDs": minigo.WrapFunc("store.SumIDs", func(xs []boundIssue) int64 {
			var s int64
			for _, i := range xs {
				s += i.ID
			}
			return s
		}),
		"SumMap": minigo.WrapFunc("store.SumMap", func(m map[string]boundIssue) int64 {
			var s int64
			for _, i := range m {
				s += i.ID
			}
			return s
		}),
	})
	for fn, want := range map[string]any{
		"Render":        "7:x:false",
		"RenderZero":    "0::false",
		"Fields":        "7:y:true",
		"RoundTrip":     "7:x:true",
		"InSlice":       int64(3),
		"InMap":         int64(3),
		"InSliceElided": int64(4),
	} {
		got := run(t, e, "../testdata/boundstruct", fn)
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", fn, diff)
		}
	}
	// a keyed field the host struct does not declare traps like gc's
	// compile-time "unknown field" — it is not a script-level panic.
	_, err := e.Run(context.Background(), "../testdata/boundstruct", "BadField")
	if err == nil || !strings.Contains(err.Error(), "has no field Nope") {
		t.Fatalf("want unknown-field trap, got %v", err)
	}
}

// TestBoundStructLiteralOpaque documents the boundary HostTypeOf
// removes: a bound type symbol with no host backing — the shape
// `minigo gen-intrinsics` emits for non-struct types — has no field
// knowledge, so a keyed literal traps rather than minting a struct.
func TestBoundStructLiteralOpaque(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/store", map[string]runtime.Value{
		"Issue": &runtime.TypeDef{Name: "Issue", Kind: runtime.KindNamedBasic},
	})
	_, err := e.Run(context.Background(), "../testdata/boundstruct", "Render")
	if err == nil || !strings.Contains(err.Error(), "Issue has no field ID") {
		t.Fatalf("want no-field trap, got %v", err)
	}
}

// TestHTMLTemplateBound runs the bound html/template: script struct
// data escapes by context, script methods and template.HTML values work,
// and Must panics with the parse error.
func TestHTMLTemplateBound(t *testing.T) {
	e := newEngine(t)
	got := []any{
		run(t, e, "../testdata/htmltmpl", "Render"),
		run(t, e, "../testdata/htmltmpl", "ParseError"),
		run(t, e, "../testdata/htmltmpl", "MissingField"),
		run(t, e, "../testdata/htmltmpl", "MissingMethod"),
		run(t, e, "../testdata/htmltmpl", "Escaper"),
		run(t, e, "../testdata/htmltmpl", "HTMLSpread"),
	}
	want := []any{
		`<p title="&lt;bob&gt;">&lt; &lt;bob&gt; <b>x</b></p>|a&amp;b`,
		"template: bad:1: unclosed action",
		`error: template: m:1:2: executing "m" at <.Nope>: can't evaluate field Nope in type *struct { Name interface {}; Badge interface {}; Initial interface {} }`,
		`error: template: m:1:10: executing "m" at <.Initial.Nope>: can't evaluate field Nope in type interface {}`,
		`&lt;b&gt;x&lt;/b&gt;&lt;i&gt;y&lt;/i&gt;|a+b%26c`,
		"x&y",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("html/template (-want +got):\n%s", diff)
	}
}

// TestHostNamedMapIndex indexes a boxed host named map (url.Values as
// http.Request.URL.Query() hands it over): plain and comma-ok reads.
func TestHostNamedMapIndex(t *testing.T) {
	e := newEngine(t)
	q := url.Values{"tag": {"a", "b"}, "name": {"x"}}
	got := run(t, e, "../testdata/htmltmpl", "HostQuery", &runtime.GoValue{V: q})
	if diff := cmp.Diff("a,b|x|TF", got); diff != "" {
		t.Errorf("HostQuery (-want +got):\n%s", diff)
	}
	got = run(t, e, "../testdata/htmltmpl", "HostSliceOOB", &runtime.GoValue{V: net.IP{1, 2, 3, 4}})
	if diff := cmp.Diff("runtime error: index out of range [18446744073709551615] with length 4", got); diff != "" {
		t.Errorf("HostSliceOOB (-want +got):\n%s", diff)
	}
}

// TestHostBoxedWrites writes, deletes, clears, ranges over and slices
// boxed host named maps and slices handed in by the embedder (an
// http.Request's URL.Query(), w.Header(), url.Values, net.IP), including
// nested element writes in tuples and through pointers. Wants come from
// running testdata/hostboxed natively.
func TestHostBoxedWrites(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	ip := func() runtime.Value { return &runtime.GoValue{V: net.IP{1, 2, 3, 4}} }
	hdr := func() runtime.Value { return &runtime.GoValue{V: http.Header{"A": {"a0", "a1"}, "B": {"b0"}}} }
	got := []any{
		run(t, e, "../testdata/hostboxed", "Handler",
			&runtime.GoValue{V: httptest.NewRecorder()},
			&runtime.GoValue{V: httptest.NewRequest("GET", "/?a=1&b=2&b=3", nil)}),
		run(t, e, "../testdata/hostboxed", "Values", &runtime.GoValue{V: url.Values{"a": {"1"}, "b": {"2"}, "c": {"3"}}}),
		run(t, e, "../testdata/hostboxed", "IP", ip()),
		run(t, e, "../testdata/hostboxed", "SliceOOB", ip()),
		run(t, e, "../testdata/hostboxed", "SetOOB", ip()),
		run(t, e, "../testdata/hostboxed", "Nested", &runtime.GoValue{V: url.Values{"tag": {"a", "b"}}}),
		run(t, e, "../testdata/hostboxed", "NestedMissing", &runtime.GoValue{V: url.Values{}}),
		run(t, e, "../testdata/hostboxed", "ContainsFunc", &runtime.GoValue{V: url.Values{"tag": {"a", "go"}}}),
		run(t, e, "../testdata/hostboxed", "Helpers", &runtime.GoValue{V: http.Header{"B": {"2"}, "A": {"1"}}}, ip()),
		run(t, e, "../testdata/hostboxed", "NestedTuple", hdr(), ip()),
		run(t, e, "../testdata/hostboxed", "NestedTupleOrder", hdr()),
		run(t, e, "../testdata/hostboxed", "NestedTupleMissing", hdr()),
		run(t, e, "../testdata/hostboxed", "NestedContainers", hdr()),
		run(t, e, "../testdata/hostboxed", "NestedPtr", hdr(), ip()),
		run(t, e, "../testdata/hostboxed", "NestedAddrMissing", hdr()),
	}
	want := []any{
		"a=1&b=2,3&z=9 12 2",
		"b=2&c=3&z=9 1 1 0",
		"?0102 2 net.IP|0:1 1:2 2:3 3:4 9.2.3.4",
		"runtime error: slice bounds out of range [:5] with capacity 4",
		"runtime error: index out of range [4] with length 4",
		"tag=X,b!",
		"runtime error: index out of range [0] with length 0",
		"true false -1",
		"[A B] 2 true 3 4 true3",
		"[a1 a0][p q][r q] [s][q y] [r x]map[A:[s] B:[v x]] 9.3.2.4",
		"[n0 n1][m0]",
		"runtime error: index out of range [0] with length 0 [a0 a1]",
		"map[A:[r0 r1] B:[rb]]map[A:[w0 w1] B:[wb]]map[A:[s0 s1] B:[sb]]map[A:[m0 m1] B:[mb]]",
		"map[A:[t a1!] B:[v] Z:[z]]1.9.4.3[e+ a1!] 7.4.9.3e+7",
		"runtime error: index out of range [0] with length 0",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("hostboxed (-want +got):\n%s", diff)
	}
}

// TestHostBoxedNamed runs append, copy, spread, conversions, the
// slices/sort helpers, literals and make on a boxed host net.IP and
// the operators and conversions on a boxed host template.HTML, handed in
// by the embedder, plus the script-built forms of both. Wants come from
// running testdata/hostnamed natively; hostAfter is the host argument
// after the call, so an in-place operation is seen to write the host
// backing.
func TestHostBoxedNamed(t *testing.T) {
	e := newEngine(t)
	box := func(v any) []runtime.Value { return []runtime.Value{&runtime.GoValue{V: v}} }
	ip := func() []runtime.Value { return box(net.IP{1, 2, 3, 4}) }
	html := func() []runtime.Value { return box(template.HTML("<b>hi</b>")) }
	cases := []struct {
		fn        string
		args      []runtime.Value
		want      string
		hostAfter any
	}{
		{"Append", ip(), "?0102030409 net.IP 5|?01020304010203 7|?010207|1.2.7.4", net.IP{1, 2, 7, 4}},
		{"AppendNil", box(net.IP(nil)), "?0102 net.IP|?03 net.IP|?04 net.IP", net.IP(nil)},
		{"Spread", ip(), "[0 1 2 3 4]|1.3.4.4 net.IP|12|3", net.IP{1, 3, 4, 4}},
		{"Copy", ip(), "4 [1 2 3 4 0 0]|2 3 2|120.121.8.3", net.IP{120, 121, 8, 3}},
		{"CopyIP", append(box(net.IP{1, 2, 3, 4}), box(net.IP{5, 6})...), "2 5.6.3.4 ?0506", net.IP{5, 6, 3, 4}},
		{"Convert", ip(), `[1 2 3 4] []uint8 "\x01\x02\x03\x04" [1 2 3 4] [4]uint8`, net.IP{1, 2, 3, 4}},
		{"ConvertShort", ip(), "runtime error: cannot convert slice with length 4 to array or pointer to array with length 8", net.IP{1, 2, 3, 4}},
		{"ConvertTo", ip(), "10.20.30.40 net.IP|01:02:03:04 net.HardwareAddr|true|97.98.99.100 net.IP", net.IP{1, 2, 3, 4}},
		{"Helpers", box(net.IP{4, 1, 3, 2}), "4.1.3.2 net.IP|1.2.3.4|4.3.2.1|4.3.2.1|1 true|false", net.IP{4, 3, 2, 1}},
		{"Reshape", box(net.IP{1, 1, 2, 2}), "?0102 net.IP|?010202 net.IP|?010203 net.IP|1.2.2.0", net.IP{1, 2, 2, 0}},
		{"Alias", ip(), "99.3.4.0 ?630304 net.IP", net.IP{99, 3, 4, 0}},
		{"Captured", ip(), "?0902030405 5", net.IP{1, 2, 3, 4}},
		{"SortSlice", box(net.IP{4, 1, 3, 2}), "4.3.2.1 1.2.3.4 true", net.IP{1, 2, 3, 4}},
		{"SortStrings", box(sort.StringSlice{"b", "a", "c"}), "[a b c] true", sort.StringSlice{"a", "b", "c"}},
		{"Parsed", nil, "?0102030409 net.IP|1|9.4.3.2 net.IP|4.3.2.9|[4 3 2 9]", nil},
		{"Literal", nil, "1.2.3.4 net.IP 4|9.0.0.7|?0a000b 3 8|1.2.3.4|true 0", nil},
		{"LiteralOps", nil, "?0102030405 net.IP|1 9.2.3.4|[9 2 3 4]|4.3.2.9 net.IP", nil},
		{"MakeOOB", nil, "runtime error: makeslice: len out of range", nil},
		{"MakeTypedConst", nil, "2 4", nil},
		{"MakeMap", nil, "map[a:[1 2]] 1a=1&a=2", nil},
		{"Add", html(), "<b>hi</b>x! template.HTML 11", template.HTML("<b>hi</b>")},
		{"Order", html(), "true false true true true true", template.HTML("<b>hi</b>")},
		{"Bytes", html(), `[60 98 62] []uint8|9|"<b>hi</b>" string`, template.HTML("<b>hi</b>")},
		{"Script", nil, "<i>x template.HTML true 105 <i>x", nil},
	}
	for _, c := range cases {
		t.Run(c.fn, func(t *testing.T) {
			got := run(t, e, "../testdata/hostnamed", c.fn, c.args...)
			if diff := cmp.Diff(c.want, got); diff != "" {
				t.Errorf("%s (-want +got):\n%s", c.fn, diff)
			}
			if c.hostAfter != nil {
				if diff := cmp.Diff(c.hostAfter, c.args[0].(*runtime.GoValue).V); diff != "" {
					t.Errorf("%s host argument after the call (-want +got):\n%s", c.fn, diff)
				}
			}
		})
	}
}

// TestHostNilMap reads nil named host maps and slices — a request's Form
// and Trailer, and nil boxes the embedder hands in — as typed nils that
// keep their host type, next to a populated one. Wants come from running
// testdata/hostnil natively.
func TestHostNilMap(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	req := func() runtime.Value {
		return &runtime.GoValue{V: httptest.NewRequest("GET", "/?a=1", nil)}
	}
	const ref = "../testdata/hostnil"
	got := []any{
		run(t, e, ref, "Equal", req()),
		run(t, e, ref, "Spelling", req()),
		run(t, e, ref, "Reads", req()),
		run(t, e, ref, "Writes", req()),
		run(t, e, ref, "ClearNil", &runtime.GoValue{V: url.Values(nil)}, &runtime.GoValue{V: net.IP(nil)}),
		run(t, e, ref, "Interface", req()),
		run(t, e, ref, "Assign", req()),
		run(t, e, ref, "Host", req()),
		run(t, e, ref, "NonNil", req()),
		run(t, e, ref, "Handed", &runtime.GoValue{V: http.Header(nil)}, &runtime.GoValue{V: net.IP(nil)}, &runtime.GoValue{V: url.Values(nil)}),
	}
	want := []any{
		"true true false false true true true nil true 0 true false true",
		"url.Values map[] 0 url.Values(nil) map[]|map[]",
		"0 0 true false true true false true true true true [] 0 true",
		"0 assignment to entry in nil map assignment to entry in nil map",
		"true true true true 0 0 0 0",
		"false url.Values true true values true false true true",
		"true true true true true false true true 2 1 true true 0 falsetrue",
		`null{"f":null,"t":null} true url.Values true 0|map[]|<nil>`,
		"false true url.Values 1 1 false false false 2 false|a=1&z=9",
		"true true true 0 0 0 true 0 http.Header net.IP url.Values false map[] <nil> true true<nil>false",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("hostnil (-want +got):\n%s", diff)
	}
}

// TestTemplateFuncMap registers script and bound funcs through
// template.FuncMap under both template bindings. Wants come from
// `go run ./testdata/funcmap`.
func TestTemplateFuncMap(t *testing.T) {
	t.Parallel()
	e := newEngine(t)
	e.Bind("github.com/podhmo/minigo/testdata/funcmap/identity", map[string]runtime.Value{
		"Same": &runtime.GoValue{V: func(a, b any) bool {
			av, bv := reflect.ValueOf(a), reflect.ValueOf(b)
			return av.IsValid() && bv.IsValid() && av.Type() == bv.Type() && av.Pointer() == bv.Pointer()
		}},
		"AddIntKey": &runtime.GoValue{V: func(x any) { x.(map[any]string)[int(1)] = "host" }},
		"Len":       &runtime.GoValue{V: func(m map[any]string) int { return len(m) }},
	})
	var got []any
	for _, fn := range []string{
		"Text", "Fail", "HTML", "NilFields", "Builtins",
		"TypedParams", "WrongTypes", "NilElems", "Panics", "NotFunc", "CallbackPanics", "Goroutine", "HiddenFields", "HTMLTyped",
		"NestedRenderFresh", "NestedRenderEmbedInit", "ChildMapWrite", "SharedAnyArgs", "NestedRenderMethod", "CallbackReturnsFresh", "CallbackNestedStructFresh", "CallbackRefreshMethodsOnce", "MethodMapStaysFresh", "NestedChildMapStaysFresh", "IntKeyMapStaysCanonical",
	} {
		got = append(got, run(t, e, "../testdata/funcmap", fn))
	}
	want := []any{
		"BOB BOB! a-b 3",
		`template: t:1:2: executing "t" at <fail>: error calling fail: boom`,
		"<p><b>&lt;Bob&gt;</b> &lt;bob&gt;</p>",
		"[] 0",
		`[a][b]3 42 0 | template: e:1:2: executing "e" at <atoi "x">: error calling atoi: strconv.Atoi: parsing "x": invalid syntax`,
		// slices, arrays, maps and pointers of script structs reach funcs
		// declaring them; bump's write through its slice parameter reaches
		// the data (first reads 100)
		"10 7 15 3 5 20 12 me me 0100",
		// the mismatch error is gc's wording from `wrong type` on; the
		// template position before it differs (the arg's, in gc)
		strings.Join([]string{
			"wrong type for value; expected *main.user; got int",
			"wrong type for value; expected *main.user; got main.user",
			"wrong type for value; expected main.pt; got main.user",
			"wrong type for value; expected main.pt; got int",
		}, "\n"),
		// nil slices and maps of script structs: len 0, print as empty,
		// nil in the funcs declaring them
		"0 [] 0 map[] 0 true true true true empty n",
		// a script panic reaches the template as its payload
		strings.Join([]string{
			`template: str:1:2: executing "str" at <p>: error calling p: boom`,
			`template: err:1:2: executing "err" at <p>: error calling p: eboom`,
			`template: int:1:2: executing "int" at <p>: error calling p: 42`,
			`template: custom:1:2: executing "custom" at <p>: error calling p: code 7`,
			`template: stringer:1:2: executing "stringer" at <p>: error calling p: tag:x`,
			`template: nilmap:1:2: executing "nilmap" at <p>: error calling p: assignment to entry in nil map`,
			`template: index:1:2: executing "index" at <p>: error calling p: runtime error: index out of range [3] with length 0`,
		}, "\n"),
		// Template.Funcs panics, recoverably, on what it cannot register
		`value for bad not a function; value for bad not a function; value for bad not a function; function name "1bad" is not a valid identifier; function f has 3 return values; should be 1 or 2; X`,
		// other callbacks keep propagating their panic payload
		strings.Join([]string{
			"sort 1 true", "once once", "map map a", "handler handler",
			`template: t:1:2: executing "t" at <p>: error calling p: tmpl`,
			"sort 1 true", "once once", "map map a", "handler handler",
		}, "\n"),
		strings.Join([]string{
			"10/<nil>",
			`/template: g1:1:2: executing "g1" at <p>: error calling p: gp`,
			"me/wrong type for value; expected *main.user; got int",
		}, "\n"),
		// two struct values with no exported members fold back to their
		// own originals (a zero-size *struct{} would share one address)
		"1 2",
		"<ul><li>1,2</li><li>3,4</li></ul>",
		"new",
		"7",
		"ok",
		"true",
		"ok",
		"new",
		"new",
		"x|new/1",
		"new",
		"new",
		"1",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("FuncMap (-want +got):\n%s", diff)
	}
}

// sysMeta is a host value a script FileInfo's Sys carries back across
// the proxy — SysTag asserts the concrete type survives unwrapped.
type sysMeta struct{ N int }

// TestScriptFSIntoHost: a script filesystem — a //go:embed'd embed.FS
// or a script type declaring fs.FS methods — crosses a bound host
// function's fs.FS parameter through a live proxy, and bound
// text/template and html/template expose ParseFS consuming the same
// value (#1068).
func TestScriptFSIntoHost(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/fsbox", map[string]runtime.Value{
		"ReadFile": &runtime.GoValue{V: func(fsys fs.FS, name string) (string, error) {
			b, err := fs.ReadFile(fsys, name)
			if err != nil {
				return "", err
			}
			return string(b), nil
		}},
		"Glob": &runtime.GoValue{V: func(fsys fs.FS, pattern string) (string, error) {
			names, err := fs.Glob(fsys, pattern)
			return strings.Join(names, ","), err
		}},
		"Stat": &runtime.GoValue{V: func(fsys fs.FS, name string) string {
			fi, err := fs.Stat(fsys, name)
			if err != nil {
				return "err:" + err.Error()
			}
			return fmt.Sprintf("%s %d %v %q", fi.Name(), fi.Size(), fi.IsDir(), fi.Mode())
		}},
		"Token": &runtime.GoValue{V: func() any { return sysMeta{N: 7} }},
		"OpenFile": &runtime.GoValue{V: func(fsys fs.FS, name string) (fs.File, error) {
			return fsys.Open(name)
		}},
		"ReadAllFile": &runtime.GoValue{V: func(f fs.File) (string, error) {
			b, err := io.ReadAll(f)
			if err != nil {
				return "", err
			}
			fi, err := f.Stat()
			if err != nil {
				return "", err
			}
			return fi.Name() + ":" + string(b), nil
		}},
		"ReadDirFileNames": &runtime.GoValue{V: func(f fs.ReadDirFile) (string, error) {
			ents, err := f.ReadDir(-1)
			if err != nil {
				return "", err
			}
			names := make([]string, 0, len(ents))
			for _, ent := range ents {
				names = append(names, ent.Name())
			}
			return strings.Join(names, ","), nil
		}},
		"Probes": &runtime.GoValue{V: func(fsys fs.FS, name string) string {
			f, err := fsys.Open(name)
			if err != nil {
				return "err:" + err.Error()
			}
			defer f.Close()
			_, seek := f.(io.Seeker)
			_, wt := f.(io.WriterTo)
			_, rd := f.(fs.ReadDirFile)
			return fmt.Sprintf("seek:%v writeto:%v readdir:%v", seek, wt, rd)
		}},
		"ChunkedReadDir": &runtime.GoValue{V: func(fsys fs.FS, name string, n int64) (string, error) {
			f, err := fsys.Open(name)
			if err != nil {
				return "", err
			}
			defer f.Close()
			rd, ok := f.(fs.ReadDirFile)
			if !ok {
				return "", fmt.Errorf("%T is not an fs.ReadDirFile", f)
			}
			var names []string
			for {
				ents, err := rd.ReadDir(int(n))
				for _, ent := range ents {
					names = append(names, ent.Name())
				}
				if err != nil {
					if err == io.EOF {
						break
					}
					return "", err
				}
				if len(ents) == 0 {
					break
				}
			}
			return strings.Join(names, ","), nil
		}},
		"ReReadDir": &runtime.GoValue{V: func(fsys fs.FS, name string, n int64) (string, error) {
			f, err := fsys.Open(name)
			if err != nil {
				return "", err
			}
			defer f.Close()
			rd, ok := f.(fs.ReadDirFile)
			if !ok {
				return "", fmt.Errorf("%T is not an fs.ReadDirFile", f)
			}
			drain := func() ([]string, error) {
				var names []string
				for {
					ents, err := rd.ReadDir(int(n))
					for _, ent := range ents {
						names = append(names, ent.Name())
					}
					if err != nil {
						if err == io.EOF {
							return names, nil
						}
						return nil, err
					}
					if len(ents) == 0 {
						return names, nil
					}
				}
			}
			first, err := drain()
			if err != nil {
				return "", err
			}
			sk, ok := f.(io.Seeker)
			if !ok {
				return "", fmt.Errorf("%T is not an io.Seeker", f)
			}
			if _, err := sk.Seek(0, io.SeekStart); err != nil {
				return "", err
			}
			second, err := drain()
			if err != nil {
				return "", err
			}
			return strings.Join(first, ",") + "," + strings.Join(second, ","), nil
		}},
		"ReadDirNames": &runtime.GoValue{V: func(fsys fs.FS, name string) (string, error) {
			ents, err := fs.ReadDir(fsys, name)
			if err != nil {
				return "", err
			}
			names := make([]string, 0, len(ents))
			for _, ent := range ents {
				names = append(names, ent.Name())
			}
			return strings.Join(names, ","), nil
		}},
		"SysTag": &runtime.GoValue{V: func(fsys fs.FS, name string) string {
			fi, err := fs.Stat(fsys, name)
			if err != nil {
				return "err:" + err.Error()
			}
			if m, ok := fi.Sys().(sysMeta); ok {
				return fmt.Sprintf("sys:%d", m.N)
			}
			return "nosys"
		}},
	})
	got := []any{
		run(t, e, "../testdata/scriptfs", "EmbedToHostFS"),
		run(t, e, "../testdata/scriptfs", "EmbedGlob"),
		run(t, e, "../testdata/scriptfs", "ParseFSEmbed"),
		run(t, e, "../testdata/scriptfs", "ParseFSEmbedHTML"),
		run(t, e, "../testdata/scriptfs", "ScriptToHostFS"),
		run(t, e, "../testdata/scriptfs", "ScriptToHostFSStat"),
		run(t, e, "../testdata/scriptfs", "EmbedMissing"),
		run(t, e, "../testdata/scriptfs", "HostFileProbes"),
		run(t, e, "../testdata/scriptfs", "HostDirProbes"),
		run(t, e, "../testdata/scriptfs", "HostEmbedFileProbes"),
		run(t, e, "../testdata/scriptfs", "HostEmbedDirProbes"),
		run(t, e, "../testdata/scriptfs", "HostReadDirChunked"),
		run(t, e, "../testdata/scriptfs", "HostEmptyDir"),
		run(t, e, "../testdata/scriptfs", "HostEmptyFile"),
		run(t, e, "../testdata/scriptfs", "HostSysTag"),
		run(t, e, "../testdata/scriptfs", "HostSeekDir"),
		run(t, e, "../testdata/scriptfs", "HostRoundTripFile"),
		run(t, e, "../testdata/scriptfs", "HostRoundTripDir"),
		run(t, e, "../testdata/scriptfs", "HostRePassFile"),
		run(t, e, "../testdata/scriptfs", "HostRePassDir"),
	}
	want := []any{
		"in-b",
		"tpl/a.tmpl",
		"hello world",
		"hello &lt;x&gt;",
		"hi host",
		"hello.txt 7 false \"----------\"",
		"open tpl/missing.txt: file does not exist",
		"seek:false writeto:false readdir:false",
		"seek:true writeto:false readdir:true",
		"seek:true writeto:false readdir:false",
		"seek:false writeto:false readdir:true",
		"x,y,z",
		"[]",
		"[]",
		"sys:7",
		"x,y,z,x,y,z",
		"ok",
		"ok",
		"f:data",
		"x,y,z",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("script fs into host (-want +got):\n%s", diff)
	}
}

// M4-2b: an unexported interface method belongs to its declaring
// package — a.T's m() satisfies a.I but must never satisfy b.I.
func TestIfaceUnexportedMethodPkg(t *testing.T) {
	root := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "go.mod"), "module example.com/m\n\ngo 1.26\n")
	write(filepath.Join(root, "a", "a.go"), `package a

type I interface{ m() }

type T struct{}

func (T) m() {}

func Use(x I) { x.m() }

func Do() { Use(T{}) }
`)
	write(filepath.Join(root, "b", "b.go"), `package b

type I interface{ m() }

func Use(x I) {}
`)
	write(filepath.Join(root, "a", "sigs.go"), `package a

type JI = interface{ m() int }
type JS = interface{ m() string }

func (T) F(x interface{ m() int }) { x.m() }
`)
	write(filepath.Join(root, "shadow", "main.go"), `package main

import "example.com/m/a"

type I = interface{ m() }

func Use(x I) {}

// a field m declared in main does NOT shadow the promoted a.m:
// S still satisfies a.I.
type S struct {
	a.T
	m int
}

// a method m declared in main coexists with the promoted a.m:
// S2 satisfies both main's I and a's I.
type S2 struct{ a.T }

func (S2) m() {}

func main() {
	a.Use(S{})
	a.Use(S2{})
	Use(S2{})
}
`)
	write(filepath.Join(root, "badshadow", "main.go"), `package main

type I = interface{ m() }

func Use(x I) {}

// a field m declared in main DOES shadow a same-package promoted m:
// S4 lacks the method and fails main's I.
type T4 struct{}

func (T4) m() {}

type S4 struct {
	T4
	m int
}

func main() { Use(S4{}) }
`)
	write(filepath.Join(root, "sig", "main.go"), `package main

import "example.com/m/a"

func main() {
	var x any = a.T{}
	if _, ok := x.(interface{ F(a.JI) }); !ok {
		panic("same signature should match")
	}
	if _, ok := x.(interface{ F(a.JS) }); ok {
		panic("different unexported signatures must not match")
	}
}
`)
	write(filepath.Join(root, "local", "main.go"), `package main

import "example.com/m/a"

func main() {
	type S struct{ a.I }
	s := S{I: a.T{}}
	s.m()
}
`)
	write(filepath.Join(root, "ok", "main.go"), `package main

import "example.com/m/a"

func main() { a.Do() }
`)
	write(filepath.Join(root, "bad", "main.go"), `package main

import (
	"example.com/m/a"
	"example.com/m/b"
)

func main() { b.Use(a.T{}) }
`)
	e := minigo.NewEngine(root, testAssets)
	if _, err := e.Run(context.Background(), filepath.Join(root, "ok"), "main"); err != nil {
		t.Fatalf("same-package unexported method must satisfy: %v", err)
	}
	_, err := e.Run(context.Background(), filepath.Join(root, "bad"), "main")
	if err == nil || !strings.Contains(err.Error(), "cannot use a.T as I") {
		t.Fatalf("cross-package unexported method must not satisfy, got %v", err)
	}
	if _, err := e.Run(context.Background(), filepath.Join(root, "shadow"), "main"); err != nil {
		t.Fatalf("cross-package shadowing must not drop the promoted method: %v", err)
	}
	if _, err := e.Run(context.Background(), filepath.Join(root, "badshadow"), "main"); err == nil {
		t.Fatalf("a same-package declared field must shadow the promoted method")
	}
	if _, err := e.Run(context.Background(), filepath.Join(root, "sig"), "main"); err != nil {
		t.Fatalf("signature comparison under qualified requirement keys: %v", err)
	}
	_, err = e.Run(context.Background(), filepath.Join(root, "local"), "main")
	if err == nil {
		t.Fatalf("main cannot select a's unexported m (gc: undefined) — must error")
	}
}

// M4-2c: a defined type over a host struct keeps the methods promoted
// through the host's anonymous fields (gc: Wrap.M on `type Wrap Base`
// for Base = struct{ Inner }) but never the host type's own declared
// methods (gc: Wrap.Q undefined).
type hostEmbedInner struct{ X int }

func (hostEmbedInner) M() int64  { return 7 }
func (*hostEmbedInner) P() int64 { return 9 }

type hostEmbedBase struct {
	hostEmbedInner // anonymous field: methods promote even though its type is unexported
	N              int64
}

func (hostEmbedBase) Q() int64 { return 5 }

func TestHostDefinedTypePromotedMethods(t *testing.T) {
	root := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "go.mod"), "module example.com/m\n\ngo 1.26\n")
	write(filepath.Join(root, "call", "main.go"), `package main

import h "example.com/store"

type Wrap h.Base

func Main() int64 { var w Wrap; return w.M() }
`)
	write(filepath.Join(root, "callptr", "main.go"), `package main

import h "example.com/store"

type Wrap h.Base

func Main() int64 { var w Wrap; return w.P() }
`)
	write(filepath.Join(root, "satisfy", "main.go"), `package main

import h "example.com/store"

type Wrap h.Base

type I interface{ M() int64 }

func Use(x I) int64 { return x.M() }

func Main() int64 { var w Wrap; return Use(w) }
`)
	write(filepath.Join(root, "embed", "main.go"), `package main

import h "example.com/store"

type Wrap h.Base

type I interface{ M() int64 }

type S struct{ Wrap }

func Use(x I) int64 { return x.M() }

func Main() int64 { var s S; return Use(s) }
`)
	write(filepath.Join(root, "field", "main.go"), `package main

import h "example.com/store"

type Wrap h.Base

func Main() int64 { var w Wrap; w.N = 3; return w.N }
`)
	write(filepath.Join(root, "bad", "main.go"), `package main

import h "example.com/store"

type Wrap h.Base

func Main() int64 { var w Wrap; return w.Q() }
`)
	e := minigo.NewEngine(root, testAssets)
	e.Bind("example.com/store", map[string]runtime.Value{
		"Base": minigo.HostTypeOf(hostEmbedBase{}),
	})
	for dir, want := range map[string]int64{
		"call": 7, "callptr": 9, "satisfy": 7, "embed": 7, "field": 3,
	} {
		got, err := e.Run(context.Background(), filepath.Join(root, dir), "Main")
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatalf("%s mismatch (-want +got):\n%s", dir, diff)
		}
	}
	_, err := e.Run(context.Background(), filepath.Join(root, "bad"), "Main")
	if err == nil {
		t.Fatalf("the host type's own declared method Q must not transfer to the defined type")
	}
}

// TestBoundStarStarAssert pins the `x.(**T)` boundary on bound host
// types (M4-4): asserting a host **probeT to **lib.T resolves the
// unnamed pointer chain down to the named element, whose bound twin
// answers true — matching gc. The single-star and wrong-element
// asserts agree with gc too.
func TestBoundStarStarAssert(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/lib", map[string]runtime.Value{
		"T":   minigo.HostTypeOf(starPtrT{}),
		"U":   minigo.HostTypeOf(starPtrU{}),
		"New": minigo.WrapFunc("lib.New", func() **starPtrT { p := &starPtrT{X: 1}; return &p }),
	})
	for fn, want := range map[string]bool{
		"AssertStarStar": true,
		"AssertStar":     false,
		"WrongElem":      false,
	} {
		got := run(t, e, "../testdata/starptr", fn)
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", fn, diff)
		}
	}
}

type starPtrT struct{ X int }
type starPtrU struct{ Y int }

func TestHostSeqRange(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/lib", map[string]runtime.Value{
		"Pairs": &runtime.GoValue{V: func() iter.Seq2[string, int] {
			return func(yield func(string, int) bool) {
				if !yield("a", 1) {
					return
				}
				if !yield("b", 2) {
					return
				}
			}
		}},
		"Naturals": &runtime.GoValue{V: func() iter.Seq[int] {
			return func(yield func(int) bool) {
				for i := 0; ; i++ {
					if !yield(i) {
						return
					}
				}
			}
		}},
	})
	for fn, want := range map[string]runtime.Value{
		"BytesSplitSeq": "a|b",
		"HostSeq2":      int64(5),
		"HostSeqBreak":  int64(3),
	} {
		got := run(t, e, "../testdata/hostseqrange", fn)
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%s mismatch (-want +got):\n%s", fn, diff)
		}
	}
}

// A seq crossing to a host any carries its element's host type when one
// exists: iter.Seq[time.Duration] marshals as func(func(time.Duration)
// bool), not func(func(any) bool) (reflect cannot build the named
// iter.Seq instantiation, so the func spelling stands in).
func TestHostSeqElemSpelling(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/lib", map[string]runtime.Value{
		"TypeOf": &runtime.GoValue{V: func(x any) string {
			return reflect.TypeOf(x).String()
		}},
	})
	got := run(t, e, "../testdata/hostseqtype", "Spell")
	want := "func(func(time.Duration) bool)\niter.Seq2[int,string]\nfunc(func(interface {}) bool)"
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("mismatch (-want +got):\n%s", diff)
	}
}

func TestRunFiles(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"a.go": `package main

func main() string {
	return greet()
}
`,
		"b.go": `package main

func greet() string {
	return "hello"
}
`,
		// a same-package alternative: a list naming it is a
		// different program over the same directory
		"c.go": `package main

func greet() string {
	return "bye"
}
`,
	}
	var names []string
	for name, src := range files {
		abs := filepath.Join(root, name)
		if err := os.WriteFile(abs, []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
		if name != "c.go" { // the alternative stays out of the first list
			names = append(names, abs)
		}
	}
	sort.Strings(names)

	e := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	got, err := e.RunFiles(context.Background(), names, "main")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("hello", got); diff != "" {
		t.Fatalf("RunFiles result mismatch (-want +got):\n%s", diff)
	}

	// a different list over the same directory is a different
	// program — the earlier list's package must not be replayed
	cList := []string{names[0], filepath.Join(root, "c.go")}
	got, err = e.RunFiles(context.Background(), cList, "main")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("bye", got); diff != "" {
		t.Fatalf("RunFiles second list mismatch (-want +got):\n%s", diff)
	}

	// a .go symlink inside the allowed root names its target —
	// a target outside the root is refused
	outside := t.TempDir()
	evil := filepath.Join(outside, "evil.go")
	if err := os.WriteFile(evil, []byte("package main\n\nfunc greet() string { return \"evil\" }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.go")
	if err := os.Symlink(evil, link); err != nil {
		t.Fatal(err)
	}
	if _, err := e.RunFiles(context.Background(), []string{names[0], link}, "main"); err == nil {
		t.Fatal("expected an allowed-roots error for a symlinked file outside the root")
	}

	// a link whose target is inside the root runs: like `go run`,
	// the file counts as living where it is listed
	otherDir := filepath.Join(root, "other")
	if err := os.MkdirAll(otherDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(otherDir, "d.go"), []byte("package main\n\nfunc greet() string { return \"via link\" }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(root, "inner.go")
	if err := os.Symlink(filepath.Join(otherDir, "d.go"), inner); err != nil {
		t.Fatal(err)
	}
	got, err = e.RunFiles(context.Background(), []string{names[0], inner}, "main")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("via link", got); diff != "" {
		t.Fatalf("RunFiles linked file mismatch (-want +got):\n%s", diff)
	}

	// like gc, a named-file program rejects a bodiless declaration even
	// when main never reaches it; //go:linkname is the supported exception.
	bodiless := filepath.Join(root, "bodiless.go")
	if err := os.WriteFile(bodiless, []byte("package main\n\nfunc Walk()\n\nfunc main() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	eBodies := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	if _, err := eBodies.RunFiles(context.Background(), []string{bodiless}, "main"); err == nil || !strings.Contains(err.Error(), "missing function body") {
		t.Fatalf("expected a missing function body error, got %v", err)
	}
	linked := filepath.Join(root, "linked.go")
	if err := os.WriteFile(linked, []byte("package main\n\nimport _ \"unsafe\"\n\n//go:linkname nanotime runtime.nanotime\nfunc nanotime() int64\n\nfunc main() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	eLinked := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	if _, err := eLinked.RunFiles(context.Background(), []string{linked}, "main"); err != nil {
		t.Fatalf("linknamed bodiless declaration: %v", err)
	}

	linkedBlank := filepath.Join(root, "linkedblank.go")
	if err := os.WriteFile(linkedBlank, []byte("package main\n\nimport _ \"unsafe\"\n\n//go:linkname nanotime runtime.nanotime\n\nfunc nanotime() int64\n\nfunc main() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	eLinkedBlank := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	if _, err := eLinkedBlank.RunFiles(context.Background(), []string{linkedBlank}, "main"); err != nil {
		t.Fatalf("linknamed bodiless declaration after a blank line: %v", err)
	}

	// different package clauses in the list are rejected
	if err := os.WriteFile(names[1], []byte("package other\n"), 0644); err != nil {
		t.Fatal(err)
	}
	e2 := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	if _, err := e2.RunFiles(context.Background(), names, "main"); err == nil || !strings.Contains(err.Error(), "found packages") {
		t.Fatalf("expected a package-mismatch error, got %v", err)
	}
}

func TestSeqTwoVarEmpty(t *testing.T) {
	e := newEngine(t)
	got := run(t, e, "../testdata/seqtwovar", "Empty")
	if diff := cmp.Diff(runtime.Value("done"), got); diff != "" {
		t.Errorf("mismatch (-want +got):\n%s", diff)
	}
}

type seqPoint struct{ X int }

func TestHostSeqStructElemValues(t *testing.T) {
	e := newEngine(t)
	e.Bind("example.com/lib", map[string]runtime.Value{
		"P": &runtime.TypeDef{Name: "lib.P", Kind: runtime.KindStruct, HostNew: func() any { return &seqPoint{} }},
		"Total": &runtime.GoValue{V: func(x any) string {
			s, ok := x.(func(func(seqPoint) bool))
			if !ok {
				return "not a seq"
			}
			total := 0
			s(func(p seqPoint) bool { total += p.X; return true })
			return fmt.Sprint(total)
		}},
	})
	got := run(t, e, "../testdata/hostseqstruct", "Total")
	if diff := cmp.Diff(runtime.Value("3"), got); diff != "" {
		t.Errorf("mismatch (-want +got):\n%s", diff)
	}
}

func writeOsEntryTaskfile(t *testing.T, root string) string {
	t.Helper()
	return writeTaskfile(t, root, `package main
import "os"

func Inspect(p string) string {
	info, err := os.Lstat(p)
	if err != nil || info.Mode()&os.ModeSymlink == 0 { return "not a link" }
	return Read(p)
}
func Read(p string) string {
	v, err := os.Readlink(p)
	if err != nil { return err.Error() }
	return v
}
func Load(p string) bool { _, err := os.ReadFile(p); return err == nil }
func Move(a, b string) bool { return os.Rename(a,b) == nil }
func Delete(p string) bool { return os.Remove(p) == nil }
func DeleteAll(p string) bool { return os.RemoveAll(p) == nil }
func Write(p string) error { return os.WriteFile(p, []byte("x"), 0644) }
`)
}

func TestAllowedRootsLinkEntries(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	target := filepath.Join(outside, "missing")
	testSymlink(t, target, filepath.Join(root, "link"))
	testSymlink(t, outside, filepath.Join(root, "out"))
	inbound := filepath.Join(outside, "in")
	testSymlink(t, root, inbound)
	fname := writeOsEntryTaskfile(t, root)
	e := minigo.NewEngine(root, testAssets, minigo.WithAllowedRoots(root))
	deny := func(fn string, args ...runtime.Value) {
		t.Helper()
		if _, err := e.RunFile(context.Background(), fname, fn, args...); err == nil || !strings.Contains(err.Error(), "outside the allowed roots") {
			t.Fatalf("%s%v: expected policy rejection, got %v", fn, args, err)
		}
	}
	deny("Write", "link")
	deny("Inspect", inbound)
	deny("Read", inbound)
	deny("DeleteAll", inbound)
	deny("Move", inbound, "new")
	deny("Move", "link", inbound)
	deny("Delete", inbound)
	deny("DeleteAll", inbound+"/")
	deny("DeleteAll", "out/")
	deny("Inspect", "out/.")
	deny("Inspect", "out/..")
	deny("Delete", "out/in")
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("outside target: %v", err)
	}
	if got, err := e.RunFile(context.Background(), fname, "Inspect", "link"); err != nil || got != target {
		t.Fatalf("Inspect: got %v, %v", got, err)
	}
	for _, tc := range []struct {
		fn   string
		args []runtime.Value
	}{
		{"Move", []runtime.Value{"link", "moved"}},
		{"Delete", []runtime.Value{"moved"}},
		{"DeleteAll", []runtime.Value{"out"}},
	} {
		if got, err := e.RunFile(context.Background(), fname, tc.fn, tc.args...); err != nil || got != true {
			t.Fatalf("%s: %v, %v", tc.fn, got, err)
		}
	}
	for _, name := range []string{"link", "moved", "out"} {
		if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Errorf("%s still present: %v", name, err)
		}
	}
	if _, err := os.Readlink(inbound); err != nil {
		t.Fatal(err)
	}
}

func TestAllowedRootsMissingRootEntries(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "src")
	dst := filepath.Join(base, "dst")
	mustMkdirAll(t, src)
	fname := writeOsEntryTaskfile(t, src)
	e := minigo.NewEngine(src, testAssets, minigo.WithAllowedRoots(src, dst))
	if got, err := e.RunFile(context.Background(), fname, "DeleteAll", dst); err != nil || got != true {
		t.Fatalf("DeleteAll missing root: %v, %v", got, err)
	}
	if got, err := e.RunFile(context.Background(), fname, "Move", src, dst); err != nil || got != true {
		t.Fatalf("Move to missing root: %v, %v", got, err)
	}
}

func TestAllowedRootsRemainFixedAfterRename(t *testing.T) {
	src, outside := t.TempDir(), t.TempDir()
	dst := filepath.Join(t.TempDir(), "pending")
	mustWriteFile(t, filepath.Join(outside, "existing"), "outside")
	testSymlink(t, outside, filepath.Join(src, "link"))
	fname := writeOsEntryTaskfile(t, src)
	e := minigo.NewEngine(src, testAssets, minigo.WithAllowedRoots(src, dst))
	if got, err := e.RunFile(context.Background(), fname, "Move", "link", dst); err != nil || got != true {
		t.Fatalf("Move: %v, %v", got, err)
	}
	for _, dir := range []string{dst, outside} {
		if _, err := e.RunFile(context.Background(), fname, "Load", filepath.Join(dir, "existing")); err == nil || !strings.Contains(err.Error(), "outside the allowed roots") {
			t.Errorf("Load from %q: expected policy rejection, got %v", dir, err)
		}
		path := filepath.Join(dir, "new")
		if _, err := e.RunFile(context.Background(), fname, "Write", path); err == nil || !strings.Contains(err.Error(), "outside the allowed roots") {
			t.Errorf("Write(%q): expected policy rejection, got %v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "new")); !os.IsNotExist(err) {
		t.Fatalf("unexpected outside file: %v", err)
	}
}

func TestAllowedRootsMissingDotSegments(t *testing.T) {
	src, base := t.TempDir(), t.TempDir()
	fname := writeOsEntryTaskfile(t, src)
	for _, suffix := range []string{spelledPath("output", "."), spelledPath("nested", ".", "output")} {
		t.Run(suffix, func(t *testing.T) {
			root := spelledPath(base, suffix)
			e := minigo.NewEngine(src, testAssets, minigo.WithAllowedRoots(src, root))
			dir := filepath.Clean(root)
			mustMkdirAll(t, dir)
			path := filepath.Join(dir, "result.txt")
			mustWriteFile(t, path, "ok")
			if got, err := e.RunFile(context.Background(), fname, "Load", path); err != nil || got != true {
				t.Fatalf("Load under %q: %v, %v", root, got, err)
			}
			if _, err := e.RunFile(context.Background(), fname, "Write", filepath.Join(base, "other")); err == nil || !strings.Contains(err.Error(), "outside the allowed roots") {
				t.Fatalf("expected sibling rejection, got %v", err)
			}
		})
	}
}

func TestAllowedRootsRejectFileDotRoot(t *testing.T) {
	src, base := t.TempDir(), t.TempDir()
	victim := filepath.Join(base, "file")
	mustWriteFile(t, victim, "outside")
	fname := writeOsEntryTaskfile(t, src)
	e := minigo.NewEngine(src, testAssets, minigo.WithAllowedRoots(src, spelledPath(victim, ".")))
	if _, err := e.RunFile(context.Background(), fname, "Load", victim); err == nil || !strings.Contains(err.Error(), "outside the allowed roots") {
		t.Fatalf("expected file root rejection, got %v", err)
	}
}

// TestShadowedByteRuneConstraint: byte and rune stand for uint8 and int32
// in a constraint only while they are the predeclared names.
func TestShadowedByteRuneConstraint(t *testing.T) {
	e := newEngine(t)
	for _, c := range []struct{ fn, msg string }{
		{"ByteBad", "type argument byte does not satisfy constraint uint8"},
		{"RuneBad", "type argument int32 does not satisfy constraint ~rune"},
	} {
		_, err := e.Run(context.Background(), "../testdata/constraintshadow", c.fn)
		if err == nil || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%s: expected %q trap, got %v", c.fn, c.msg, err)
		}
	}
}
