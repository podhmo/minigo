package storybook

import (
	"html/template"
	"net/url"
	"strings"
)

func embeddedGridURL(src, w, view string) string {
	sep := "?"
	if strings.Contains(src, "?") {
		sep = "&"
	}
	src += sep + "embed=1"
	if w != "" {
		src += "&w=" + url.QueryEscape(w)
	}
	if view != "" {
		src += "&view=" + url.QueryEscape(view)
	}
	return src
}

// gridTmpl lays one render function's stories side by side, so a CSS or
// template edit can be checked against every data state at once. Each
// variant is an iframe at the chosen width (?w=, flexible when unset).
var gridTmpl = template.Must(template.New("grid").Parse(`<!doctype html>
<html><head><meta charset="utf-8"><meta name="color-scheme" content="light dark"><link rel="icon" href="data:,"><title>{{.Name}} variants</title>{{if .ScriptTag}}{{.ScriptTag}}{{end}}
<style>` + chromeTokens + `
body { margin: 0; display: flex; flex-direction: column; height: 100vh; height: 100dvh; font-family: system-ui, sans-serif; background: var(--bg); color: var(--text); }
header { display: flex; gap: .875rem; align-items: baseline; padding: .5rem .875rem; background: var(--surface); border-bottom: 1px solid var(--border); }
header .back { color: var(--text-muted); text-decoration: none; font-size: .85rem; }
header .back:hover { color: var(--accent); }
header strong { font-size: .85rem; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
header .count { font-size: .74rem; color: var(--text-muted); }
header .viewport { margin-inline-start: auto; }
.viewport { display: flex; gap: .25rem; font-size: .78rem; }
.viewport a { padding: .2rem .4rem; text-align: center; color: var(--text-muted); text-decoration: none; background: var(--surface); border: 1px solid var(--border); border-radius: 6px; }
.viewport a:hover { color: var(--accent); border-color: var(--accent); }
.viewport a.active { color: var(--accent); background: var(--accent-soft); border-color: var(--accent); font-weight: 600; }
.row { flex: 1; display: flex; gap: .875rem; overflow-x: auto; padding: .875rem; }
figure { flex: 1 1 0; min-width: 0; margin: 0; display: flex; flex-direction: column; background: var(--surface); border: 1px solid var(--border); border-radius: 8px; overflow: hidden; }
figure.sized { flex: none; }
figcaption { display: flex; align-items: center; gap: .5rem; padding: .35rem .6rem; font-size: .72rem; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; border-bottom: 1px solid var(--border-muted); }
figcaption .name { color: var(--text); text-decoration: none; font-weight: 600; }
figcaption .name:hover { color: var(--accent); text-decoration: underline; }
figcaption .open { margin-inline-start: auto; color: var(--text-muted); text-decoration: none; font-family: system-ui, sans-serif; }
figcaption .open:hover { color: var(--accent); }
figure iframe { flex: 1; border: 0; width: 100%; }
</style></head>
<body>
<header><a class="back" href="{{.Index}}{{if .View}}?view={{.View}}{{end}}"{{if .IndexTarget}} target="{{.IndexTarget}}"{{end}}>&#8592; index</a><strong>{{.Name}}</strong><span class="count">{{len .Stories}} variants</span>
{{if not .Embedded}}<div class="viewport">{{range .Widths}}<a href="?w={{.}}{{if $.View}}&view={{$.View}}{{end}}"{{if eq . $.W}} class="active"{{end}}>{{if .}}{{.}}px{{else}}flex{{end}}</a>{{end}}</div>{{end}}
</header>
<div class="row">
{{range .Stories}}<figure{{if $.W}} class="sized"{{end}}><figcaption><a class="name" href="{{$.Index}}?s={{.Key}}{{if $.View}}&view={{$.View}}{{end}}"{{if $.IndexTarget}} target="{{$.IndexTarget}}"{{end}} title="open {{.Name}} in the index">{{.Name}}</a><a class="open" href="{{.Href}}" target="_blank" title="open this story in its own tab">&#8599;</a></figcaption><iframe src="{{.Href}}"{{if $.W}} style="width: {{$.W}}px"{{end}}></iframe></figure>
{{end}}</div>
<script>(function(){
  // The export writes one static page per grid; ?w= still reaches it
  // through the iframe src the index builds, so apply it client-side.
  var params=new URL(location.href).searchParams;
  if(params.get('embed')==='1'){var vp=document.querySelector('header .viewport');if(vp){vp.hidden=true}}
  var view=params.get('view')||'';
  if(view){
    // Static grid files cannot render a per-mode link target. Carry the
    // mode arriving on the iframe URL into the index-bound links; live
    // grids already render it server-side, making this a no-op there.
    [].forEach.call(document.querySelectorAll('header .back,figcaption .name,header .viewport a'),function(a){
      var href=a.getAttribute('href')||'';
      var u=new URL(href,location.href);
      u.searchParams.set('view',view);
      a.setAttribute('href',href.split('?')[0]+u.search);
    });
  }
  var w=params.get('w')||'';
  if(!w){return}
  [].forEach.call(document.querySelectorAll('figure'),function(f){
    f.classList.add('sized');
    f.querySelector('iframe').style.width=w+'px';
  });
  [].forEach.call(document.querySelectorAll('.viewport a'),function(a){
    var href=new URL(a.getAttribute('href')||'',location.href);
    a.classList.toggle('active',(href.searchParams.get('w')||'')===w);
  });
})();</script>
</body></html>
`))
