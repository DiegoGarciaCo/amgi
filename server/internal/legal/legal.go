// Package legal renders the public pages App Review asks for: the privacy
// policy, the terms and community guidelines, and a support page. They are
// served by the API itself so their URLs always match what the app collects.
package legal

import (
	"bytes"
	"embed"
	"html/template"
)

// Version identifies the current terms; bump Effective when the text changes.
const Version = "2026-11-29"

//go:embed templates/*.html
var files embed.FS

var pages = template.Must(template.New("legal").Funcs(template.FuncMap{
	// dict passes several values to a shared block: {{template "head" (dict "Title" "…" "Info" .)}}
	"dict": func(kv ...any) map[string]any {
		m := make(map[string]any, len(kv)/2)
		for i := 0; i+1 < len(kv); i += 2 {
			k, _ := kv[i].(string)
			m[k] = kv[i+1]
		}
		return m
	},
}).ParseFS(files, "templates/*.html"))

// Info fills in the pages.
type Info struct {
	AppName      string
	OrgName      string // who runs this server, e.g. "Grace Church"
	ContactEmail string
	SourceURL    string // AGPL: where the app's and server's source lives
	Effective    string
}

func (i Info) withDefaults() Info {
	if i.AppName == "" {
		i.AppName = "Study Together"
	}
	if i.OrgName == "" {
		i.OrgName = "the organization that runs this server"
	}
	if i.Effective == "" {
		i.Effective = Version
	}
	return i
}

// Render returns one page ("privacy", "terms" or "support") as HTML.
func Render(page string, info Info) ([]byte, error) {
	var buf bytes.Buffer
	err := pages.ExecuteTemplate(&buf, page+".html", info.withDefaults())
	return buf.Bytes(), err
}
