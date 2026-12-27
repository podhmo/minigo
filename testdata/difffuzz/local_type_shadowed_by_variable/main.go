// doc := doc{} with a local type doc.
package main

import "fmt"

type G struct{ A int }

func main() {
	type doc struct{ A int }
	doc2 := doc{1}
	{
		doc := doc{3}
		fmt.Println(doc)
	}
	func() { doc := doc{4}; fmt.Println(doc) }()
	G := G{5}
	fmt.Println(doc2, G)
	func() { x := doc{4}; fmt.Println(x) }()
	{
		doc := []doc{{7}}
		fmt.Println(doc)
	}
}
