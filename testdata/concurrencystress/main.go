// Package main contains shared-engine-safe stress fixtures. Every invocation
// owns its mutable state; no fixture prints or modifies a package global.
package main

import (
	"bytes"
	"math/big"
	"reflect"
	"sort"
	"sync"
	"text/template"
	"unsafe"
)

const width = 3

type vector [width]int

func (v vector) Total() int { return v[0] + v[1] + v[2] }

type totaler interface{ Total() int }

// ArrayTypes combines nonliteral/nested lengths, reflection and interface
// dispatch. Each new engine makes the first concurrent calls start cold.
func ArrayTypes() int {
	v := vector{1, 2, 3}
	var value totaler = v
	var nested [width][width + 1]int
	ellipsis := [...]int{1, 2, 3}
	return value.Total() + reflect.TypeOf(v).Len() + len(nested[0]) + len(ellipsis)
}

// SyncReentry invokes script closures through two synchronous host APIs.
func SyncReentry() int {
	var once sync.Once
	n := 0
	once.Do(func() { n++ })
	once.Do(func() { n++ })
	values := []int{3, 1, 2}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	return n + values[0]
}

// FuncMap keeps both the template and its output local to one invocation.
func FuncMap() string {
	t := template.Must(template.New("stress").Funcs(template.FuncMap{
		"sum": func(a, b int) int { return a + b },
	}).Parse("{{sum 2 4}}"))
	var out bytes.Buffer
	if err := t.Execute(&out, nil); err != nil {
		panic(err)
	}
	return out.String()
}

type level int

func (l level) Label() string { return "level" }

// These outlive the Call that initializes the package: a later Call has to
// run them in its own process.
var (
	labelFunc   = reflect.ValueOf(func() string { return "func" })
	labelValue  = reflect.ValueOf(level(1))
	labelMethod = reflect.TypeOf(level(1)).Method(0)
)

// Reflect calls script functions through reflect values of this Call and
// through values an earlier Call built.
func Reflect() string {
	m, _ := reflect.TypeOf(level(0)).MethodByName("Label")
	local := m.Func.Call([]reflect.Value{reflect.ValueOf(level(3))})[0].String()
	return local +
		"," + labelFunc.Call(nil)[0].String() +
		"," + labelValue.Method(0).Call(nil)[0].String() +
		"," + labelMethod.Func.Call([]reflect.Value{labelValue})[0].String()
}

// StringData fills the engine's table of string backings from several
// goroutines of one Call.
func StringData() int {
	var wg sync.WaitGroup
	counts := make([]int, 4)
	for g := range counts {
		wg.Go(func() {
			for i := range 50 {
				s := string(rune('a'+g)) + string(rune('0'+i))
				counts[g] += len(unsafe.String(unsafe.StringData(s), len(s)))
			}
		})
	}
	wg.Wait()
	return counts[0] + counts[1] + counts[2] + counts[3]
}

// ColdInit reaches an interpreted package through a method: the first
// callers of a new engine meet its initializer running.
func ColdInit() string {
	return new(big.Int).SetUint64(1<<64 - 1).String()
}
