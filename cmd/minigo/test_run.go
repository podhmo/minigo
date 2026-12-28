package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/testrun"
)

// needValue validates a space-separated flag value position.
func needValue(name string, i, argc int) error {
	if i >= argc {
		return usageErrorf("%s requires a value", name)
	}
	return nil
}

// runTest is `minigo test <dir>`: flag parsing around testrun.Run, mirroring go test.
func runTest(ctx context.Context, args []string) error {
	o := testrun.Options{Out: os.Stdout, Count: 1}
	cpuProfile, memProfile := os.Getenv("MINIGO_CPUPROFILE"), os.Getenv("MINIGO_MEMPROFILE")
	scriptProfile := os.Getenv("MINIGO_SCRIPTPROFILE")
	var denys, srcs, empties, tags []string
	dir := ""
	useCache := true      // off with an explicit -count, as in go test
	changedSince := false // an empty value, as from an unset variable, must not test everything
	for i := 0; i < len(args); i++ {
		a := args[i]
		// "-x=v" spellings; each flag also answers its -test.x form.
		val := func(names ...string) (string, bool) {
			for _, n := range names {
				if strings.HasPrefix(a, n+"=") {
					return strings.SplitN(a, "=", 2)[1], true
				}
			}
			return "", false
		}
		is := func(names ...string) bool { // "-x" spellings
			for _, n := range names {
				if a == n {
					return true
				}
			}
			return false
		}
		// bools answer "-x", "-x=true" and "-x=false".
		isBool := func(dst *bool, names ...string) bool {
			for _, n := range names {
				switch a {
				case n, n + "=true":
					*dst = true
					return true
				case n + "=false":
					*dst = false
					return true
				}
			}
			return false
		}
		switch {
		case isBool(&o.Verbose, "-v", "--v", "-verbose", "--verbose", "-test.v", "-test.verbose"):
		case isBool(&o.Short, "-short", "--short", "-test.short"):
		case isBool(&o.FailFast, "-failfast", "--failfast", "-test.failfast"):
		case isBool(&o.Isolate, "-isolate", "--isolate", "-test.isolate"):
		case isBool(&o.FullTrace, "--full-trace", "-full-trace"):
		case is("-run", "--run", "-test.run"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			o.Run = args[i]
		case is("-count", "--count", "-test.count"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			n, err := strconv.Atoi(args[i])
			if err != nil {
				return usageErrorf("invalid -count %q: %v", args[i], err)
			}
			o.Count, useCache = n, false
		case is("-timeout", "--timeout", "-test.timeout"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			d, err := time.ParseDuration(args[i])
			if err != nil {
				return usageErrorf("invalid -timeout %q: %v", args[i], err)
			}
			o.Timeout = d
		case is("--cpuprofile", "-cpuprofile"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			cpuProfile = args[i]
		case is("--memprofile", "-memprofile"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			memProfile = args[i]
		case is("--scriptprofile", "-scriptprofile"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			scriptProfile = args[i]
		case is("--changed-since", "-changed-since"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			o.ChangedSince, changedSince = args[i], true
		case is("--tagged", "-tagged"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			o.Tagged = args[i]
		case is("--deny", "-deny"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			denys = append(denys, strings.Split(args[i], ",")...)
		case is("--src", "-src"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			srcs = append(srcs, strings.Split(args[i], ",")...)
		case is("--empty", "-empty"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			empties = append(empties, strings.Split(args[i], ",")...)
		case is("--tags", "-tags"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			tags = append(tags, splitTags(args[i])...)
		case is("--goroot", "-goroot"):
			i++
			if err := needValue(a, i, len(args)); err != nil {
				return err
			}
			o.GOROOT = args[i]
		default:
			if s, ok := val("-run", "--run", "-test.run"); ok {
				o.Run = s
			} else if s, ok := val("-count", "--count", "-test.count"); ok {
				n, err := strconv.Atoi(s)
				if err != nil {
					return usageErrorf("invalid -count %q: %v", s, err)
				}
				o.Count, useCache = n, false
			} else if s, ok := val("-timeout", "--timeout", "-test.timeout"); ok {
				d, err := time.ParseDuration(s)
				if err != nil {
					return usageErrorf("invalid -timeout %q: %v", s, err)
				}
				o.Timeout = d
			} else if s, ok := val("--cpuprofile", "-cpuprofile"); ok {
				cpuProfile = s
			} else if s, ok := val("--memprofile", "-memprofile"); ok {
				memProfile = s
			} else if s, ok := val("--scriptprofile", "-scriptprofile"); ok {
				scriptProfile = s
			} else if s, ok := val("--changed-since", "-changed-since"); ok {
				o.ChangedSince, changedSince = s, true
			} else if s, ok := val("--tagged", "-tagged"); ok {
				o.Tagged = s
			} else if s, ok := val("--deny", "-deny"); ok {
				denys = append(denys, strings.Split(s, ",")...)
			} else if s, ok := val("--src", "-src"); ok {
				srcs = append(srcs, strings.Split(s, ",")...)
			} else if s, ok := val("--empty", "-empty"); ok {
				empties = append(empties, strings.Split(s, ",")...)
			} else if s, ok := val("--tags", "-tags"); ok {
				tags = append(tags, splitTags(s)...)
			} else if s, ok := val("--goroot", "-goroot"); ok {
				o.GOROOT = s
			} else if isHelpFlag(a) {
				return errHelp
			} else if strings.HasPrefix(a, "-") {
				return usageErrorf("unknown flag %q", a)
			} else if dir != "" {
				return usageErrorf("test takes at most one package directory")
			} else {
				dir = a
			}
		}
	}
	if changedSince && o.ChangedSince == "" {
		return usageErrorf("--changed-since requires a git revision")
	}
	if dir == "" {
		dir = "."
	}
	o.Dir = dir
	if modes := testPackageModes(denys, srcs); len(modes) > 0 {
		o.Modes = modes
	}
	for _, p := range empties {
		if _, ok := o.Modes[p]; ok {
			return usageErrorf("--empty %s contradicts --src or --deny of the same package", p)
		}
	}
	o.Empty = empties
	o.Tags = tags
	if useCache && cpuProfile == "" && memProfile == "" && scriptProfile == "" {
		o.CacheDir = testCacheDir()
	}
	if o.CacheDir != "" {
		// What a test reads from standard input could not be checked later.
		// go test hands its tests an empty one too.
		null, err := os.Open(os.DevNull)
		if err != nil {
			return err
		}
		defer func() { _ = null.Close() }()
		stdin := os.Stdin
		os.Stdin = null
		defer func() { os.Stdin = stdin }()
	}
	stop, err := startProfiles(cpuProfile, memProfile)
	if err != nil {
		return err
	}
	if scriptProfile != "" {
		sp := minigo.NewScriptProfiler(0)
		o.ScriptProfiler = sp
		stopHost := stop
		stop = func() error {
			sp.Stop()
			return errors.Join(writeScriptProfile(scriptProfile, sp), stopHost())
		}
	}
	err = testrun.Run(ctx, o)
	// profiles cover failed runs too: a slow failing test is worth profiling.
	if perr := stop(); err == nil {
		err = perr
	}
	return err
}

// testCacheDir returns where minigo test keeps passes: $MINIGO_CACHE, or a
// directory in the user's cache. It is "" when MINIGO_CACHE is off or there
// is no such directory.
func testCacheDir() string {
	dir := os.Getenv("MINIGO_CACHE")
	switch {
	case dir == "off":
		return ""
	case dir == "":
		base, err := os.UserCacheDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(base, "minigo")
	}
	if !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Join(dir, "test")
}

// testPackageModes converts the repeated --deny/--src flag values into
// the engine package-mode map.
func testPackageModes(denys, srcs []string) map[string]minigo.PackageMode {
	modes := map[string]minigo.PackageMode{}
	for _, p := range denys {
		modes[p] = minigo.ModeDeny
	}
	for _, p := range srcs {
		modes[p] = minigo.ModeSource
	}
	return modes
}
