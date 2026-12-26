// A case body that holds a switch of its own can still end in fallthrough.
// go vet clean; go run agrees with want.stdout.
package main

import "fmt"

func exprSwitch(n int, s string) (out []string) {
	switch n {
	case 0:
		switch s {
		case "a":
			out = append(out, "inner a")
			fallthrough
		case "b":
			out = append(out, "inner b")
		}
		fallthrough
	case 1:
		out = append(out, "one")
	default:
		out = append(out, "default")
	}
	return out
}

func condSwitch(n int) (out []string) {
	switch {
	case n > 1:
		if n > 2 {
			switch {
			case n > 3:
				out = append(out, ">3")
			}
		}
		fallthrough
	case n > 0:
		func() {
			switch n {
			case 4:
				out = append(out, "in a closure")
			}
		}()
		fallthrough
	default:
		out = append(out, "default")
	}
	return out
}

func main() {
	fmt.Println(exprSwitch(0, "a"), exprSwitch(0, "b"), exprSwitch(0, "c"), exprSwitch(1, "a"), exprSwitch(2, "a"))
	fmt.Println(condSwitch(4), condSwitch(3), condSwitch(1), condSwitch(0))
}
