package main

import (
	"fmt"
	"io/fs"
	"reflect"
	"time"
)

const forever = 1e6 * time.Second
const big = 1e9 * time.Second
const cmp = time.Second > 1e3
const fromFloatConst = 0.5e3 * time.Millisecond

const k = 1e3

func f() time.Duration { return time.Second }

func main() {
	x := time.Second
	show := func(v any) { fmt.Printf("%T %v\n", v, v) }
	show(forever)
	show(big)
	show(cmp)
	show(fromFloatConst)
	show(1e3 * x)
	show(x * 1e3)
	show(x + 1.0)
	show(1.0 + x)
	show(x / 1e3)
	show(1e18 / x)
	show(x % 7.0)
	show(x == 1e9)
	show(1e9 == x)
	show(x != 1e9)
	show(x < 2e9)
	show(2e9 > x)
	show(k * x)
	show(k * f())
	show(1.5 * float64(x))
	show(time.March + 1.0)
	show(2.0 * time.March)
	show(time.March == 3.0)
	m := time.March
	show(m + 1.0)
	show(m == 3.0)
	show(m < 4.0)
	show(fs.ModeDir | 1.0)
	show(reflect.Int + 1.0)
	show(reflect.Int == 2.0)
	show(x * 'a')
	show(-1e3 * x)
	x *= 1e1
	show(x)
	x += 2.0
	show(x)
	x -= 1e3
	show(x)
	var arr [3]time.Duration
	arr[0] = 1e3 * time.Second
	show(arr[0])
	switch x := time.Second; x {
	case 1e9:
		show("ok")
	}
	show(min(x, 1e3))
	show(max(1e3*time.Second, x))
}
