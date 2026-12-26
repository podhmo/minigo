package logformat

import (
	"errors"
	"testing"
	"time"
)

type point struct {
	X    int
	Tags []string
	next *point
	m    map[string]int
}

type level int

func (level) String() string { return "high" }

func TestFormat(t *testing.T) {
	p := point{1, []string{"a"}, nil, map[string]int{"x": 1}}
	t.Logf("%v %+v %T", p, p, p)
	t.Logf("%#v", p)
	t.Logf("%s %d %q %8.3f|%-5s|", level(2), level(2), []string{"a"}, 3.14159, "ab")
	t.Log(p, &p, level(1), errors.New("e"), nil, time.Second, []level{1}, [2]int{1, 2})
	var err error
	var next *point
	t.Logf("%v %v %+v", err, next, struct{ V any }{p})
	args := []any{p, level(1)}
	t.Logf("%v|%v", args...)
	t.Log(args...)
	t.Log()
	t.Error(p)
	t.Errorf("got %v, want %v", p, level(1))
	t.Fatal(level(1))
}

func TestSkip(t *testing.T) { t.Skipf("%v", level(1)) }
