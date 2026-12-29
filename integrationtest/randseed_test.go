package integrationtest

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/podhmo/minigo"
)

// rand.Seed seeds the global source in a main module older than Go 1.24, and
// does nothing in a newer one.
func TestRandSeedFollowsModuleVersion(t *testing.T) {
	const src = `package main

import (
	"fmt"
	"math/rand"
)

func Run() string {
	rand.Seed(1)
	xs := rand.Perm(5)
	rand.Shuffle(len(xs), func(i, j int) { xs[i], xs[j] = xs[j], xs[i] })
	b := make([]byte, 2)
	rand.Read(b)
	return fmt.Sprint(xs, rand.Intn(1000000), rand.Int63(), b)
}
`
	run := func(lang string) any {
		dir := t.TempDir()
		writeModule(t, dir, map[string]string{
			"go.mod":  "module example.com/seed\n\ngo " + lang + "\n",
			"main.go": src,
		})
		got, err := minigo.NewEngine(dir).Run(context.Background(), dir, "Run")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	const want = "[4 2 1 0 3] 410694 7504504064263669287 [153 235]"
	if diff := cmp.Diff(any(want), run("1.23")); diff != "" {
		t.Errorf("go 1.23: Run() mismatch (-want +got):\n%s", diff)
	}
	if cmp.Equal(run("1.24"), run("1.24")) {
		t.Error("go 1.24: two runs give the same numbers, want rand.Seed to do nothing")
	}
}
