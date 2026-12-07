// Package experimentalhost is the compiled host boundary for the
// experimental storybook lane. The interpreted stories stay thin while
// this package stands in for a framework or dependency graph that should
// not be interpreted by minigo.
package experimentalhost

import (
	"html/template"
	"strings"
)

// RenderUserCard renders one self-contained experimental page. A real
// consumer boundary can construct its framework application here instead;
// the important part is that the script-visible API is small and compiled.
func RenderUserCard(name, role string) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8"><link rel="stylesheet" href="/static/experimental.css"><title>experimental user</title></head><body><main class="experimental-card">`)
	b.WriteString(`<p class="eyebrow">experimental</p><h1>`)
	b.WriteString(template.HTMLEscapeString(name))
	b.WriteString(`</h1><p class="role">`)
	b.WriteString(template.HTMLEscapeString(role))
	b.WriteString(`</p><p>This page comes through the compiled host boundary.</p></main></body></html>`)
	return b.String()
}
