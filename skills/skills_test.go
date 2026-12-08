package skills_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
