package main

import (
	"fmt"
	"math"
	"reflect"
)

func main() {
	var f float32
	var d float64
	var c complex64
	for _, x := range []float64{1, math.Inf(1), math.Inf(-1), math.NaN(), math.MaxFloat32, math.MaxFloat64, -math.MaxFloat64} {
		fmt.Println(x, reflect.ValueOf(&f).Elem().OverflowFloat(x), reflect.ValueOf(&d).Elem().OverflowFloat(x),
			reflect.ValueOf(&c).Elem().OverflowComplex(complex(x, 0)))
	}
}
