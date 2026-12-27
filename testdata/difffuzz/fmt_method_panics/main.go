// A panic inside String and Format.
package main

import "fmt"

type T struct{ S string }

func (t *T) String() string { panic("boo" + t.S) }

type F struct{}

func (F) Format(f fmt.State, r rune) { panic("ff") }
func main()                          { fmt.Println(&T{}, []*T{{"x"}}, F{}); var t *T; fmt.Println(t); fmt.Printf("%d\n", F{}) }
