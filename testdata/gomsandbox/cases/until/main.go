package main

import (
	"fmt"
	"math"
	"os"
	"time"
)

func main() {
	args := os.Args[1:]
	now := time.Now()
	if len(args) >= 2 && args[0] == "-now" {
		var err error
		now, err = time.Parse(time.DateOnly, args[1])
		if err != nil {
			panic(err)
		}
		args = args[2:]
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for _, s := range args {
		t, err := time.ParseInLocation(time.DateOnly, s, now.Location())
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		n := int(math.Round(t.Sub(today).Hours() / 24))
		if n >= 0 {
			fmt.Printf("%s: %d days left\n", s, n)
		} else {
			fmt.Printf("%s: %d days ago\n", s, -n)
		}
	}
}
