package stdlib

import (
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

func TestJSONScanners(t *testing.T) {
	type fn = func(runtime.VMCaller, []runtime.Value) (runtime.Value, error)
	for _, tc := range []struct {
		name string
		fn   fn
		in   string
		want int64
	}{
		{"space", jsonConsumeWhitespace, "", 0},
		{"space", jsonConsumeWhitespace, " \t\r\n1 ", 4},
		{"space", jsonConsumeWhitespace, "\v ", 0},
		{"string", jsonConsumeSimpleString, "", 0},
		{"string", jsonConsumeSimpleString, `"`, 0},
		{"string", jsonConsumeSimpleString, `""`, 2},
		{"string", jsonConsumeSimpleString, `"ab c",1`, 6},
		{"string", jsonConsumeSimpleString, "\"\x7f\"", 3},
		{"string", jsonConsumeSimpleString, "\"\x1f\"", 0},
		{"string", jsonConsumeSimpleString, `"ab`, 0},
		{"string", jsonConsumeSimpleString, `"a\n"`, 0},
		{"string", jsonConsumeSimpleString, `"<"`, 0},
		{"string", jsonConsumeSimpleString, `">"`, 0},
		{"string", jsonConsumeSimpleString, `"&"`, 0},
		{"string", jsonConsumeSimpleString, `"日"`, 0},
		{"string", jsonConsumeSimpleString, `1`, 0},
	} {
		elems := make([]runtime.Value, len(tc.in))
		for i := range elems {
			elems[i] = int64(tc.in[i])
		}
		for backing, s := range map[string]*runtime.Slice{
			"bytes": runtime.NewByteSlice([]byte(tc.in), nil),
			"elems": runtime.NewSlice(elems, nil),
		} {
			got, err := tc.fn(nil, []runtime.Value{s})
			if err != nil || got != tc.want {
				t.Errorf("%s(%q) over %s = %v, %v; want %d", tc.name, tc.in, backing, got, err, tc.want)
			}
		}
	}
}

// The decoder passes its whole unread input to each scan.
func TestJSONScannersReadInPlace(t *testing.T) {
	elems := make([]runtime.Value, 1<<10)
	for i := range elems {
		elems[i] = int64('"')
	}
	args := []runtime.Value{runtime.NewSlice(elems, nil)}
	for name, fn := range map[string]func(runtime.VMCaller, []runtime.Value) (runtime.Value, error){
		"ConsumeWhitespace":   jsonConsumeWhitespace,
		"ConsumeSimpleString": jsonConsumeSimpleString,
	} {
		allocs := testing.AllocsPerRun(10, func() {
			if _, err := fn(nil, args); err != nil {
				t.Fatal(err)
			}
		})
		if allocs != 0 {
			t.Errorf("%s copies its input: %v allocations", name, allocs)
		}
	}
}
