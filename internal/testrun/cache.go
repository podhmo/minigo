package testrun

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/podhmo/minigo/internal/inputlog"
	"github.com/podhmo/minigo/internal/source"
	"github.com/podhmo/minigo/resolve"
)

// This file keeps the passes of `minigo test`, so that a package runs again
// only when something it read has changed. Reusing a stale pass is the worst
// outcome, so whatever cannot be compared makes the package run again.
//
// Like the go command's test cache it works in two steps, because what a run
// reads is known only after it:
//
//  1. The key of a package covers minigo itself, the flags, some environment
//     variables and the package's files. Under it is the list of inputs that
//     the last run had: the packages it located, the files it opened, the
//     environment variables it read.
//  2. The key and the present state of those inputs name the pass.
//
// It differs from the go command in these points:
//
//   - It compares files by content instead of size and time, and uses their
//     state from before the test touched them.
//   - It never keeps the pass of a run that started a process or connected to
//     another machine.
//   - It also checks files outside the module, except for temporary ones.
//
// A change of time, of the network, or of what the standard library reads
// from the system (time zones, /etc/hosts) goes unnoticed in both.

// cacheVersion changes when the meaning of the entries does.
const cacheVersion = "1"

// keyEnv are the variables that change a run without the script reading them.
var keyEnv = []string{
	"GOROOT", "GOPATH", "GOMODCACHE", "GOFLAGS", "GOWORK", "GOENV", "GODEBUG", "TZ", "MINIGO_TRACEBACK",
}

const (
	cacheKeep = 5 * 24 * time.Hour // unused entries go after this, as in the go command
	cacheTrim = 24 * time.Hour

	maxTreeFiles = 5000     // a larger tree is not worth comparing
	maxFileSize  = 64 << 20 // nor is a larger file
)

// pass is a kept result.
type pass struct {
	Output     string // everything before the trailer
	NoTestsRan bool
}

// passInput is one thing a run read.
type passInput struct {
	Kind string   `json:"k"` // path, tree, embed, env, environ, import or dir
	Name string   `json:"n,omitempty"`
	Args []string `json:"a,omitempty"`
}

func (in passInput) id() string {
	return in.Kind + "\x00" + in.Name + "\x00" + strings.Join(in.Args, "\x00")
}

// errUncheckable marks an input whose state cannot be compared.
var errUncheckable = errors.New("cannot be checked")

// passEntry is the cache's view of one run of a package. While it records it
// is the process's [inputlog.Logger].
type passEntry struct {
	dir      string // the cache directory
	key      string
	resolver resolve.Resolver
	tmp      []string // spellings of the temporary directory, whose files are not inputs
	module   string   // the module's directory; its files are inputs even below tmp
	output   bytes.Buffer

	mu      sync.Mutex
	inputs  []passInput
	states  map[string]string // passInput.id -> state before the run used it
	unknown bool
	environ []string // the process environment when recording began
}

// openPass computes the package's key. It returns nil when there is none,
// and the package runs as if there were no cache.
func openPass(ctx context.Context, o Options, scan *scanFiles, meta *resolve.PackageMeta, vr *variantResolver) *passEntry {
	self, err := selfHash()
	if err != nil {
		return nil
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\n%s\n", cacheVersion, self)
	fmt.Fprintf(h, "%q %q %q\n", meta.ImportPath, meta.Dir, scan.pkgName)
	fmt.Fprintf(h, "%v %v %q %v %v %v %v %v %v\n", o.Verbose, o.Short, o.Run, o.Count, o.Timeout, o.TestTimeout, o.FailFast, o.Isolate, o.FullTrace)
	fmt.Fprintf(h, "%v %q %q %q %q\n", o.Modes, o.Tags, o.Tagged, o.Empty, o.GOROOT) // fmt sorts the map
	wd, err := os.Getwd()                                                            // tracebacks are relative to it
	if err != nil {
		return nil
	}
	fmt.Fprintf(h, "%q\n", wd)
	for _, name := range keyEnv {
		v, ok := os.LookupEnv(name)
		fmt.Fprintf(h, "%s %q %v\n", name, v, ok)
	}
	state, err := metaState(meta)
	if err != nil {
		return nil
	}
	fmt.Fprintln(h, state)
	for _, f := range scan.all {
		sum, err := fileHash(f)
		if err != nil {
			return nil
		}
		fmt.Fprintf(h, "%q %s\n", f, sum)
	}
	p := &passEntry{
		dir:      o.CacheDir,
		key:      hex.EncodeToString(h.Sum(nil)),
		resolver: vr,
		module:   vr.inner.RootDir(),
		states:   map[string]string{},
	}
	p.tmp = []string{os.TempDir()}
	if real, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		p.tmp = append(p.tmp, real)
	}
	return p
}

// selfHash identifies the running interpreter.
var selfHash = sync.OnceValues(func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	f, err := os.Open(exe)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
})

func (p *passEntry) inputsFile() string { return filepath.Join(p.dir, p.key[:2], p.key+"-i") }
func (p *passEntry) passFile(states []string) string {
	h := sha256.New()
	fmt.Fprintln(h, p.key)
	for _, s := range states {
		fmt.Fprintf(h, "%q\n", s)
	}
	name := hex.EncodeToString(h.Sum(nil))
	return filepath.Join(p.dir, name[:2], name+"-p")
}

// lookup returns the pass of an earlier run that read what a run would read
// now.
func (p *passEntry) lookup(ctx context.Context) (*pass, bool) {
	var inputs []passInput
	if !readEntry(p.inputsFile(), &inputs) {
		return nil, false
	}
	var states []string
	for _, in := range inputs {
		s, err := p.state(ctx, in)
		if err != nil {
			return nil, false
		}
		states = append(states, in.id(), s)
	}
	var out pass
	if !readEntry(p.passFile(states), &out) {
		return nil, false
	}
	return &out, true
}

// record collects the inputs of the run that follows, up to stop. The engine
// must load through the returned resolver.
func (p *passEntry) record() (r resolve.Resolver, stop func()) {
	p.environ = sortedEnviron()
	inputlog.Set(p)
	return recordingResolver{p}, func() { inputlog.Set(nil) }
}

// save keeps the run as a pass. Nothing may write to p.output any more. A run
// that leaves the environment changed is not kept: the packages after it in
// this process would miss the change. A failure to write only costs the next run
// its shortcut.
func (p *passEntry) save(noTestsRan bool) {
	inputlog.Set(nil)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.unknown || !slices.Equal(p.environ, sortedEnviron()) {
		return
	}
	// tests may read the same things in another order next time
	sort.Slice(p.inputs, func(i, j int) bool { return p.inputs[i].id() < p.inputs[j].id() })
	var states []string
	for _, in := range p.inputs {
		states = append(states, in.id(), p.states[in.id()])
	}
	// the pass first: the list alone would name a pass that is not there
	if writeEntry(p.passFile(states), pass{Output: p.output.String(), NoTestsRan: noTestsRan}) == nil {
		_ = writeEntry(p.inputsFile(), p.inputs)
	}
	trimCache(p.dir)
}

func (p *passEntry) Path(path string) {
	if path == "" {
		return
	}
	if !below(p.module, path) && slices.ContainsFunc(p.tmp, func(tmp string) bool { return below(tmp, path) }) {
		return
	}
	p.add(passInput{Kind: "path", Name: path})
}
func (p *passEntry) Tree(dir string) { p.add(passInput{Kind: "tree", Name: dir}) }
func (p *passEntry) Embed(dir string, patterns []string) {
	p.add(passInput{Kind: "embed", Name: dir, Args: slices.Clone(patterns)})
}
func (p *passEntry) Env(name string) { p.add(passInput{Kind: "env", Name: name}) }
func (p *passEntry) Environ()        { p.add(passInput{Kind: "environ"}) }
func (p *passEntry) Unknown(string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.unknown = true
}

// add records an input with its present state. Only the first use counts:
// later ones may see what the test itself wrote.
func (p *passEntry) add(in passInput) {
	p.addState(in, func() (string, error) { return p.state(context.Background(), in) })
}

// addState is add for a caller that has its own way to the state.
func (p *passEntry) addState(in passInput, state func() (string, error)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := in.id()
	if _, seen := p.states[id]; seen || p.unknown {
		return
	}
	s, err := state()
	if err != nil {
		p.unknown = true
		return
	}
	p.states[id] = s
	p.inputs = append(p.inputs, in)
}

// recordingResolver logs what the engine locates: which directory and files
// an import means is an input just as the content of those files is.
type recordingResolver struct{ p *passEntry }

func (r recordingResolver) Locate(ctx context.Context, fromDir, importPath string) (*resolve.PackageMeta, error) {
	meta, err := r.p.resolver.Locate(ctx, fromDir, importPath)
	r.p.addState(passInput{Kind: "import", Name: importPath, Args: []string{fromDir}}, func() (string, error) { return locatedState(meta, err) })
	return meta, err
}

func (r recordingResolver) LocateDir(ctx context.Context, dir string) (*resolve.PackageMeta, error) {
	meta, err := r.p.resolver.LocateDir(ctx, dir)
	r.p.addState(passInput{Kind: "dir", Name: dir}, func() (string, error) { return locatedState(meta, err) })
	return meta, err
}

// state describes an input so that equal descriptions mean the same input.
func (p *passEntry) state(ctx context.Context, in passInput) (string, error) {
	switch in.Kind {
	case "path":
		return pathState(in.Name)
	case "tree":
		return treeState(in.Name)
	case "embed":
		files, err := source.EmbedFiles(in.Name, in.Args)
		if err != nil {
			return "error", nil
		}
		return filesState(in.Name, files)
	case "env":
		v, ok := os.LookupEnv(in.Name)
		return hashOf(fmt.Sprintf("%q %v", v, ok)), nil // the value may be a secret
	case "environ":
		return hashOf(strings.Join(sortedEnviron(), "\x00")), nil
	case "import":
		return locatedState(p.resolver.Locate(ctx, in.Args[0], in.Name))
	case "dir":
		return locatedState(p.resolver.LocateDir(ctx, in.Name))
	}
	return "", errUncheckable
}

func sortedEnviron() []string {
	env := os.Environ()
	sort.Strings(env)
	return env
}

func locatedState(meta *resolve.PackageMeta, err error) (string, error) {
	if err != nil {
		return "error", nil
	}
	return metaState(meta)
}

func metaState(meta *resolve.PackageMeta) (string, error) {
	files, err := filesState("", meta.GoFiles)
	if err != nil {
		return "", err
	}
	return hashOf(fmt.Sprintf("%q %q %q %v %q %q %s", meta.ImportPath, meta.Name, meta.Dir, meta.Standard, meta.ModulePath, meta.Lang, files)), nil
}

// filesState covers the names and contents of files, relative to dir.
func filesState(dir string, files []string) (string, error) {
	h := sha256.New()
	for _, f := range files {
		sum, err := fileHash(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%q %s\n", f, sum)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// pathState covers what opening, listing or stat-ing path can show, except
// for modification times.
func pathState(path string) (string, error) {
	if strings.HasPrefix(path, "/proc/") || strings.HasPrefix(path, "/sys/") {
		return "", errUncheckable
	}
	var b strings.Builder
	if li, err := os.Lstat(path); err == nil && li.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "link %q\n", target)
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		fmt.Fprintf(&b, "real %q\n", real) // a directory above may be a link
	}
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		b.WriteString("absent")
	case err != nil:
		fmt.Fprintf(&b, "error %v", err)
	case info.Mode().IsRegular():
		sum, err := fileHash(path)
		if errors.Is(err, fs.ErrPermission) {
			sum = "unreadable"
		} else if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%v %s", info.Mode(), sum)
	case info.IsDir():
		fmt.Fprintf(&b, "%v\n", info.Mode())
		entries, err := os.ReadDir(path)
		if err != nil {
			fmt.Fprintf(&b, "error %v", err)
		}
		for _, e := range entries {
			if err := describeEntry(&b, path, e); err != nil {
				return "", err
			}
		}
	default:
		fmt.Fprintf(&b, "%v", info.Mode())
	}
	return hashOf(b.String()), nil
}

func describeEntry(w io.Writer, dir string, e fs.DirEntry) error {
	info, err := e.Info()
	if err != nil {
		return err
	}
	size, target := int64(0), ""
	switch {
	case info.Mode().IsRegular():
		size = info.Size()
	case info.Mode()&fs.ModeSymlink != 0:
		if target, err = os.Readlink(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	fmt.Fprintf(w, "%q %v %d %q\n", e.Name(), info.Mode(), size, target)
	return nil
}

// treeState covers everything below root. A link to a directory inside it
// cannot be compared: the walk does not follow it, though a script can.
func treeState(root string) (string, error) {
	real, err := filepath.EvalSymlinks(root)
	if errors.Is(err, fs.ErrNotExist) {
		return "absent", nil
	}
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n := 0
	err = filepath.WalkDir(real, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if n++; n > maxTreeFiles {
			return errUncheckable
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if info, err := os.Stat(path); err == nil && info.IsDir() {
				return errUncheckable
			}
		}
		s, err := pathState(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%q %s\n", path, s)
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// fileHashes remembers content hashes within the process: the packages of a
// dir/... run share most of what they load.
var fileHashes sync.Map // path -> fileHashEntry

type fileHashEntry struct {
	size  int64
	mtime time.Time
	sum   string
}

// fileHash returns the hash of a regular file's content.
func fileHash(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Size() > maxFileSize {
		return "", errUncheckable
	}
	if v, ok := fileHashes.Load(path); ok {
		if e := v.(fileHashEntry); e.size == info.Size() && e.mtime.Equal(info.ModTime()) {
			return e.sum, nil
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	s := hex.EncodeToString(sum[:])
	// a file written just now may change again without a new time
	if time.Since(info.ModTime()) > 2*time.Second {
		fileHashes.Store(path, fileHashEntry{info.Size(), info.ModTime(), s})
	}
	return s, nil
}

// below reports whether path is dir or inside it. path may contain "..".
func below(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// readEntry loads a cache file and marks it as used.
func readEntry(name string, v any) bool {
	data, err := os.ReadFile(name)
	if err != nil || json.Unmarshal(data, v) != nil {
		return false
	}
	if info, err := os.Stat(name); err == nil && time.Since(info.ModTime()) > time.Hour {
		now := time.Now()
		_ = os.Chtimes(name, now, now)
	}
	return true
}

// writeEntry replaces a cache file at once: another run may be reading it.
func writeEntry(name string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), "tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), name)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// trimCache removes entries that no run has used lately, at most once a day.
// It only looks at names that writeEntry makes.
func trimCache(dir string) {
	marker := filepath.Join(dir, "trim.txt")
	if info, err := os.Stat(marker); err == nil && time.Since(info.ModTime()) < cacheTrim {
		return
	}
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		return
	}
	for _, pattern := range []string{"??/*-i", "??/*-p", "??/tmp-*"} {
		files, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, f := range files {
			if info, err := os.Lstat(f); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > cacheKeep {
				_ = os.Remove(f)
			}
		}
	}
}
