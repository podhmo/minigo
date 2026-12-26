package main

import (
	v1 "encoding/json"
	json "encoding/json/v2"
	"fmt"
	"strings"
)

func try(name string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Println(name, "PANIC", r)
		}
	}()
	f()
}

func main() {
	for _, src := range []string{`{"a":1}`, `[1]`, `"s"`, `{"a":"b"}`, `1`, `null`, `[null]`, `{}`, `[]`} {
		for _, un := range []bool{false, true} {
			dec := v1.NewDecoder(strings.NewReader(src))
			if un {
				dec.UseNumber()
			}
			var x any
			dec.Decode(&x)
			try(src, func() { b, err := json.Marshal(x); fmt.Println(src, un, string(b), err) })
			try(src, func() { b, err := json.Marshal(x, json.Deterministic(true)); fmt.Println(src, un, string(b), err) })
		}
	}
}
