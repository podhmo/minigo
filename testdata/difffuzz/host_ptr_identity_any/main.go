// any(p) == any(p) for pointers to host structs, script values and pointers
// to pointers.
package main

import (
	"bytes"
	"fmt"
	"sync"
	"time"
)

func main() {
	tm := time.Time{}
	p := &tm
	fmt.Println(any(p) == any(p))
	q := new(time.Time)
	fmt.Println(any(q) == any(q), any(q) == any(p))
	var b bytes.Buffer
	fmt.Println(any(&b) == any(&b))
	var m sync.Mutex
	fmt.Println(any(&m) == any(&m))
	var t2 = time.Now()
	fmt.Println(any(&t2) == any(&t2))
	var i int
	fmt.Println(any(&i) == any(&i))
	pp := &p
	fmt.Println(any(pp) == any(pp), any(*pp) == any(p))
}
