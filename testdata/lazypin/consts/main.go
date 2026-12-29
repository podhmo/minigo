// Package consts uses the constants of other packages.
package consts

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/podhmo/minigo/testdata/lazypin/kindlen"
	"github.com/podhmo/minigo/testdata/lazypin/kinds"
)

// Uses that need the value alone.

const local = kinds.Untyped + 1

func Read() int { return kinds.Untyped }

func Derived() int { return local }

func Convert() int { return int(kinds.B) }

func Switch() int {
	switch k := kinds.B; k {
	case kinds.A:
		return 1
	case kinds.B:
		return 2
	}
	return 3
}

func Key() int { return map[kinds.Kind]int{kinds.A: 5}[kinds.A] }

func Loop() (n int) {
	for range 100 {
		n += kinds.Untyped
	}
	return n
}

func Goroutine() int {
	ch := make(chan int)
	go func() { ch <- kinds.Untyped }()
	return <-ch
}

// Uses that run a method of the constant's type.

type named interface{ String() string }

func Method() string { return kinds.A.String() }

func MethodOfVariable() string { k := kinds.B; return k.String() }

func MethodValue() string { f := kinds.A.String; return f() }

func MethodExpr() string { return kinds.Kind.String(kinds.B) }

func Interface() string { var s named = kinds.A; return s.String() }

func Assertion() string { var v any = kinds.B; return v.(named).String() }

func Sprint() string { return fmt.Sprint(kinds.A) }

func SprintNested() string { return fmt.Sprintf("%v", []kinds.Kind{kinds.A, kinds.B}) }

func Fprint() string {
	var b strings.Builder
	fmt.Fprint(&b, kinds.B)
	return b.String()
}

func Marshal() string {
	b, err := json.Marshal(map[string]kinds.Kind{"k": kinds.A})
	if err != nil {
		return err.Error()
	}
	return string(b)
}

func MethodInGoroutine() string {
	ch := make(chan string)
	go func() { ch <- kinds.A.String() }()
	return <-ch
}

// Mixed reads constants while other goroutines cause the initialization.
func Mixed() int {
	total := make(chan int)
	for i := range 8 {
		go func() {
			if i%2 == 1 {
				total <- len(kinds.A.String())
				return
			}
			total <- Loop()
		}()
	}
	n := 0
	for range 8 {
		n += <-total
	}
	return n
}

// A constant that the const-only initializer cannot bind.

func NeedsVariable() int { return kindlen.N }
