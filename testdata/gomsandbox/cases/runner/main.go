package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "-selftest" {
		fmt.Fprintln(os.Stderr, "usage: runner -selftest")
		os.Exit(2)
	}
	cmd := exec.Command("/bin/sh", "-c", "printf 'ok\\n'")
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	fmt.Printf("err=%v out=%q\n", err, out.String())
}
