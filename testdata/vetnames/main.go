package main

import (
	"bytes"
	"fmt"
	. "math"
	"os/exec"
	"strings"

	"github.com/podhmo/minigo/testdata/vetnames/sub"
)

type Pair[K comparable, V any] struct {
	Key K
	Val V
}

func (p Pair[K, V]) Get() V { return p.Val }

// valid is what must not be reported.
func valid(c *exec.Cmd, strings []string) float64 {
	fmt := strings // both names are local here
	m := map[string]Pair[string, int]{"a": {Key: "k", Val: len(fmt)}}
loop:
	for k, v := range m {
		if k == "a" {
			continue loop
		}
		_ = v.Get
	}
	return Sqrt(Pi) + sub.Exported + float64(iota1)
}

const iota1 = iota

func broken() {
	undefinedThing()
	fmt.Println(undefinedValue, strings.NoSuch("x"))
	sub.Missing()
	sub.private()
	bytes.TrimLeftFunc(nil, nil)
	nopkg.Call()
	var _ NoType
}

func main() { _, _ = valid, broken }
