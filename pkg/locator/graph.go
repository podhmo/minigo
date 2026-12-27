package locator

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// listsAllModules reports whether the go.mod with content names every module
// that builds need. From go 1.17 on it has to; an older one names direct
// dependencies only.
func listsAllModules(content []byte) bool {
	f, err := modfile.ParseLax("go.mod", content, nil)
	if err != nil {
		return true // reported by the callers that need more of the file
	}
	if f.Go == nil {
		return false
	}
	return semver.Compare("v"+f.Go.Version, "v1.17") >= 0
}

// addIndirect completes l.requires with the modules that the required ones
// require, each at the highest version anything asks for, as the toolchain
// selects them. A version that a higher one replaces still counts: what only
// it requires is in the graph of the toolchain too. One that the exclude
// directives of goMod, the main module's, name does not. The go.mod files
// come from the module cache; a module whose file is not there adds nothing.
func (l *Locator) addIndirect(goMod []byte) {
	type mod struct{ path, version string }
	var queue []mod
	seen := map[mod]bool{} // or excluded
	if f, err := modfile.Parse("go.mod", goMod, nil); err == nil {
		for _, x := range f.Exclude {
			seen[mod{x.Mod.Path, x.Mod.Version}] = true
		}
	}
	want := func(path, version string) {
		m := mod{path, version}
		if path == l.modulePath || !semver.IsValid(version) || seen[m] {
			return
		}
		seen[m] = true
		queue = append(queue, m)
		if have, ok := l.requires[path]; !ok || semver.Compare(version, have) > 0 {
			l.requires[path] = version
		}
	}
	direct := l.requires
	l.requires = make(map[string]string, len(direct))
	for path, version := range direct {
		if !semver.IsValid(version) {
			l.requires[path] = version // a branch name; kept as written
			continue
		}
		want(path, version)
	}
	for len(queue) > 0 {
		m := queue[0]
		queue = queue[1:]
		content, err := os.ReadFile(l.goModOf(m.path, m.version))
		if err != nil {
			continue
		}
		requires, err := getRequireDirectivesFromBytes(content)
		if err != nil {
			continue
		}
		for path, version := range requires {
			want(path, version)
		}
	}
}

// goModOf returns where the go.mod of a required module is, after the replace
// directives of the main module.
func (l *Locator) goModOf(path, version string) string {
	for _, r := range l.replaces {
		if r.OldPath != path || r.OldVersion != "" && r.OldVersion != version {
			continue
		}
		if r.IsLocal {
			dir := r.NewPath
			if !filepath.IsAbs(dir) {
				dir = filepath.Join(l.rootDir, dir)
			}
			return filepath.Join(dir, "go.mod")
		}
		path, version = r.NewPath, r.NewVersion
		break
	}
	escPath, err := module.EscapePath(path)
	if err != nil {
		return ""
	}
	escVersion, err := module.EscapeVersion(strings.TrimSpace(version))
	if err != nil {
		return ""
	}
	return filepath.Join(l.goModCache, "cache", "download", escPath, "@v", escVersion+".mod")
}
