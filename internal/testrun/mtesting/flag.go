package mtesting

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/podhmo/minigo/internal/hostbridge"
	"github.com/podhmo/minigo/internal/runtime"
	"github.com/podhmo/minigo/internal/stdlib"
)

// FlagSymbols returns the bind map the runner installs as "flag" so
// test files importing flag compile: the scalar constructors and *Var
// forms, Var/Parse/Args/Lookup/Set and friends.
//
// The package-level Parse remains a no-op: minigo test's own -run and
// friends never reach the script's flag set. NewFlagSet instances parse
// the argument slice handed to them, and PrintDefaults emits through the
// suite's report sink.
func FlagSymbols(s *Suite) map[string]runtime.Value {
	fs := &flagState{defs: map[string]*flagDef{}, actual: map[string]bool{}, suite: s}
	symbols := map[string]runtime.Value{
		"NewFlagSet": flagFn("flag.NewFlagSet", func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			return newFlagSetValue(flagName(args), flagSetMode(args), s), nil
		}),
		"ContinueOnError": int64(0),
		"ExitOnError":     int64(1),
		"PanicOnError":    int64(2),
		"Var":             flagFn("flag.Var", fs.varFlag),
		"Parse":           flagFn("flag.Parse", fs.parse),
		"Parsed":          flagFn("flag.Parsed", fs.parsedFlag),
		"Args":            flagFn("flag.Args", fs.args),
		"Arg":             flagFn("flag.Arg", fs.arg),
		"NArg":            flagFn("flag.NArg", fs.narg),
		"NFlag":           flagFn("flag.NFlag", fs.nflag),
		"Lookup":          flagFn("flag.Lookup", fs.lookup),
		"Set":             flagFn("flag.Set", fs.set),
		"PrintDefaults":   flagFn("flag.PrintDefaults", fs.printDefaults),
	}
	for _, m := range scalarFlagMembers(fs) {
		symbols[m.name] = flagFn("flag."+m.name, m.fn)
	}
	return symbols
}

// flagFn adapts a raw-args flag builtin.
func flagFn(name string, f func(runtime.VMCaller, []runtime.Value) (runtime.Value, error)) *runtime.BuiltinFunc {
	return &runtime.BuiltinFunc{Name: name, Fn: f}
}

// flagDef is one registered flag; value is the *runtime.Cell flag.X
// handed out, or the script's flag.Value for Var.
type flagDef struct {
	name     string
	usage    string
	defValue string
	value    runtime.Value // *runtime.Cell or the flag.Value impl
	vx       flagValue     // Var's script impl + caller
	parse    func(string) (runtime.Value, error)
	boolFlag bool
}

// flagValue is a script flag.Value captured with its VMCaller so Set
// can call back into the script's Set method.
type flagValue struct {
	vc runtime.VMCaller
	v  runtime.Value
}

type flagState struct {
	defs   map[string]*flagDef
	order  []*flagDef
	parsed bool
	rest   []string
	actual map[string]bool
	suite  *Suite
}

func (fs *flagState) register(name, usage string, v runtime.Value) {
	d := &flagDef{name: name, usage: usage, value: v}
	fs.defs[name] = d
	fs.order = append(fs.order, d)
}

func flagUsage(args []runtime.Value, i int) string {
	if i < len(args) {
		return stdlib.Str(args[i])
	}
	return ""
}

func flagName(args []runtime.Value) string {
	if len(args) == 0 {
		return ""
	}
	return stdlib.Str(args[0])
}

// scalarArg converts a flag default argument into its stored value.
type scalarArg func(runtime.Value) runtime.Value

// flagScalar builds a flag.* scalar constructor —
// flag.String("n", "d", "u") -> *Cell{Elem: d}.
func (fs *flagState) flagScalar(as scalarArg, zero runtime.Value, parse func(string) (runtime.Value, error)) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		def := zero
		if len(args) > 1 {
			def = as(args[1])
		}
		c := &runtime.Cell{Elem: def}
		name := flagName(args)
		fs.register(name, flagUsage(args, 2), c)
		fs.defs[name].defValue = flagValueString(c)
		fs.defs[name].parse = parse
		_, fs.defs[name].boolFlag = zero.(bool)
		return c, nil
	}
}

// scalarVar builds a flag.*Var constructor — args[0] is the &target
// (a *runtime.Cell); SetRef writes the default (args[2]) through it.
func (fs *flagState) scalarVar(as scalarArg, zero runtime.Value, parse func(string) (runtime.Value, error)) func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
	return func(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		def := zero
		if len(args) > 2 {
			def = as(args[2])
		}
		v, err := fs.setDefault(args, def)
		if err == nil {
			if d := fs.defs[flagName(args[1:])]; d != nil {
				d.parse = parse
				_, d.boolFlag = zero.(bool)
			}
		}
		return v, err
	}
}

func (fs *flagState) setDefault(args []runtime.Value, def runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || !runtime.SetRef(args[0], def) {
		return nil, fmt.Errorf("flag: first argument must be a pointer")
	}
	name := flagName(args[1:])
	fs.register(name, flagUsage(args[1:], 2), args[0])
	fs.defs[name].defValue = flagValueString(args[0])
	return runtime.NIL, nil
}

// Parse is a no-op: minigo test's flags never enter the script's flag
// set and -- script args are not wired in v1.
func (fs *flagState) parse(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
	fs.parsed = true
	return runtime.NIL, nil
}

// parsedFlag reports whether Parse was called.
func (fs *flagState) parsedFlag(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
	return fs.parsed, nil
}

func (fs *flagState) args(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
	return stdlib.StrsSlice(append([]string(nil), fs.rest...)), nil
}

func (fs *flagState) arg(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) == 0 {
		return "", nil
	}
	i := int(intArg(args[0]))
	if i < 0 || i >= len(fs.rest) {
		return "", nil
	}
	return fs.rest[i], nil
}

func (fs *flagState) narg(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
	return int64(len(fs.rest)), nil
}

func (fs *flagState) nflag(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
	return int64(len(fs.actual)), nil
}

// Set assigns a flag by name: Var entries call the script impl's Set;
// scalar cells store the value directly.
func (fs *flagState) set(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("flag.Set: got %d argument(s), want 2", len(args))
	}
	d, ok := fs.defs[stdlib.Str(args[0])]
	if !ok {
		return stdlib.ErrVal(fmt.Errorf("flag.Set: no such flag %q", stdlib.Str(args[0]))), nil
	}
	if err := fs.assign(vc, d, stdlib.Str(args[1])); err != nil {
		return stdlib.ErrVal(err), nil
	}
	return runtime.NIL, nil
}

func parseStringFlag(s string) (runtime.Value, error) { return s, nil }

func parseBoolFlag(s string) (runtime.Value, error) {
	v, err := strconv.ParseBool(s)
	if err != nil {
		return nil, err
	}
	return v, nil
}

func parseIntFlag(s string) (runtime.Value, error) {
	v, err := strconv.ParseInt(s, 0, 64)
	if err != nil {
		return nil, err
	}
	return v, nil
}

func parseUintFlag(s string) (runtime.Value, error) {
	v, err := strconv.ParseUint(s, 0, 64)
	if err != nil {
		return nil, err
	}
	return int64(v), nil
}

func parseFloatFlag(s string) (runtime.Value, error) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil, err
	}
	return v, nil
}

func parseDurationFlag(s string) (runtime.Value, error) {
	v, err := time.ParseDuration(s)
	if err != nil {
		return nil, err
	}
	return v, nil
}

func intArg(v runtime.Value) int64 {
	switch x := hostbridge.GoNative(v).(type) {
	case time.Duration:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	}
	return 0
}

func floatArg(v runtime.Value) float64 {
	switch x := hostbridge.GoNative(v).(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	}
	return 0
}

// flagSetMode reads NewFlagSet's ErrorHandling argument. The bound
// constants are plain ints; unknown values behave like ContinueOnError
// because exiting the host process is never acceptable in a test runner.
func flagSetMode(args []runtime.Value) int64 {
	if len(args) < 2 {
		return 0
	}
	if n, ok := runtime.Unwrap(args[1]).(int64); ok {
		return n
	}
	return 0
}

type flagMember struct {
	name string
	fn   func(runtime.VMCaller, []runtime.Value) (runtime.Value, error)
}

// scalarFlagMembers is the registration surface shared by the
// package-level flag set and every NewFlagSet instance.
func scalarFlagMembers(fs *flagState) []flagMember {
	str := func(v runtime.Value) runtime.Value { return stdlib.Str(v) }
	boolArg := func(v runtime.Value) runtime.Value {
		b, _ := hostbridge.GoNative(v).(bool)
		return b
	}
	int64Arg := func(v runtime.Value) runtime.Value { return intArg(v) }
	float64Arg := func(v runtime.Value) runtime.Value { return floatArg(v) }
	dur := func(v runtime.Value) runtime.Value { return time.Duration(intArg(v)) }
	return []flagMember{
		{"Bool", fs.flagScalar(boolArg, false, parseBoolFlag)},
		{"BoolVar", fs.scalarVar(boolArg, false, parseBoolFlag)},
		{"Duration", fs.flagScalar(dur, int64(0), parseDurationFlag)},
		{"DurationVar", fs.scalarVar(dur, int64(0), parseDurationFlag)},
		{"Float64", fs.flagScalar(float64Arg, float64(0), parseFloatFlag)},
		{"Float64Var", fs.scalarVar(float64Arg, float64(0), parseFloatFlag)},
		{"Int", fs.flagScalar(int64Arg, int64(0), parseIntFlag)},
		{"IntVar", fs.scalarVar(int64Arg, int64(0), parseIntFlag)},
		{"Int64", fs.flagScalar(int64Arg, int64(0), parseIntFlag)},
		{"Int64Var", fs.scalarVar(int64Arg, int64(0), parseIntFlag)},
		{"String", fs.flagScalar(str, "", parseStringFlag)},
		{"StringVar", fs.scalarVar(str, "", parseStringFlag)},
		{"Uint", fs.flagScalar(int64Arg, int64(0), parseUintFlag)},
		{"UintVar", fs.scalarVar(int64Arg, int64(0), parseUintFlag)},
		{"Uint64", fs.flagScalar(int64Arg, int64(0), parseUintFlag)},
		{"Uint64Var", fs.scalarVar(int64Arg, int64(0), parseUintFlag)},
	}
}

// newFlagSetValue builds the script-visible FlagSet facade. It is a
// struct whose function-valued fields are the methods; using script
// builtins instead of reflect methods keeps the VMCaller available for
// script flag.Value implementations and makes the scalar constructors
// return script cells, so `*p` reads like a Go pointer result.
func newFlagSetValue(_ string, mode int64, suite *Suite) runtime.Value {
	fs := &flagState{defs: map[string]*flagDef{}, actual: map[string]bool{}, suite: suite}
	members := append(scalarFlagMembers(fs),
		flagMember{"Var", fs.varFlag},
		flagMember{"Parse", func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("flag.(*FlagSet).Parse: got %d argument(s), want 1", len(args))
			}
			err := fs.parseArgs(vc, stringsArgs(args[0]))
			if err == nil {
				return runtime.NIL, nil
			}
			if mode == 2 { // PanicOnError
				panic(&runtime.Panic{Value: stdlib.ErrVal(err)})
			}
			// ExitOnError cannot exit the host test process; report the
			// parse error like ContinueOnError instead.
			return stdlib.ErrVal(err), nil
		}},
		flagMember{"Parsed", fs.parsedFlag},
		flagMember{"Args", fs.args},
		flagMember{"Arg", fs.arg},
		flagMember{"NArg", fs.narg},
		flagMember{"NFlag", fs.nflag},
		flagMember{"Lookup", fs.lookup},
		flagMember{"Set", fs.set},
		flagMember{"PrintDefaults", fs.printDefaults},
	)
	fields := make([]string, len(members))
	vals := make([]runtime.Value, len(members))
	for i, m := range members {
		fields[i] = m.name
		vals[i] = flagFn("flag.(*FlagSet)."+m.name, m.fn)
	}
	return &runtime.Struct{Def: &runtime.TypeDef{Name: "flag.FlagSet", Kind: runtime.KindStruct, Fields: fields}, Fields: vals}
}

func stringsArgs(v runtime.Value) []string {
	s, ok := stdlib.SliceOf(v)
	if !ok {
		return nil
	}
	out := make([]string, len(s.Elems()))
	for i, e := range s.Elems() {
		out[i] = stdlib.Str(e)
	}
	return out
}

// parseArgs consumes leading flags from args and leaves the positional
// remainder in fs.rest. It implements the standard flag package's flag
// forms: -x, --x, -x=v, --x=v, and -x v for non-bool flags.
func (fs *flagState) parseArgs(vc runtime.VMCaller, args []string) error {
	fs.parsed = true
	rest := append([]string(nil), args...)
	fail := func(err error) error {
		fs.rest = append([]string(nil), rest...)
		return err
	}
	for len(rest) > 0 {
		s := rest[0]
		if s == "--" {
			rest = rest[1:]
			break
		}
		if len(s) < 2 || s[0] != '-' || s == "-" {
			break
		}
		rest = rest[1:]
		numMinuses := 1
		if s[1] == '-' {
			numMinuses++
		}
		nameval := s[numMinuses:]
		if nameval == "" || nameval[0] == '-' || nameval[0] == '=' {
			return fail(fmt.Errorf("bad flag syntax: %s", s))
		}
		name, value, hasValue := nameval, "", false
		if i := strings.IndexByte(nameval, '='); i >= 0 {
			name, value, hasValue = nameval[:i], nameval[i+1:], true
		}
		d, ok := fs.defs[name]
		if !ok {
			return fail(fmt.Errorf("flag provided but not defined: -%s", name))
		}
		if !hasValue {
			if d.boolFlag {
				value = "true"
			} else {
				if len(rest) < 1 {
					return fail(fmt.Errorf("flag needs an argument: -%s", name))
				}
				value = rest[0]
				rest = rest[1:]
			}
		}
		if err := fs.assign(vc, d, value); err != nil {
			return fail(fmt.Errorf("invalid value %q for flag -%s: %w", value, name, err))
		}
	}
	fs.rest = rest
	return nil
}

// assign stores one textual flag value. Var entries call the script
// implementation's Set method through the captured caller; scalar cells
// parse and store directly.
func (fs *flagState) assign(vc runtime.VMCaller, d *flagDef, raw string) error {
	if d.vx.v != nil {
		callvc := vc
		if callvc == nil {
			callvc = d.vx.vc
		}
		m, ok := callvc.Member(d.vx.v, "Set")
		if !ok {
			return fmt.Errorf("flag %q value has no Set method", d.name)
		}
		ret, err := callvc.Call(m, []runtime.Value{raw})
		if err != nil {
			return err
		}
		if ret != nil && !runtime.IsNilIface(runtime.Unwrap(ret)) {
			if err := hostbridge.HostErrOf(callvc, ret); err != nil {
				return err
			}
			return fmt.Errorf("%v", runtime.Unwrap(ret))
		}
		fs.actual[d.name] = true
		return nil
	}
	v := runtime.Value(raw)
	if d.parse != nil {
		parsed, err := d.parse(raw)
		if err != nil {
			return err
		}
		v = parsed
	}
	if !runtime.SetRef(d.value, v) {
		return fmt.Errorf("cannot store into flag %q", d.name)
	}
	fs.actual[d.name] = true
	return nil
}

// flagValueString renders a scalar flag cell like the standard flag
// package's Value.String method.
func flagValueString(v runtime.Value) string {
	return fmt.Sprint(hostbridge.GoNative(v))
}

// Var registers a script flag.Value: name -> the impl, kept with its
// VMCaller so flag.Set can call back into it.
func (fs *flagState) varFlag(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 3 {
		return nil, fmt.Errorf("flag.Var: got %d argument(s), want 3", len(args))
	}
	d := &flagDef{name: stdlib.Str(args[1]), usage: flagUsage(args, 2), value: args[0],
		vx: flagValue{vc: vc, v: args[0]}}
	if m, ok := vc.Member(args[0], "String"); ok {
		if ret, err := vc.Call(m, nil); err == nil {
			d.defValue = stdlib.Str(ret)
		}
	}
	if m, ok := vc.Member(args[0], "IsBoolFlag"); ok {
		if ret, err := vc.Call(m, nil); err == nil {
			d.boolFlag, _ = runtime.Unwrap(ret).(bool)
		}
	}
	fs.defs[d.name] = d
	fs.order = append(fs.order, d)
	return runtime.NIL, nil
}

// lookupFacade builds the *flag.Flag descriptor returned by Lookup. The
// facade is allocated lazily because most flags are never inspected.
func (fs *flagState) lookupFacade(d *flagDef) runtime.Value {
	value := d.value
	if d.vx.v == nil {
		value = fs.scalarValueFacade(d)
	}
	return &runtime.Struct{
		Def:    &runtime.TypeDef{Name: "flag.Flag", Kind: runtime.KindStruct, Fields: []string{"Name", "Usage", "Value", "DefValue"}},
		Fields: []runtime.Value{d.name, d.usage, value, d.defValue},
	}
}

// scalarValueFacade adapts a scalar flag's storage cell to the flag.Value
// surface. Set shares the same assignment path as flag.Set so parsing and
// the actual-set bookkeeping stay identical.
func (fs *flagState) scalarValueFacade(d *flagDef) runtime.Value {
	stringFn := flagFn("flag.Value.String", func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		return flagValueString(d.value), nil
	})
	setFn := flagFn("flag.Value.Set", func(vc runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("flag.Value.Set: got %d argument(s), want 1", len(args))
		}
		if err := fs.assign(vc, d, stdlib.Str(args[0])); err != nil {
			return stdlib.ErrVal(err), nil
		}
		return runtime.NIL, nil
	})
	return &runtime.Struct{
		Def:    &runtime.TypeDef{Name: "flag.Value", Kind: runtime.KindStruct, Fields: []string{"String", "Set"}},
		Fields: []runtime.Value{stringFn, setFn},
	}
}

// Lookup returns a facade of the standard library's *flag.Flag descriptor.
func (fs *flagState) lookup(_ runtime.VMCaller, args []runtime.Value) (runtime.Value, error) {
	if len(args) == 0 {
		return runtime.NIL, nil
	}
	d, ok := fs.defs[stdlib.Str(args[0])]
	if !ok {
		return runtime.NIL, nil
	}
	return fs.lookupFacade(d), nil
}

func (fs *flagState) printDefaults(_ runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
	if fs.suite == nil || fs.suite.Emit == nil {
		return runtime.NIL, nil
	}
	for _, d := range fs.order {
		fs.suite.Emit(fmt.Sprintf("  -%s\n    \t%s", d.name, d.usage))
	}
	return runtime.NIL, nil
}
