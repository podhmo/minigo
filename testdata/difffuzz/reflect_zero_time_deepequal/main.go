// reflect.DeepEqual compares a time.Time with the one reflect.Zero makes.
package main

import (
	"fmt"
	"reflect"
	"time"
)

func main() {
	z := reflect.Zero(reflect.TypeOf(time.Time{})).Interface()
	fmt.Printf("%T %v\n", z, z)
	var a any = time.Time{}
	fmt.Println(a == z, reflect.DeepEqual(a, z), reflect.DeepEqual(z, z), reflect.DeepEqual(a, a), reflect.DeepEqual(time.Time{}, time.Time{}))
	var t time.Time
	fmt.Println(reflect.DeepEqual(t, z), reflect.DeepEqual(t, a), reflect.DeepEqual(&t, &time.Time{}))
	now := time.Now()
	fmt.Println(reflect.DeepEqual(now, now), reflect.DeepEqual(now, z))
}
