// Only one pointer hop carries methods: a **P, nil or not, has none.
package main

import "fmt"

type P struct{}

func (*P) Error() string { return "p" }
func (P) M()             {}

func main() {
	p := &P{}
	pp := &p
	_, a := any(p).(error)
	_, b := any(pp).(error)
	_, c := any(pp).(interface{ M() })
	var np **P
	_, d := any(np).(error)
	fmt.Println(a, b, c, d)
	switch any(pp).(type) {
	case error:
		fmt.Println("error")
	case **P:
		fmt.Println("**P")
	}
	fmt.Println(fmt.Sprintf("%v", pp) == "p")
}
