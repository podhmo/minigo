package main

import "fmt"

// Taking the elements out of a map one by one, each with a range loop of its
// own, must not cost time proportional to the size of the map each time.
func main() {
	const n = 100000
	m := map[int]int{}
	for i := range n {
		m[i] = i
	}
	sum, steps := 0, 0
	for len(m) > 0 {
		for k, v := range m {
			sum += v
			steps++
			delete(m, k)
			if steps%10 == 0 && k < n {
				m[n+steps] = 1
			}
			break
		}
	}
	fmt.Println(steps > n, sum > 0, len(m))

	// entries removed before their turn are not produced, also when the
	// map shrinks a lot during the loop
	for i := range 1000 {
		m[i] = i
	}
	seen := 0
	for k := range m {
		seen++
		for i := range 1000 {
			if i != k {
				delete(m, i)
			}
		}
	}
	fmt.Println(seen, len(m))

	for i := range 100 {
		m[i] = i
	}
	seen = 0
	for range m {
		seen++
		clear(m)
	}
	fmt.Println(seen, len(m))
}
