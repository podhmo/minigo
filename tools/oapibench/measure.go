package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	harnessTask  = "oapi-codegen-examples"
	probePackage = "github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen"
	// the generate line docs/sketch/experiment-oapi-codegen-perf.md measures
	probeDir     = "examples/petstore-expanded/strict/api"
	probeTimeout = 5 * time.Minute
)

// probeArgs keeps --src in step with the harness task's task.sh.
var probeArgs = []string{
	"run", "--src", "text/template,encoding/json", probePackage, "--",
	"--config=server.cfg.yaml", "../../petstore-expanded.yaml",
}

func measureCommand(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("measure", flag.ContinueOnError)
	repo := fs.String("repo", ".", "minigo checkout to measure")
	harness := fs.String("harness", "", "minigo-usecasefuzz/realworld directory (required)")
	srcDir := fs.String("src-dir", "", "where the harness keeps target checkouts (required)")
	baseline := fs.String("baseline", "", "minigo binary the probe is compared with (required)")
	baselineName := fs.String("baseline-commit", "", "commit the baseline binary was built from (required)")
	where := fs.String("where", "local", "kind of machine, recorded in the row")
	rounds := fs.Int("rounds", 3, "probe rounds per binary")
	probeOnly := fs.String("probe-only", "", "skip the harness and probe this minigo binary (the target must be fetched already)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *harness == "" && *probeOnly == "" || *srcDir == "" || *baseline == "" || *baselineName == "" {
		return fmt.Errorf("measure needs -harness (or -probe-only), -src-dir, -baseline and -baseline-commit")
	}
	if *rounds < 1 {
		return fmt.Errorf("-rounds must be at least 1")
	}

	ctx := context.Background()
	row := Row{MeasuredAt: time.Now().UTC().Truncate(time.Second), Where: *where, CPU: cpuModel(), Baseline: *baselineName}
	if err := describeCommit(ctx, *repo, &row); err != nil {
		return err
	}

	bin := *probeOnly
	if bin == "" {
		var err error
		if bin, err = runHarness(ctx, *repo, *harness, *srcDir, &row); err != nil {
			return err
		}
	}
	// A broken build must still leave a row saying so, hence no probe then.
	if row.Verdict == "" || row.Verdict == "PASS" {
		if err := probe(ctx, filepath.Join(*srcDir, "oapi-codegen"), bin, *baseline, *rounds, &row); err != nil {
			return err
		}
	}
	return json.NewEncoder(stdout).Encode(row)
}

func describeCommit(ctx context.Context, repo string, row *Row) error {
	out, err := exec.CommandContext(ctx, "git", "-C", repo, "log", "-1", "--format=%H %cI").Output()
	if err != nil {
		return fmt.Errorf("git log in %s: %w", repo, err)
	}
	sha, date, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	t, err := time.Parse(time.RFC3339, date)
	if err != nil {
		return err
	}
	row.Commit, row.CommitTime = sha, t.UTC()
	return nil
}

// runHarness runs the realworld task and returns the minigo binary it built.
func runHarness(ctx context.Context, repo, harness, srcDir string, row *Row) (string, error) {
	repo, err := filepath.Abs(repo)
	if err != nil {
		return "", err
	}
	srcDir, err = filepath.Abs(srcDir)
	if err != nil {
		return "", err
	}
	harness, err = filepath.Abs(harness)
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, filepath.Join(harness, "run.sh"), harnessTask)
	cmd.Env = append(os.Environ(), "MINIGO_DIR="+repo, "SRC_DIR="+srcDir)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	os.Stderr.Write(out)
	if err != nil {
		return "", fmt.Errorf("run.sh: %w", err)
	}
	if err := parseHarness(out, row); err != nil {
		return "", err
	}
	return filepath.Join(harness, "out", "minigo"), nil
}

// parseHarness reads the task's line of run.sh's table:
// VERDICT TASK oracle_s minigo_s cold_s.
func parseHarness(out []byte, row *Row) error {
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) < 2 || f[1] != harnessTask {
			continue
		}
		if len(f) < 4 || f[0] == "ORACLE-FAIL" {
			// SETUP-FAIL prints no times, and without the native side's
			// output there is nothing to say about minigo
			return fmt.Errorf("harness: %s", strings.TrimSpace(line))
		}
		native, err := strconv.ParseFloat(f[2], 64)
		if err != nil {
			return fmt.Errorf("harness: oracle_s: %w", err)
		}
		minigo, err := strconv.ParseFloat(f[3], 64)
		if err != nil {
			return fmt.Errorf("harness: minigo_s: %w", err)
		}
		row.Verdict, row.NativeSec, row.MinigoSec = f[0], native, minigo
		return nil
	}
	return fmt.Errorf("harness printed no line for %s", harnessTask)
}

// probe times the generate line with both binaries, alternating between them,
// in a scratch copy because the line rewrites a file of the target.
func probe(ctx context.Context, target, bin, baseline string, rounds int, row *Row) error {
	bin, err := filepath.Abs(bin)
	if err != nil {
		return err
	}
	baseline, err = filepath.Abs(baseline)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "oapibench")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	src := filepath.Join(work, "src")
	if err := os.CopyFS(src, os.DirFS(target)); err != nil {
		return err
	}
	dir := filepath.Join(src, filepath.FromSlash(probeDir))
	for range rounds {
		b, err := timeProbe(ctx, dir, baseline)
		if err != nil {
			return fmt.Errorf("baseline probe: %w", err)
		}
		p, err := timeProbe(ctx, dir, bin)
		if err != nil {
			return fmt.Errorf("probe: %w", err)
		}
		row.BaselineProbeSec = append(row.BaselineProbeSec, b)
		row.ProbeSec = append(row.ProbeSec, p)
		fmt.Fprintf(os.Stderr, "probe: baseline %.2fs, measured %.2fs\n", b, p)
	}
	return nil
}

func timeProbe(ctx context.Context, dir, bin string) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, probeArgs...)
	cmd.Dir = dir
	start := time.Now()
	out, err := cmd.CombinedOutput()
	sec := time.Since(start).Round(10 * time.Millisecond).Seconds()
	if err != nil {
		return 0, fmt.Errorf("%s: %w\n%s", bin, err, bytes.TrimSpace(out))
	}
	return sec, nil
}

// cpuModel names the CPU on Linux and is empty elsewhere.
func cpuModel() string {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(b)) {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "model name" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
