// Command methodwalkprobe runs the CDATA-shaped goldmark workload of
// issue #1715 without minigo test or CLI profiling flags. The -src
// checkout is the pinned goldmark source tree; the probe writes a
// throwaway module that replaces github.com/yuin/goldmark with it, then
// measures each Convert call with runtime.ReadMemStats.
//
//	go run ./tools/methodwalkprobe -src /path/to/goldmark [-runs N] [-memprofile heap.pprof]
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"time"

	"github.com/podhmo/minigo"
)

const probeMain = `package main

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/renderer/html"
)

func Warmup() {}

func Convert() {
	markdown := goldmark.New(goldmark.WithRendererOptions(
		html.WithXHTML(),
		html.WithUnsafe(),
	))
	source := []byte(strings.Repeat("a <![CDATA[", %d))
	var b bytes.Buffer
	_ = markdown.Convert(source, &b)
}
`

type measurement struct {
	Run          int     `json:"run"`
	WallSeconds  float64 `json:"wall_seconds"`
	AllocBytes   uint64  `json:"alloc_bytes"`
	AllocObjects uint64  `json:"alloc_objects"`
}

func run(ctx context.Context, src string, repeat, runIndex int) error {
	dir, err := os.MkdirTemp("", "minigo-methodwalkprobe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	abs, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	gomod := fmt.Sprintf("module methodwalkprobe\n\ngo 1.27.0\n\nrequire github.com/yuin/goldmark v1.8.8\n\nreplace github.com/yuin/goldmark => %s\n", filepath.ToSlash(abs))
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(gomod), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(fmt.Sprintf(probeMain, repeat)), 0o644); err != nil {
		return err
	}

	e := minigo.NewEngine(dir)
	pkg, err := e.Package(ctx, dir)
	if err != nil {
		return err
	}
	if _, err := e.Call(ctx, pkg, "Warmup"); err != nil {
		return fmt.Errorf("warmup: %w", err)
	}
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	_, err = e.Call(ctx, pkg, "Convert")
	wall := time.Since(start)
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if err != nil {
		return fmt.Errorf("convert: %w", err)
	}
	return json.NewEncoder(os.Stdout).Encode(measurement{
		Run:          runIndex,
		WallSeconds:  wall.Seconds(),
		AllocBytes:   after.TotalAlloc - before.TotalAlloc,
		AllocObjects: after.Mallocs - before.Mallocs,
	})
}

func main() {
	src := flag.String("src", "", "goldmark checkout at the pinned commit (required)")
	runs := flag.Int("runs", 1, "measured runs; each run uses a fresh engine")
	repeat := flag.Int("repeat", 5000, `repetitions of "a <![CDATA[" in the input`)
	memprofile := flag.String("memprofile", "", "write a cumulative heap profile after the measured runs")
	flag.Parse()
	if *src == "" {
		fmt.Fprintln(os.Stderr, "methodwalkprobe: -src is required")
		os.Exit(2)
	}
	for i := 1; i <= *runs; i++ {
		if err := run(context.Background(), *src, *repeat, i); err != nil {
			fmt.Fprintf(os.Stderr, "methodwalkprobe: %v\n", err)
			os.Exit(1)
		}
	}
	if *memprofile != "" {
		f, err := os.Create(*memprofile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "methodwalkprobe: %v\n", err)
			os.Exit(1)
		}
		runtime.GC()
		if err := pprof.WriteHeapProfile(f); err != nil {
			fmt.Fprintf(os.Stderr, "methodwalkprobe: %v\n", err)
			os.Exit(1)
		}
		if err := f.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "methodwalkprobe: %v\n", err)
			os.Exit(1)
		}
	}
}
