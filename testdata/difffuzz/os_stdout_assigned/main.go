// fmt.Print writes to the file assigned to os.Stdout.
package main

import (
	"fmt"
	"io"
	"os"
)

func capt(f func()) string {
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	f()
	w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	return string(b)
}
func main() {
	fmt.Printf("%q\n", capt(func() { fmt.Print("a"); fmt.Println("b"); fmt.Printf("%d", 3); fmt.Fprint(os.Stdout, "z") }))
	fmt.Printf("%q\n", capt(func() { println2("x") }))
	f, _ := os.CreateTemp("", "x")
	defer os.Remove(f.Name())
	old := os.Stdout
	os.Stdout = f
	fmt.Print("hello")
	os.Stdout = old
	b, _ := os.ReadFile(f.Name())
	fmt.Printf("%q\n", b)
}
func println2(a ...any) { fmt.Println(a...) }
func init() {
	old := os.Stdout
	os.Stdout = nil
	_, err := fmt.Println("lost")
	os.Stdout = old
	fmt.Println(err)
	p := &os.Stdout
	f, _ := os.CreateTemp("", "x")
	*p = f
	fmt.Print("viaptr")
	*p = old
	b, _ := os.ReadFile(f.Name())
	fmt.Println(string(b))
	os.Remove(f.Name())
}
