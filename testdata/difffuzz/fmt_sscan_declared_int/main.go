package main

import (
	"fmt"
	"slices"
)

func goversion(tags []string) (int, error) {
	for _, tag := range slices.Backward(tags) {
		var version int
		if _, err := fmt.Sscanf(tag, "go1.%d", &version); err != nil {
			continue
		}
		return version, nil
	}
	return 0, fmt.Errorf("none")
}

type minor int
type release minor

func main() {
	v, err := goversion([]string{"go1.1", "go1.27"})
	fmt.Printf("%T %v %v\n", v, v, err)
	var r release
	_, err = fmt.Sscanf("go1.27", "go1.%d", &r)
	fmt.Println(r == 27, err)
}
