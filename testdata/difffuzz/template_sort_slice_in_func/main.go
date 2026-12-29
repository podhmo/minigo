package main

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"text/template"
)

type V struct{ n int }

func (v *V) Compare(o *V) int { return v.n - o.n }
func (v V) Get() int          { return v.n }

type T struct{ A string }

func keys(ds ...map[string]any) []string {
	k := []string{}
	for _, d := range ds {
		for key := range d {
			k = append(k, key)
		}
	}
	return k
}

func strslice(v interface{}) []string {
	switch v := v.(type) {
	case []string:
		return v
	case []interface{}:
		return nil
	}
	return nil
}

func main() {
	fm := template.FuncMap{
		"mk":     func(n int) *V { return &V{n} },
		"mke":    func(n int) (*V, error) { return &V{n}, nil },
		"kindOf": func(x any) string { return reflect.ValueOf(x).Kind().String() },
		"dict": func(v ...any) map[string]any {
			d := map[string]any{}
			for i := 0; i < len(v); i += 2 {
				d[fmt.Sprint(v[i])] = v[i+1]
			}
			return d
		},
		"keys": keys,
		"sortAlpha": func(l any) []string {
			k := reflect.Indirect(reflect.ValueOf(l)).Kind()
			switch k {
			case reflect.Slice, reflect.Array:
				a := strslice(l)
				s := sort.StringSlice(a)
				s.Sort()
				return s
			}
			return nil
		},
	}
	run := func(s string, d any) {
		t, err := template.New("x").Funcs(fm).Parse(s)
		if err != nil {
			fmt.Println(err)
			return
		}
		if err := t.Execute(os.Stdout, d); err != nil {
			fmt.Print(err)
		}
		fmt.Println()
	}
	run(`{{kindOf .}}`, T{})
	run(`{{mk 1 | (mk 3).Compare}}`, nil)
	run(`{{mke 1 | (mke 3).Compare}}`, nil)
	run(`{{(mk 3).Compare (mk 2)}} {{(mk 3).Get}}`, nil)
	run(`{{ dict "foo" 1 "bar" 2 | keys | sortAlpha }}`, nil)
	run(`{{ dict | keys }}`, nil)
	l := []string{"foo", "bar"}
	s := sort.StringSlice(l)
	s.Sort()
	fmt.Println(s, l)
}
