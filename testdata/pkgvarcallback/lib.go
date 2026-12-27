// Package pkgvarcallback keeps script functions in host values that package
// variables hold.
package pkgvarcallback

import (
	"fmt"
	"strings"
	"sync"
	"text/template"
)

type buf struct{ n int }

var (
	pool    = sync.Pool{New: func() any { return &buf{n: 7} }}
	poolPtr = &sync.Pool{New: func() any { return new([]byte) }}
	tmpl    = template.Must(template.New("t").Funcs(template.FuncMap{
		"double": func(n int) int { return 2 * n },
	}).Parse("{{double .}}"))
)

// Use calls each of them.
func Use() string {
	var sb strings.Builder
	if err := tmpl.Execute(&sb, 21); err != nil {
		return err.Error()
	}
	return fmt.Sprintf("%d %d %s", pool.Get().(*buf).n, len(*poolPtr.Get().(*[]byte)), sb.String())
}
