package main

import (
	"encoding/json"
	"fmt"
	"sort"
)

func walk(x any, d int) {
	switch x := x.(type) {
	case map[string]any:
		ks := []string{}
		for k := range x {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			fmt.Println(d, k)
			walk(x[k], d+1)
		}
	case []any:
		for _, e := range x {
			walk(e, d+1)
		}
	default:
		fmt.Printf("%T %v\n", x, x)
	}
}

func main() {
	var x any
	fmt.Println(json.Unmarshal([]byte(`{"z":{"a":[1,"b",{"c":true}]},"n":null,"z2":{},"z":{"k":2}}`), &x))
	walk(x, 0)
	m := x.(map[string]any)
	m["new"] = 3
	m["z"].(map[string]any)["k"] = []int{1}
	b, err := json.Marshal(x)
	fmt.Println(string(b), err)
	b, _ = json.MarshalIndent(m, "", " ")
	fmt.Println(string(b), len(m))
	delete(m, "z")
	fmt.Println(m, m["nope"] == nil)
	_, isInt := m["new"].(int)
	_, isAny := x.(map[any]any)
	_, isStr := x.(map[string]string)
	fmt.Println(isInt, isAny, isStr)
	json.Unmarshal([]byte(`{"n":5}`), &m)
	fmt.Println(m)
	json.Unmarshal([]byte(`{"q":6}`), &x)
	fmt.Println(x)
	var s []any
	json.Unmarshal([]byte(`[{"a":1}]`), &s)
	fmt.Printf("%T %#v\n", s[0], s)
	bad := json.Unmarshal([]byte(`{"a":1`), &x)
	fmt.Println(bad, x)
	defer func() { fmt.Println(recover()) }()
	_ = x.(map[string]string)
}
