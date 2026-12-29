package vm

import (
	"testing"

	"github.com/podhmo/minigo/internal/runtime"
)

var builtinCallSink runtime.Value

func benchmarkBuiltinCall(b *testing.B, target *runtime.BuiltinFunc, args ...runtime.Value) {
	b.Helper()
	v := &VM{}
	root := &runtime.BuiltinFunc{Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		start := len(v.vals)
		v.vals = append(v.vals, args...)
		callArgs := v.vals[start:]
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			r, err := v.callBuiltin(target, callArgs)
			if err != nil {
				b.Fatal(err)
			}
			builtinCallSink = r
		}
		b.StopTimer()
		v.vals = v.vals[:start]
		return nil, nil
	}}
	if _, err := v.Call(root, nil); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkBuiltinCallOverhead(b *testing.B) {
	work := func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		return runtime.NIL, nil
	}
	b.Run("simple", func(b *testing.B) {
		benchmarkBuiltinCall(b, &runtime.BuiltinFunc{Name: "simple", Leaf: true, Fn: work}, "x")
	})
	b.Run("callback-capable", func(b *testing.B) {
		benchmarkBuiltinCall(b, &runtime.BuiltinFunc{Name: "callback", SyncCallbacks: true, Fn: work}, "x")
	})
}

func TestLeafBuiltinReadsArenaArgsInPlace(t *testing.T) {
	v := &VM{}
	leaf := &runtime.BuiltinFunc{Leaf: true, Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		return runtime.NIL, nil
	}}
	plain := &runtime.BuiltinFunc{Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		return runtime.NIL, nil
	}}
	root := &runtime.BuiltinFunc{Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		start := len(v.vals)
		v.vals = append(v.vals, "x")
		args := v.vals[start:]
		arena := &v.vals[start]

		var leafArgs []runtime.Value
		leaf.Fn = func(_ runtime.VMCaller, got []runtime.Value) (runtime.Value, error) {
			leafArgs = got
			return runtime.NIL, nil
		}
		if _, err := v.callBuiltin(leaf, args); err != nil {
			return nil, err
		}
		if &leafArgs[0] != arena {
			t.Error("leaf builtin did not read the arena-backed args in place")
		}

		var plainArgs []runtime.Value
		plain.Fn = func(_ runtime.VMCaller, got []runtime.Value) (runtime.Value, error) {
			plainArgs = got
			return runtime.NIL, nil
		}
		if _, err := v.callBuiltin(plain, args); err != nil {
			return nil, err
		}
		if &plainArgs[0] == arena {
			t.Error("non-leaf builtin read the caller's arena window in place")
		}
		v.vals = v.vals[:start]
		return nil, nil
	}}
	if _, err := v.Call(root, nil); err != nil {
		t.Fatal(err)
	}
}

func TestProcessCallerBindingReusedWithinProcess(t *testing.T) {
	v := &VM{}
	var first, second runtime.VMCaller
	capture := &runtime.BuiltinFunc{Fn: func(c runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
		if first == nil {
			first = c
		} else {
			second = c
		}
		return runtime.NIL, nil
	}}
	root := &runtime.BuiltinFunc{Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		if _, err := v.callBuiltin(capture, nil); err != nil {
			return nil, err
		}
		if _, err := v.callBuiltin(capture, nil); err != nil {
			return nil, err
		}
		if first == nil || second == nil {
			t.Fatal("builtin caller was not captured")
		}
		if first != second {
			t.Error("process caller binding was not reused within one process and scope")
		}
		return nil, nil
	}}
	if _, err := v.Call(root, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLeafBuiltinCallerDiesWithProcess(t *testing.T) {
	v := &VM{}
	var saved runtime.VMCaller
	leaf := &runtime.BuiltinFunc{Leaf: true, Fn: func(c runtime.VMCaller, _ []runtime.Value) (runtime.Value, error) {
		saved = c
		return runtime.NIL, nil
	}}
	root := &runtime.BuiltinFunc{Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		return v.callBuiltin(leaf, nil)
	}}
	if _, err := v.Call(root, nil); err != nil {
		t.Fatal(err)
	}
	callback := &runtime.BuiltinFunc{Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		return "called", nil
	}}
	if _, err := saved.Call(callback, nil); !IsProcExit(err) {
		t.Fatalf("expired leaf caller error = %v; want process exit", err)
	}
}

func TestProcessCallerBindingIncludesInitializerScope(t *testing.T) {
	v := &VM{}
	runInit := func(*runtime.Function) error { return nil }
	newPackage := func(name string) *runtime.Package {
		p := &runtime.Package{
			Path: name,
			Name: name,
			PackageInstance: runtime.PackageInstance{
				Globals: runtime.NewEnv(),
			},
		}
		runtime.CompleteIndexing(p)
		return p
	}

	var first, second runtime.VMCaller
	pkgB := newPackage("b")
	pkgB.Bootstrap = func(p *runtime.Package, run func(*runtime.Function) error) error {
		outer := v.initScope.Load()
		v.initScope.Store(runtime.InitCallerFor(p).Scope)
		defer v.initScope.Store(outer)
		second = v.bindProc()
		return nil
	}
	pkgA := newPackage("a")
	pkgA.Bootstrap = func(p *runtime.Package, run func(*runtime.Function) error) error {
		outer := v.initScope.Load()
		v.initScope.Store(runtime.InitCallerFor(p).Scope)
		defer v.initScope.Store(outer)
		first = v.bindProc()
		return runtime.EnsureReadyIn(pkgB, runtime.InitCallerFor(p), runInit)
	}

	root := &runtime.BuiltinFunc{Fn: func(runtime.VMCaller, []runtime.Value) (runtime.Value, error) {
		if err := runtime.EnsureReadyIn(pkgA, runtime.InitCaller{}, runInit); err != nil {
			return nil, err
		}
		return runtime.NIL, nil
	}}
	if _, err := v.Call(root, nil); err != nil {
		t.Fatal(err)
	}
	if first == nil || second == nil {
		t.Fatal("bindProc was not called in both initializer scopes")
	}
	if first == second {
		t.Error("bindProc reused a caller across different initializer scopes")
	}
}
