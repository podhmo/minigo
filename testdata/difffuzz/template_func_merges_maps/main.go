package main

import (
	"fmt"
	"os"
	"reflect"
	"text/template"
)

func merge(dst map[string]any, srcs ...map[string]any) any {
	for _, s := range srcs {
		for k, v := range s {
			if m, ok := v.(map[string]any); ok {
				if d, ok := dst[k].(map[string]any); ok {
					merge(d, m)
					continue
				}
			}
			dst[k] = v
		}
	}
	return dst
}

func rmerge(dst map[string]any, srcs ...map[string]any) any {
	for _, s := range srcs {
		deep(reflect.ValueOf(&dst).Elem(), reflect.ValueOf(s))
	}
	return dst
}

func deep(dst, src reflect.Value) {
	for _, k := range src.MapKeys() {
		se, de := src.MapIndex(k), dst.MapIndex(k)
		if de.IsValid() && se.Elem().Kind() == reflect.Map {
			deep(de.Elem(), se.Elem())
			dst.SetMapIndex(k, de)
			continue
		}
		dst.SetMapIndex(k, se)
	}
}

func main() {
	fm := template.FuncMap{"merge": merge, "rmerge": rmerge, "dict": func(v ...any) map[string]any {
		d := map[string]any{}
		for i := 0; i < len(v); i += 2 {
			d[v[i].(string)] = v[i+1]
		}
		return d
	}}
	for _, n := range []string{"merge", "rmerge"} {
		d := map[string]any{
			"dst": map[string]any{"a": "one", "d": map[string]any{"f": 5}, "g": []int{8, 9}},
			"s1":  map[string]any{"b": 2, "d": map[string]any{"e": "four"}, "h": []int{1}},
			"s2":  map[string]any{"h": 10}}
		err := template.Must(template.New("").Funcs(fm).Parse("{{"+n+" .dst .s1 .s2}}\n")).Execute(os.Stdout, d)
		fmt.Println(err, d)
		e := map[string]any{"a": "one", "b": 2, "d": map[string]any{"e": "four", "f": 5}, "g": []int{8, 9}, "h": 10}
		fmt.Println(reflect.DeepEqual(e, d["dst"]))
		for k := range e {
			if x := d["dst"].(map[string]any)[k]; !reflect.DeepEqual(e[k], x) {
				fmt.Printf("%s %#v %T\n", k, x, x)
			}
		}
		err = template.Must(template.New("").Funcs(fm).Parse(`{{$t := dict}}{{$one := dict "foo" (dict "bar" "baz") "q" true}}{{$two := dict "foo" (dict "bar" "baz2") "q" false}}{{$_ := `+n+` $t $one}}{{$_ := `+n+` $t $two}}{{$t}} {{$one}} {{$two}}
`)).Execute(os.Stdout, nil)
		fmt.Println(err)
	}
}
