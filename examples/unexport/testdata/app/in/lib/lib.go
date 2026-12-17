// Package lib exercises the rename rules.
package lib

import (
	"fmt"

	"github.com/other/ext"
)

// Used is used by main.
func Used() int { return Unused() + Counter }

// Unused is only used inside lib.
func Unused() int { return 1 }

// HTTPClient is only reachable through NewClient, which nobody calls.
type HTTPClient struct{ Name string }

// NewClient makes an HTTPClient.
func NewClient() *HTTPClient { return &HTTPClient{Name: "x"} }

// Config keeps its name: Load returns it and main calls Load.
type Config struct{ Timeout Duration }

// Duration is mentioned by Config's exported field.
type Duration int

// Load is used by main.
func Load() Config { return Config{} }

// Mode is an enum nobody outside uses.
type Mode int

const (
	ModeA Mode = iota
	ModeB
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

type Opts struct{ Size int }

// Size is both a const and a field name.
const Size = 3

// Key is used as a map key.
var Key = "k"

var (
	single = Opts{Size: Size}
	list   = []Opts{{Size: 1}, {Size: Size}}
	ptrs   = []*Opts{{Size: 2}}
	m      = map[string]int{Key: 1}
)

// Ambig is a key of a literal of a type from another module.
const Ambig = 1

var e = ext.Opts{Ambig: Ambig}

type Base struct{}

// Outer embeds Base.
type Outer struct{ Base }

//go:generate stringer -type=Color
type Color int

func use() {
	fmt.Println(single, list, ptrs, m, e, Outer{}, Color(0), Mode(0), ModeA, ModeB)
	for _, Unused := range []int{1} {
		_ = Unused
	}
}
