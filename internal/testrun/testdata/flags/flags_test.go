package flags

import (
	"errors"
	"flag"
	"testing"
	"time"
)

var level = flag.Int("level", 7, "test level")
var label string

func init() {
	flag.StringVar(&label, "label", "default", "test label")
	flag.Parse()
}

func TestFlagDefaults(t *testing.T) {
	if *level != 7 {
		t.Errorf("level = %d, want 7", *level)
	}
	if label != "default" {
		t.Errorf("label = %q, want default", label)
	}
	if !flag.Parsed() {
		t.Error("flag.Parsed() = false after init's Parse")
	}
}

func TestShort(t *testing.T) {
	if testing.Short() {
		t.Skip("skipped in -short mode")
	}
	t.Log("ran long")
}

func TestDeadline(t *testing.T) {
	d, ok := t.Deadline()
	if ok {
		t.Error("Deadline() ok = true without -timeout")
	}
	if !d.IsZero() {
		t.Error("Deadline() returned a non-zero time without -timeout")
	}
}

func TestFlagSetTypes(t *testing.T) {
	if err := flag.Set("level", "8"); err != nil {
		t.Fatalf("flag.Set(level, 8): %v", err)
	}
	if *level != 8 {
		t.Errorf("level = %d after Set, want 8", *level)
	}
	if err := flag.Set("level", "not-an-int"); err == nil {
		t.Error("flag.Set(level, not-an-int) succeeded")
	}
	if *level != 0 { // like go, a value that does not parse stores zero
		t.Errorf("level = %d after a failed Set, want 0", *level)
	}
	lf := flag.Lookup("level")
	if lf == nil {
		t.Fatal("flag.Lookup(level) = nil")
	}
	if lf.Name != "level" || lf.Usage != "test level" || lf.DefValue != "7" {
		t.Errorf("flag.Lookup(level) metadata = %q %q %q", lf.Name, lf.Usage, lf.DefValue)
	}
	if got := lf.Value.String(); got != "0" {
		t.Errorf("flag.Lookup(level).Value.String() = %q, want 0", got)
	}
}

type smallFlag int

func (v *smallFlag) String() string { return "small" }
func (v *smallFlag) Set(s string) error {
	if s == "bad" {
		return errors.New("bad value")
	}
	*v = 1
	return nil
}

func TestCustomFlagSetError(t *testing.T) {
	var v smallFlag
	flag.Var(&v, "small", "small value")
	if err := flag.Set("small", "bad"); err == nil {
		t.Fatal("flag.Set did not return the custom error")
	} else if err.Error() != "bad value" {
		t.Fatalf("flag.Set error = %q, want bad value", err.Error())
	}
	if err := flag.Set("small", "ok"); err != nil {
		t.Fatalf("flag.Set ok: %v", err)
	}
	if v != 1 {
		t.Fatalf("v = %d, want 1", v)
	}
}

type yesFlag bool

func (v *yesFlag) String() string { return "yes" }
func (v *yesFlag) Set(s string) error {
	*v = s == "true" || s == "1"
	return nil
}
func (v *yesFlag) IsBoolFlag() bool { return true }

func TestNewFlagSet(t *testing.T) {
	fs := flag.NewFlagSet("case", flag.ContinueOnError)
	name := fs.String("name", "default", "name value")
	count := fs.Int("count", 1, "count value")
	verbose := fs.Bool("verbose", false, "verbose value")
	timeout := fs.Duration("timeout", time.Second, "timeout value")
	var small smallFlag
	fs.Var(&small, "small", "small value")

	if timeout.Seconds() != 1 {
		t.Fatalf("default timeout Seconds = %v, want 1", timeout.Seconds())
	}
	err := fs.Parse([]string{"-name", "bob", "-count=3", "-verbose", "-timeout=2s", "-small", "ok", "rest", "-x"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if *name != "bob" || *count != 3 || !*verbose || small != 1 {
		t.Fatalf("parsed values = %q, %d, %v, %d", *name, *count, *verbose, small)
	}
	if !fs.Parsed() {
		t.Error("Parsed() = false")
	}
	if fs.NArg() != 2 || fs.Arg(0) != "rest" || fs.Arg(1) != "-x" {
		t.Fatalf("positional args = %d %q %q", fs.NArg(), fs.Arg(0), fs.Arg(1))
	}
	if timeout.Seconds() != 2 {
		t.Fatalf("timeout Seconds = %v, want 2", timeout.Seconds())
	}
	if fs.NFlag() != 5 {
		t.Fatalf("NFlag = %d, want 5", fs.NFlag())
	}
	if fs.Lookup("name") == nil || fs.Lookup("missing") != nil {
		t.Error("Lookup did not distinguish defined and missing flags")
	}
	f := fs.Lookup("name")
	if f.Name != "name" || f.Usage != "name value" || f.DefValue != "default" {
		t.Errorf("Lookup(name) metadata = %q %q %q", f.Name, f.Usage, f.DefValue)
	}
	if got := f.Value.String(); got != "bob" {
		t.Errorf("Lookup(name).Value.String() = %q, want bob", got)
	}
	if err := f.Value.Set("carol"); err != nil {
		t.Fatalf("Lookup(name).Value.Set: %v", err)
	}
	if *name != "carol" {
		t.Fatalf("name after Lookup Value.Set = %q, want carol", *name)
	}
	smallMeta := fs.Lookup("small")
	if smallMeta.DefValue != "small" || smallMeta.Value.String() != "small" {
		t.Errorf("Lookup(small) custom value metadata = %q %q", smallMeta.DefValue, smallMeta.Value.String())
	}
	if err := fs.Set("name", "ann"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if *name != "ann" {
		t.Fatalf("name after Set = %q", *name)
	}
	if fs.NFlag() != 5 {
		t.Fatalf("NFlag after setting the same flag = %d, want 5", fs.NFlag())
	}
	if err := fs.Parse([]string{"-missing", "tail"}); err == nil {
		t.Fatal("Parse accepted an undefined flag")
	}
	if fs.NArg() != 1 || fs.Arg(0) != "tail" {
		t.Fatalf("args after failed Parse = %d %q", fs.NArg(), fs.Arg(0))
	}

	fs2 := flag.NewFlagSet("bool", flag.ContinueOnError)
	var yes yesFlag
	fs2.Var(&yes, "yes", "yes value")
	if err := fs2.Parse([]string{"-yes", "input"}); err != nil {
		t.Fatalf("bool Var Parse: %v", err)
	}
	if !bool(yes) || fs2.NArg() != 1 || fs2.Arg(0) != "input" {
		t.Fatalf("bool Var parse = %v, args %d %q", bool(yes), fs2.NArg(), fs2.Arg(0))
	}
}

type serveOptions struct {
	flags *flag.FlagSet
	port  int
}

func (o *serveOptions) register(fs *flag.FlagSet) {
	fs.IntVar(&o.port, "port", 80, "port to listen on")
	o.flags = fs
}

// TestFlagSetParameter passes a *flag.FlagSet to a function and keeps it
// in a field.
func TestFlagSetParameter(t *testing.T) {
	var o serveOptions
	o.register(flag.NewFlagSet("serve", flag.ContinueOnError))
	if err := o.flags.Parse([]string{"-port", "8080", "rest"}); err != nil {
		t.Fatal(err)
	}
	if o.port != 8080 || o.flags.Arg(0) != "rest" {
		t.Errorf("port = %d, arg = %q", o.port, o.flags.Arg(0))
	}
	o.flags.Visit(func(f *flag.Flag) {
		if f.Name != "port" {
			t.Errorf("visited %q", f.Name)
		}
	})
	if flag.CommandLine.Lookup("port") != nil {
		t.Error("port is registered on flag.CommandLine")
	}
}
