// Package lib exercises the rename rules.
package lib

import (
	"fmt"

	"github.com/other/ext"
)

// Used is used by main.
func Used() int { return unused() + Counter }

// unused is only used inside lib.
func unused() int { return 1 }

// httpClient is only reachable through NewClient, which nobody calls.
type httpClient struct{ Name string }

// newClient makes an HTTPClient.
func newClient() *httpClient { return &httpClient{Name: "x"} }

// Config keeps its name: Load returns it and main calls Load.
type Config struct{ Timeout Duration }

// Duration is mentioned by Config's exported field.
type Duration int

// Load is used by main.
func Load() Config { return Config{} }

// mode is an enum nobody outside uses.
type mode int

const (
	modeA mode = iota
	modeB
)

// Level keeps its name through Leveled, so its values do too.
type Level int

const (
	LevelLow Level = iota
	LevelHigh
)

// Leveled is used by main.
func Leveled() Level { return LevelLow }

var value = 1

// Value collides with value.
func Value() int { return value }

// New would shadow the builtin.
func New() {}

// Type would be a keyword.
func Type() {}

// Counter is captured by a local in Capture.
var Counter = 1

func Capture() int {
	counter := 2
	return counter + Counter
}

type opts struct{ Size int }

// size is both a const and a field name.
const size = 3

// key is used as a map key.
var key = "k"

var (
	single = opts{Size: size}
	list   = []opts{{Size: 1}, {Size: size}}
	ptrs   = []*opts{{Size: 2}}
	m      = map[string]int{key: 1}
)

// Ambig is a key of a literal of a type from another module.
const Ambig = 1

var e = ext.Opts{Ambig: Ambig}

type Base struct{}

// outer embeds Base.
type outer struct{ Base }

//go:generate stringer -type=Color
type Color int

func use() {
	fmt.Println(single, list, ptrs, m, e, outer{}, Color(0), mode(0), modeA, modeB)
	for _, Unused := range []int{1} {
		_ = Unused
	}
}
