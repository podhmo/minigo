// Types of the packages runtime and time in declarations of a program.
package main

import (
	"fmt"
	"runtime"
	"strings"
	"time"
)

type stack struct {
	frames *runtime.Frames
	last   runtime.Frame
}

func next(f *runtime.Frames) (_ runtime.Frame, more bool) { return f.Next() }

func funcOf() *runtime.Func {
	pc, _, _, _ := runtime.Caller(0)
	return runtime.FuncForPC(pc)
}

type clock struct {
	timer  *time.Timer
	ticker *time.Ticker
}

func main() {
	pc := make([]uintptr, 10)
	s := stack{frames: runtime.CallersFrames(pc[:runtime.Callers(1, pc)])}
	s.last, _ = next(s.frames)
	fmt.Println(s.last.Function, s.last.Line, strings.HasSuffix(s.last.File, "main.go"))
	var z runtime.Frame
	fmt.Println(z.Line, z.Function == "")
	fmt.Printf("%T %T %T\n", z, s.frames, funcOf())
	fmt.Println(funcOf().Name())

	fired := make(chan bool, 1)
	c := clock{time.AfterFunc(time.Millisecond, func() { fired <- true }), time.NewTicker(time.Hour)}
	fmt.Println(<-fired)
	c.ticker.Stop()
	fmt.Printf("%T %T\n", c.ticker, c.timer)
	fmt.Println(c.timer.Stop())
	c.timer = time.AfterFunc(time.Hour, func() {})
	fmt.Println(c.timer.Stop(), c.timer.Stop())
}

func init() {
	try := func(name string, f func()) {
		defer func() { fmt.Println(name, recover()) }()
		f()
	}
	var k time.Ticker
	var t time.Timer
	try("Ticker.Stop", k.Stop)
	try("Ticker.Reset", func() { k.Reset(time.Second) })
	try("Timer.Stop", func() { t.Stop() })
	try("Timer.Reset", func() { t.Reset(time.Second) })
}
