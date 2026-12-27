// T{} of type T time.Time equals the converted zero value.
package main

import (
	"fmt"
	"time"
)

type TS time.Time

func main() {
	var z TS
	fmt.Println(z == TS(time.Time{}))
	fmt.Println(TS{} == TS{})
	fmt.Println(z == TS{})
	t := TS{}
	fmt.Println(time.Time(t).IsZero(), time.Time(t) == time.Time{}, time.Time(TS{}) == time.Time(z))
	z = TS(time.Now())
	fmt.Println(z == TS{})
	u := z
	fmt.Println(u == z)
}
