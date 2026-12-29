// A literal of a struct from net or text/template sets its fields.
package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"text/template"
)

func main() {
	s := []net.Interface{{Index: 1, Name: "test0", HardwareAddr: net.HardwareAddr{1, 2}}, {}}
	s[1].Name = "x"
	t := s[0]
	t.Name = "y"
	for _, i := range s {
		fmt.Println(i.Index, i.Name, i.HardwareAddr, len(i.HardwareAddr), i.Flags)
	}
	fmt.Println(t.Name)
	p := &net.Interface{MTU: 3}
	p.MTU++
	fmt.Println(p.MTU, net.Interface{2, 3, "n", nil, net.FlagUp}.Name)
	var err error = template.ExecError{Name: "a", Err: io.EOF}
	var ee template.ExecError
	fmt.Println(errors.As(fmt.Errorf("w: %w", err), &ee), ee.Name, errors.Is(err, io.EOF))
}
