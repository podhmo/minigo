package skills_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func skillNames(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "skills"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, "skills", entry.Name(), "SKILL.md")); err == nil {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		t.Fatal("no skills found")
	}
	return names
}

func TestAgentSkillExposure(t *testing.T) {
	root := repoRoot(t)
	for _, name := range skillNames(t, root) {
		for _, base := range []string{".claude/skills", ".devin/skills"} {
			link := filepath.Join(root, base, name)
			info, err := os.Lstat(link)
			if err != nil {
				t.Errorf("%s: %v", link, err)
				continue
			}
			if info.Mode()&os.ModeSymlink == 0 {
				t.Errorf("%s is not a symlink", link)
				continue
			}
			got, err := filepath.EvalSymlinks(link)
			if err != nil {
				t.Errorf("%s: %v", link, err)
				continue
			}
			want := filepath.Join(root, "skills", name)
			if got != want {
				t.Errorf("%s resolves to %s, want %s", link, got, want)
			}
		}
	}
}

var markdownLink = regexp.MustCompile(`\[[^]]+\]\(([^)]+)\)`)

func TestSkillMarkdownLinks(t *testing.T) {
	root := repoRoot(t)
	for _, name := range skillNames(t, root) {
		skillDir := filepath.Join(root, "skills", name)
		err := filepath.WalkDir(skillDir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") || strings.HasPrefix(d.Name(), "example-") {
				return nil
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, match := range markdownLink.FindAllSubmatch(body, -1) {
				target := string(match[1])
				if strings.Contains(target, "://") || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "mailto:") {
					continue
				}
				target = strings.SplitN(target, "#", 2)[0]
				if target == "" {
					continue
				}
				resolved := filepath.Clean(filepath.Join(filepath.Dir(path), filepath.FromSlash(target)))
				if _, err := os.Stat(resolved); err != nil {
					return fmt.Errorf("%s: broken markdown link %q: %w", path, target, err)
				}
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	}
}

var goFence = regexp.MustCompile("(?m)^```([^\\n]*)\\n([\\s\\S]*?)^```[ \\t]*$")

type goSnippet struct {
	file  string
	line  int
	info  string
	src   string
	entry string
	kind  string
	want  string
}

func (s goSnippet) name() string {
	return fmt.Sprintf("%s:%d", s.file, s.line)
}

// Go fences in minigo-agent-guide are classified by their info string:
//
//   - go embedding-run: host fragment compiled in the standard Engine/Run harness
//   - go file: complete host Go file compiled with go test
//   - go script: complete script executed with minigo run
//   - go unsupported: complete script that must keep failing loudly under minigo run
//
// Plain `go` fences are rejected so a new example cannot silently choose the
// wrong verification contract. script and unsupported accept entry=Name;
// Main is the default. unsupported accepts want=substring for the required
// diagnostic evidence.
func TestAgentGuideGoSnippets(t *testing.T) {
	root := repoRoot(t)
	guideDir := filepath.Join(root, "skills", "minigo-agent-guide")
	snippets := extractGoSnippets(t, root, guideDir)
	if len(snippets) == 0 {
		t.Fatal("no classified Go snippets found under skills/minigo-agent-guide")
	}

	needCLI := false
	for _, s := range snippets {
		if s.kind == "script" || s.kind == "unsupported" {
			needCLI = true
		}
	}
	minigoBin := ""
	if needCLI {
		minigoBin = buildMinigoCLI(t, root)
	}

	for _, s := range snippets {
		t.Run(s.name(), func(t *testing.T) {
			switch s.kind {
			case "embedding-run":
				compileHostGo(t, root, embeddingRunHarness(s.src))
			case "file":
				compileHostGo(t, root, s.src)
			case "script":
				runMinigoScript(t, root, minigoBin, s, false)
			case "unsupported":
				runMinigoScript(t, root, minigoBin, s, true)
			default:
				t.Fatalf("unclassified Go fence info %q; use embedding-run, file, script, or unsupported", s.info)
			}
		})
	}
}

func extractGoSnippets(t *testing.T, root, dir string) []goSnippet {
	t.Helper()
	var out []goSnippet
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		for _, m := range goFence.FindAllSubmatchIndex(content, -1) {
			info := string(content[m[2]:m[3]])
			fields := strings.Fields(info)
			if len(fields) == 0 || fields[0] != "go" {
				continue
			}
			s := goSnippet{
				file:  filepath.ToSlash(rel),
				line:  1 + bytes.Count(content[:m[0]], []byte("\n")),
				info:  info,
				src:   string(content[m[4]:m[5]]),
				entry: "Main",
			}
			for _, field := range fields[1:] {
				switch {
				case strings.HasPrefix(field, "entry="):
					s.entry = strings.TrimPrefix(field, "entry=")
				case strings.HasPrefix(field, "want="):
					s.want = strings.TrimPrefix(field, "want=")
				case s.kind == "":
					s.kind = field
				default:
					t.Fatalf("%s: too many Go fence classifiers in %q", s.name(), info)
				}
			}
			out = append(out, s)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func embeddingRunHarness(fragment string) string {
	return fmt.Sprintf(`package main

import (
	"context"
	"os"

	"github.com/podhmo/minigo"
)

func main() {
	ctx := context.Background()

%s
	_ = ctx
	_ = e
	_ = v
	_ = err
}
`, fragment)
}

func compileHostGo(t *testing.T, root, src string) {
	t.Helper()
	// Keep generated probe packages under testdata so concurrent archcheck
	// file-budget scans never treat them as repository source files.
	testdata := filepath.Join(root, "skills", "testdata")
	if err := os.MkdirAll(testdata, 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(testdata, "snippetverify-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "./"+filepath.ToSlash(rel))
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go test %s: %v\n%s", rel, err, out)
	}
}

func buildMinigoCLI(t *testing.T, root string) string {
	t.Helper()
	name := "minigo"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/minigo")
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build minigo CLI: %v\n%s", err, out)
	}
	return bin
}

func runMinigoScript(t *testing.T, root, minigoBin string, s goSnippet, wantFailure bool) {
	t.Helper()
	dir := t.TempDir()
	goMod := fmt.Sprintf("module example.com/snippetverify\n\ngo 1.26.0\n\nrequire github.com/podhmo/minigo v0.0.0\n\nreplace github.com/podhmo/minigo => %s\n", filepath.ToSlash(root))
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(s.src), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(minigoBin, "run", "./main.go", s.entry)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if wantFailure {
		if err == nil {
			t.Fatalf("unsupported snippet unexpectedly succeeded:\n%s\n%s", s.src, out)
		}
		if strings.TrimSpace(string(out)) == "" {
			t.Fatalf("unsupported snippet failed without a loud diagnostic:\n%s", s.src)
		}
		if s.want != "" && !strings.Contains(string(out), s.want) {
			t.Fatalf("unsupported snippet diagnostic does not contain %q:\n%s", s.want, out)
		}
		return
	}
	if err != nil {
		t.Fatalf("minigo run %s: %v\n%s", s.name(), err, out)
	}
}
