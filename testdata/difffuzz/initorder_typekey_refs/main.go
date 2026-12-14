package main

import "fmt"

type term struct{}
type termlist []*term
type typeSet struct{ terms termlist }
type iface struct{ tset *typeSet }

var emptyInterface = iface{tset: &topTypeSet}
var allTermlist = termlist{new(term)}
var topTypeSet = typeSet{terms: allTermlist}

var keyedMap = map[string]bool{mapKey: true}
var keyedNested = []map[string]bool{{nestedKey: true}}
var mapKey = "k"
var nestedKey = "n"

// The method name collides with the type name in new(term). Initialization
// dependencies must not treat either that type argument or composite-literal
// field keys as value references.
func (t *term) term() *typeSet { return emptyInterface.tset }

func main() {
	fmt.Println(emptyInterface.tset.terms[0] != nil)
	fmt.Println(keyedMap["k"], keyedNested[0]["n"])
}
