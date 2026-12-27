package testrun_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/podhmo/minigo"
	"github.com/podhmo/minigo/internal/testrun"
)

// cacheCase is a package m/p with one test, whose body is the given code.
type cacheCase struct {
	t     *testing.T
	dir   string
	cache string
}

func newCacheCase(t *testing.T, imports, body string) *cacheCase {
	t.Helper()
	files := map[string]string{
		"p/p.go":            "package p\n",
		"p/p_test.go":       "package p\n\nimport (\n\t\"testing\"\n" + imports + "\n)\n\nfunc TestP(t *testing.T) {\n" + body + "\n}\n",
		"p/testdata/in.txt": "in\n",
		"dep/dep.go":        "package dep\n\nfunc F() int { return 1 }\n",
	}
	return &cacheCase{t: t, dir: writeModule(t, files), cache: t.TempDir()}
}

func (c *cacheCase) write(name, src string) {
	c.t.Helper()
	p := filepath.Join(c.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		c.t.Fatal(err)
	}
}

// run tests m/p, checks that it passes, and reports whether it was cached.
func (c *cacheCase) run(mutate func(*testrun.Options)) bool {
	c.t.Helper()
	got, err := run(c.t, filepath.Join(c.dir, "p"), func(o *testrun.Options) {
		o.CacheDir = c.cache
		if mutate != nil {
			mutate(o)
		}
	})
	if err != nil {
		c.t.Fatalf("Run: %v\n%s", err, got)
	}
	return strings.HasSuffix(got, "\t(cached)\n")
}

func (c *cacheCase) expect(when string, cached bool) {
	c.t.Helper()
	if got := c.run(nil); got != cached {
		c.t.Errorf("%s: cached = %v, want %v", when, got, cached)
	}
}

// Each change must make the package run again, and undoing it must bring the
// earlier pass back.
func TestCacheInputs(t *testing.T) {
	const depTest = `if dep.F() < 1 { t.Fatal() }`
	for _, tt := range []struct {
		name    string
		imports string
		body    string
		file    string // written by the change; it did not exist unless old is set
		old     string
		new     string
	}{
		{"dependency", `"m/dep"`, depTest, "dep/dep.go", "package dep\n\nfunc F() int { return 1 }\n", "package dep\n\nfunc F() int { return 2 }\n"},
		{"new file of a dependency", `"m/dep"`, depTest, "dep/new.go", "", "package dep\n"},
		{"go version", "", "", "go.mod", "module m\n\ngo 1.27\n", "module m\n\ngo 1.26\n"},
		{"package", "", "", "p/p.go", "package p\n", "package p\n\nvar X int\n"},
		{"new test file", "", "", "p/new_test.go", "", "package p\n"},
		{"file", `"os"`, `os.ReadFile("testdata/in.txt")`, "p/testdata/in.txt", "in\n", "ni\n"},
		{"file by stat", `"os"`, `os.Stat("testdata/in.txt")`, "p/testdata/in.txt", "in\n", "longer\n"},
		{"missing file", `"os"`, `os.ReadFile("../later.txt")`, "later.txt", "", "x\n"},
		{"directory", `"os"`, `os.ReadDir("testdata")`, "p/testdata/new.txt", "", "x\n"},
		{"glob", `"path/filepath"`, `filepath.Glob("testdata/*.txt")`, "p/testdata/new.txt", "", "x\n"},
		{"walk", `"path/filepath"
			"io/fs"`, `filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error { return err })`, "dep/sub/new.txt", "", "x\n"},
		{"DirFS", `"os"
			"io/fs"`, `fs.ReadFile(os.DirFS("testdata"), "in.txt")`, "p/testdata/in.txt", "in\n", "ni\n"},
		{"inspect", `"github.com/podhmo/minigo/inspect"`, `inspect.Packages("..")`, "q/q.go", "", "package q\n"},
		{"inspect search", `"github.com/podhmo/minigo/inspect"`, `inspect.SearchIn("..").Impl("io.Reader")`, "q/q.go", "", "package q\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := newCacheCase(t, tt.imports, tt.body)
			c.expect("first run", false)
			c.expect("no change", true)
			c.write(tt.file, tt.new)
			c.expect("after the change", false)
			c.expect("no further change", true)
			if tt.old != "" {
				c.write(tt.file, tt.old)
			} else if err := os.Remove(filepath.Join(c.dir, filepath.FromSlash(tt.file))); err != nil {
				t.Fatal(err)
			}
			switch tt.name {
			case "walk", "inspect", "inspect search", "glob":
				// what the last run read is still there, or read as absent
			default:
				c.expect("change undone", true)
			}
		})
	}
}

func TestCacheLinks(t *testing.T) {
	link := func(t *testing.T, c *cacheCase, target string) {
		t.Helper()
		name := filepath.Join(c.dir, "p", "current")
		_ = os.Remove(name)
		if err := os.Symlink(target, name); err != nil {
			t.Skip(err)
		}
	}
	setup := func(t *testing.T, imports, body string) *cacheCase {
		c := newCacheCase(t, imports, body)
		c.write("p/v1/config.txt", "aa")
		c.write("p/v2/config.txt", "aa")
		link(t, c, "v1")
		c.expect("first run", false)
		return c
	}
	const readFS, imports = `if b, err := fs.ReadFile(os.DirFS(%q), %q); err != nil || len(b) != 2 { t.Fatal(err) }`, `"os"
		"io/fs"`

	t.Run("DirFS of a link", func(t *testing.T) {
		c := setup(t, imports, fmt.Sprintf(readFS, "current", "config.txt"))
		c.expect("no change", true)
		c.write("p/v1/config.txt", "bb")
		c.expect("other content behind the link", false)
	})
	t.Run("link in a DirFS", func(t *testing.T) {
		c := setup(t, imports, fmt.Sprintf(readFS, ".", "current/config.txt"))
		c.expect("the walk does not follow the link", false)
	})
	t.Run("link above a file", func(t *testing.T) {
		c := setup(t, `"path/filepath"`, `if _, err := filepath.EvalSymlinks("current/config.txt"); err != nil { t.Fatal(err) }`)
		c.expect("no change", true)
		link(t, c, "v2")
		c.expect("another target with the same content", false)
	})
}

// A goroutine that the last test leaves behind prints while the pass is kept.
func TestCacheLateOutput(t *testing.T) {
	c := newCacheCase(t, `"fmt"`, `go func() { for { fmt.Print("") ; fmt.Print("x") } }()`)
	c.expect("first run", false)
	c.expect("second run", true)
}

func TestCacheEmbed(t *testing.T) {
	c := newCacheCase(t, `"embed"`, `if _, err := files.ReadFile("testdata/in.txt"); err != nil { t.Fatal(err) }`)
	c.write("p/embed_test.go", "package p\n\nimport \"embed\"\n\n//go:embed testdata/*.txt\nvar files embed.FS\n")
	c.write("p/p_test.go", "package p\n\nimport \"testing\"\n\nfunc TestP(t *testing.T) {\n\tif _, err := files.ReadFile(\"testdata/in.txt\"); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n")
	c.expect("first run", false)
	c.expect("no change", true)
	c.write("p/testdata/new.txt", "x\n")
	c.expect("another match", false)
	c.write("p/testdata/in.txt", "ni\n")
	c.expect("other content", false)
	c.expect("no further change", true)
}

func TestCacheEnv(t *testing.T) {
	for _, body := range []string{
		`os.Getenv("MINIGO_CACHE_TEST")`,
		`os.LookupEnv("MINIGO_CACHE_TEST")`,
		`os.Environ()`,
		`os.Setenv("MINIGO_CACHE_TEST", os.Getenv("MINIGO_CACHE_TEST"))`,
	} {
		t.Run(body, func(t *testing.T) {
			t.Setenv("MINIGO_CACHE_TEST", "1")
			c := newCacheCase(t, `"os"`, body)
			c.expect("first run", false)
			c.expect("no change", true)
			t.Setenv("MINIGO_CACHE_TEST", "2")
			c.expect("other value", false)
			t.Setenv("MINIGO_CACHE_TEST", "1")
			c.expect("first value again", true)
		})
	}
	t.Run("not read", func(t *testing.T) {
		c := newCacheCase(t, "", "")
		c.expect("first run", false)
		t.Setenv("MINIGO_CACHE_TEST", "3")
		c.expect("a variable the test does not read", true)
	})
}

func TestCacheNeverKeeps(t *testing.T) {
	for _, tt := range []struct{ name, imports, body string }{
		{"process", `"os/exec"`, `exec.Command("nosuch").Run()`},
		{"path lookup", `"os/exec"`, `exec.LookPath("nosuch")`},
		{"dial", `"net"
			"time"`, `net.DialTimeout("tcp", "192.0.2.1:9", time.Millisecond)`},
		{"dialer", `"net"
			"time"`, `(&net.Dialer{Timeout: time.Millisecond}).Dial("tcp", "192.0.2.1:9")`},
		{"name lookup", `"net"`, `net.LookupPort("tcp", "http")`},
		{"template file", `"text/template"`, `template.ParseFiles("testdata/in.txt")`},
		{"template file by method", `"text/template"`, `template.New("x").ParseGlob("testdata/*")`},
		{"host function in a template", `"text/template"
			"net"`, `template.New("x").Funcs(template.FuncMap{"lookup": net.LookupHost})`},
		{"file function in a template", `"text/template"
			"os"
			"io"`, `template.Must(template.New("x").Funcs(template.FuncMap{"ls": os.ReadDir}).Parse("{{ls \".\"}}")).Execute(io.Discard, nil)`},
		{"changed environment", `"os"`, `n := os.Getenv("MINIGO_CACHE_TEST_N"); os.Setenv("MINIGO_CACHE_TEST_N", n+"x")`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := newCacheCase(t, tt.imports, tt.body)
			c.expect("first run", false)
			c.expect("second run", false)
		})
	}
}

func TestCacheKeeps(t *testing.T) {
	for _, tt := range []struct{ name, imports, body string }{
		{"temporary files", `"os"
			"path/filepath"`, `os.WriteFile(filepath.Join(t.TempDir(), "x"), nil, 0o644)
			d, err := os.MkdirTemp("", "minigo-cache-test-*")
			if err != nil { t.Fatal(err) }
			defer os.RemoveAll(d)
			os.ReadDir(d)`},
		{"pure function in a template", `"text/template"
			"strings"
			"strconv"`, `template.New("x").Funcs(template.FuncMap{"up": strings.ToUpper, "itoa": strconv.Itoa})`},
		{"environment restored", `"os"`, `os.Setenv("MINIGO_CACHE_TEST_R", "1"); os.Unsetenv("MINIGO_CACHE_TEST_R")`},
		{"file removed again", `"os"`, `os.WriteFile("out.txt", nil, 0o644); os.ReadFile("out.txt"); os.Remove("out.txt")`},
		{"local server", `"net/http"
			"net/http/httptest"`, `s := httptest.NewServer(http.NotFoundHandler())
			defer s.Close()
			res, err := http.Get(s.URL)
			if err != nil { t.Fatal(err) }
			res.Body.Close()`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := newCacheCase(t, tt.imports, tt.body)
			c.expect("first run", false)
			c.expect("second run", true)
		})
	}
	t.Run("test file of a dependency", func(t *testing.T) {
		c := newCacheCase(t, `"m/dep"`, `dep.F()`)
		c.expect("first run", false)
		c.write("dep/dep_test.go", "package dep\n")
		c.expect("second run", true)
	})
}

func TestCacheFlags(t *testing.T) {
	c := newCacheCase(t, "", "")
	c.expect("first run", false)
	for name, mutate := range map[string]func(*testrun.Options){
		"-short": func(o *testrun.Options) { o.Short = true },
		"-run":   func(o *testrun.Options) { o.Run = "TestP" },
		"--tags": func(o *testrun.Options) { o.Tags = []string{"x"} },
		"--src":  func(o *testrun.Options) { o.Modes = map[string]minigo.PackageMode{"sort": minigo.ModeSource} },
	} {
		if c.run(mutate) {
			t.Errorf("%s: used the pass of a run without it", name)
		}
		if !c.run(mutate) {
			t.Errorf("%s: not cached the second time", name)
		}
	}
	setup := func(o *testrun.Options) { o.Setup = func(*minigo.Engine) error { return nil } }
	for range 2 {
		if c.run(setup) {
			t.Error("a run with Setup was cached")
		}
	}
	if c.run(func(o *testrun.Options) { o.CacheDir = "" }) {
		t.Error("cached without CacheDir")
	}
}

func TestCacheFailure(t *testing.T) {
	c := newCacheCase(t, "", `t.Error("boom")`)
	for range 2 {
		got, err := run(t, filepath.Join(c.dir, "p"), func(o *testrun.Options) { o.CacheDir = c.cache })
		if !errors.Is(err, testrun.ErrFailed) || strings.Contains(got, "(cached)") {
			t.Errorf("err = %v, output:\n%s", err, got)
		}
	}
}

func TestCacheReplaysOutput(t *testing.T) {
	c := newCacheCase(t, `"fmt"`, `fmt.Println("printed"); t.Log("logged")`)
	verbose := func(o *testrun.Options) { o.CacheDir, o.Verbose = c.cache, true }
	first, err := run(t, filepath.Join(c.dir, "p"), verbose)
	if err != nil {
		t.Fatal(err)
	}
	second, err := run(t, filepath.Join(c.dir, "p"), verbose)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := strings.CutSuffix(first, "ok  \tm/p\t0.00s\n")
	if !strings.Contains(body, "printed\n") || !strings.Contains(body, "logged\n") {
		t.Fatalf("unexpected output:\n%s", first)
	}
	if diff := cmp.Diff(body+"ok  \tm/p\t(cached)\n", second); diff != "" {
		t.Errorf("output mismatch (-want +got):\n%s", diff)
	}
}

func TestCacheTrim(t *testing.T) {
	c := newCacheCase(t, "", "")
	old := time.Now().Add(-6 * 24 * time.Hour)
	for name, mtime := range map[string]time.Time{
		"ab/old-p": old, "ab/old-i": old, "ab/new-p": time.Now(), "ab/other": old, "other-p": old,
	} {
		p := filepath.Join(c.cache, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	c.expect("first run", false)
	for name, want := range map[string]bool{
		"ab/old-p": false, "ab/old-i": false, "ab/new-p": true, "ab/other": true, "other-p": true,
	} {
		if _, err := os.Stat(filepath.Join(c.cache, filepath.FromSlash(name))); (err == nil) != want {
			t.Errorf("%s: exists = %v, want %v", name, err == nil, want)
		}
	}
}

// A damaged entry is a miss.
func TestCacheDamaged(t *testing.T) {
	c := newCacheCase(t, "", "")
	c.expect("first run", false)
	files, err := filepath.Glob(filepath.Join(c.cache, "*", "*-?"))
	if err != nil || len(files) != 2 {
		t.Fatalf("cache files = %v, %v", files, err)
	}
	for _, f := range files {
		if err := os.WriteFile(f, []byte(`{"Output":`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c.expect("damaged", false)
	c.expect("written again", true)
}
