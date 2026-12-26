package testrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/podhmo/minigo/internal/affected"
)

// selectChanged reads the git repository holding dir and returns the
// packages affected by what differs between the working tree and the merge
// base of rev and HEAD: commits, uncommitted edits and untracked files.
func selectChanged(ctx context.Context, dir, rev string) (*affected.Selection, error) {
	fail := func(err error) (*affected.Selection, error) {
		return nil, fmt.Errorf("--changed-since %s: %w", rev, err)
	}
	top, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return fail(err)
	}
	root, err := filepath.EvalSymlinks(filepath.FromSlash(strings.TrimRight(top, "\r\n")))
	if err != nil {
		return fail(err)
	}
	commit, err := git(ctx, root, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return fail(errors.New("not a commit of this repository"))
	}
	base, err := git(ctx, root, "merge-base", strings.TrimSpace(commit), "HEAD")
	if err != nil {
		return fail(errors.New("no common ancestor with HEAD (a shallow clone lacks the history to find it)"))
	}
	base = strings.TrimSpace(base)
	// --no-renames lists the old path of a moved file too
	changed, err := git(ctx, root, "diff", "--name-only", "--no-renames", "--no-relative", "--no-ext-diff", "-z", base, "--")
	if err != nil {
		return fail(err)
	}
	untracked, err := git(ctx, root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return fail(err)
	}
	var paths []string
	for _, p := range strings.Split(changed+untracked, "\x00") {
		if p != "" {
			paths = append(paths, filepath.FromSlash(p))
		}
	}
	before := func(name string) ([]byte, error) {
		name = filepath.ToSlash(name)
		if out, err := git(ctx, root, "ls-tree", "--name-only", base, "--", name); err != nil {
			return nil, err
		} else if out == "" {
			return nil, fs.ErrNotExist
		}
		out, err := git(ctx, root, "show", base+":"+name)
		return []byte(out), err
	}
	s, err := affected.Select(root, paths, before)
	if err != nil {
		return fail(err)
	}
	return s, nil
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", fmt.Errorf("git %s: %s", args[0], msg)
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return stdout.String(), nil
}
