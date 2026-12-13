package minigo_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"image/png"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/podhmo/minigo"

	// The tour examples import these packages as interpreted source. The
	// blank host imports pin the module in go.mod so the resolver can find
	// them; the module version's pic/reader/tree/wc sources are identical
	// to the pinned golang/tour commit recorded in testdata/tour/PINNED.
	_ "golang.org/x/tour/pic"
	_ "golang.org/x/tour/reader"
	_ "golang.org/x/tour/tree"
	_ "golang.org/x/tour/wc"
)

type tourLockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *tourLockedBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *tourLockedBuffer) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func runTourFile(t *testing.T, file string) (string, error) {
	t.Helper()
	var out tourLockedBuffer
	e := minigo.NewEngine(".", testAssets, minigo.WithOutput(&out))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := e.Run(ctx, file, "main")
	return out.String(), err
}

// TestTourCorpus runs every runnable program in the pinned golang/tour
// corpus. Examples whose tags mark them as intentional compile/runtime
// failures must still fail through a clear, recoverable minigo error rather
// than crashing the host; the two interactive/long-running norun programs
// are skipped here and verified manually in the issue experiment.
func TestTourCorpus(t *testing.T) {
	const root = "testdata/tour/upstream"
	var files []string
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".go") {
			files = append(files, filepath.ToSlash(path))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	if got, want := len(files), 106; got != want {
		t.Fatalf("tour corpus size = %d, want %d", got, want)
	}

	skips := map[string]string{
		"flowcontrol/forever.go": "intentional infinite loop (norun)",
		"solutions/http.go":      "interactive HTTP server example (norun)",
	}
	wantErrs := map[string]string{
		"basics/exported-names.go":                        "cannot refer to unexported name math.pi",
		"concurrency/exercise-equivalent-binary-trees.go": "missing function body",
		"flowcontrol/exercise-loops-and-functions.go":     "missing return",
		"methods/exercise-images.go":                      "cannot use main.Image as Image",
		"methods/exercise-reader.go":                      "cannot use main.MyReader as io.Reader",
		"methods/exercise-rot-reader.go":                  "not an io.Reader",
		"methods/interfaces.go":                           "cannot use main.Vertex as Abser",
		"methods/nil-interface-values.go":                 "panic: runtime error: invalid memory address or nil pointer dereference",
		"methods/type-assertions.go":                      "panic: interface conversion: interface {} is string, not float64",
		"moretypes/exercise-fibonacci-closure.go":         "missing return",
		"moretypes/exercise-slices.go":                    "missing return",
	}

	sem := make(chan struct{}, 8)
	for _, file := range files {
		rel := strings.TrimPrefix(file, root+"/")
		t.Run(rel, func(t *testing.T) {
			t.Parallel()
			sem <- struct{}{}
			defer func() { <-sem }()

			if why, ok := skips[rel]; ok {
				t.Skip(why)
			}
			stdout, err := runTourFile(t, file)
			wantErr := wantErrs[rel]
			if wantErr == "" {
				if err != nil {
					t.Fatalf("Run(%s): %v\nstdout:\n%s", rel, err, stdout)
				}
				return
			}
			if err == nil {
				t.Fatalf("Run(%s) succeeded, want error containing %q\nstdout:\n%s", rel, wantErr, stdout)
			}
			if !strings.Contains(err.Error(), wantErr) {
				t.Fatalf("Run(%s) error = %q, want substring %q\nstdout:\n%s", rel, err, wantErr, stdout)
			}
		})
	}
}

// TestTourFixedExercises runs completed versions of the tour's exercise
// stubs. The upstream files stay untouched in upstream/; these copies only
// fill in the exercise bodies (and the empty tree-exercise main) using the
// official solutions' algorithms. Hash pins cover deterministic output;
// map iteration and crawler scheduling use content assertions instead.
func TestTourFixedExercises(t *testing.T) {
	const root = "testdata/tour/fixed"
	wantSHA256 := map[string]string{
		"concurrency/exercise-equivalent-binary-trees.go": "67b4d7150cd7b2628bbc2ee24f5a99f744e9f71f3f35740572338bfc1bff7da7",
		"flowcontrol/exercise-loops-and-functions.go":     "d16ae467a2fd062f42fbc7478a5f872339da7cb7a03c4d803bf9dea9aeb1da18",
		"methods/exercise-errors.go":                      "e8b113c9bae07a94ec49808004c24ada3d246af5b0cb1af9cd0022d63b796a89",
		"methods/exercise-reader.go":                      "be7d8c24feb61d5a3b9b87b25baa4b870fd8d42d8611fa646d0b0b5c402b7706",
		"methods/exercise-rot-reader.go":                  "5debcbcd79108f5f5f9abab5195c9dc64a9bb1638835dbb228c83c190afaa7ec",
		"moretypes/exercise-fibonacci-closure.go":         "356f8e5349048d902084bc657340d5c36c8f8bfdd82d587fad79c7933f602ad5",
		"moretypes/exercise-maps.go":                      "a2a75213fd620af6c5b337f182b3df7dbc681a09c92152cc7d871a5c899b5f60",
	}
	files := make([]string, 0, len(wantSHA256)+2)
	for rel := range wantSHA256 {
		files = append(files, rel)
	}
	files = append(files,
		"methods/exercise-stringer.go",
		"methods/exercise-images.go",
		"moretypes/exercise-slices.go",
		"concurrency/exercise-web-crawler.go")
	sort.Strings(files)

	sem := make(chan struct{}, 8)
	for _, rel := range files {
		t.Run(rel, func(t *testing.T) {
			t.Parallel()
			sem <- struct{}{}
			defer func() { <-sem }()

			stdout, err := runTourFile(t, root+"/"+rel)
			if err != nil {
				t.Fatalf("Run(%s): %v\nstdout:\n%s", rel, err, stdout)
			}
			if want := wantSHA256[rel]; want != "" {
				sum := sha256.Sum256([]byte(stdout))
				if got := hex.EncodeToString(sum[:]); got != want {
					t.Fatalf("stdout sha256 = %s, want %s\nstdout:\n%s", got, want, stdout)
				}
				return
			}
			if rel == "methods/exercise-images.go" || rel == "moretypes/exercise-slices.go" {
				assertTourImage(t, rel, stdout)
				return
			}
			var wants []string
			switch rel {
			case "methods/exercise-stringer.go":
				wants = []string{"loopback: 127.0.0.1\n", "googleDNS: 8.8.8.8\n"}
			case "concurrency/exercise-web-crawler.go":
				wants = []string{
					"found: https://golang.org/ \"The Go Programming Language\"\n",
					"found: https://golang.org/pkg/ \"Packages\"\n",
					"found: https://golang.org/pkg/fmt/ \"Package fmt\"\n",
					"found: https://golang.org/pkg/os/ \"Package os\"\n",
					"not found: https://golang.org/cmd/\n",
					"fetched 5\n",
				}
			default:
				t.Fatalf("missing assertion for %s", rel)
			}
			for _, want := range wants {
				if !strings.Contains(stdout, want) {
					t.Errorf("stdout lacks %q\nstdout:\n%s", want, stdout)
				}
			}
		})
	}
}

func assertTourImage(t *testing.T, rel, stdout string) {
	t.Helper()
	if !strings.HasPrefix(stdout, "IMAGE:") {
		t.Fatalf("stdout lacks IMAGE: prefix: %.100q", stdout)
	}
	payload, err := base64.StdEncoding.DecodeString(strings.TrimSpace(strings.TrimPrefix(stdout, "IMAGE:")))
	if err != nil {
		t.Fatalf("image base64: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("png decode: %v", err)
	}
	if got := img.Bounds(); got.Dx() != 256 || got.Dy() != 256 {
		t.Fatalf("image bounds = %v, want 256x256", got)
	}
	for _, pt := range [][2]int{{0, 0}, {1, 0}, {2, 3}, {200, 200}} {
		var want byte
		if rel == "methods/exercise-images.go" {
			want = byte(pt[0] ^ pt[1])
		} else {
			want = byte(pt[0] * pt[1])
		}
		r, g, b, a := img.At(pt[0], pt[1]).RGBA()
		want16 := uint32(want) * 0x101
		if r != want16 || g != want16 || b != 0xffff || a != 0xffff {
			t.Errorf("%s at %v = (%x, %x, %x, %x), want (%x, %x, ffff, ffff)", rel, pt, r, g, b, a, want16, want16)
		}
	}
}
