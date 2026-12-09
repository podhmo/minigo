package main

import (
	"fmt"
	"time"
)

func main() {
	past := time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)
	future := time.Date(2100, time.January, 1, 0, 0, 0, 0, time.UTC)
	fmt.Println(time.Until(past) < 0)
	fmt.Println(time.Until(future) > 0)
}
