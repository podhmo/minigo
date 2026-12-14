package main

import (
	"fmt"
	"os"
	"syscall"
)

func main() {
	p, err := os.Executable()
	fmt.Println(p != "", err == nil)
	var attr syscall.SysProcAttr
	attr.Setpgid = true
	fmt.Printf("%T %v\n", attr, attr.Setpgid)
}
