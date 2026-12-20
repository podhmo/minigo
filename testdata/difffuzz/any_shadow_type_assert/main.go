package main

import "fmt"

type any interface{}

func main() {
	_, ok := any(fmt.Sprintf).(func(string, ...any) string)
	fmt.Println(ok)
}
