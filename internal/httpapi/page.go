package httpapi

import (
	"html/template"
	"io"

	"github.com/controltower127/controltower127/web"
)

// page renders the embedded bootstrap view. The disclosure strings come from the
// bridge's catalogue (transport.Public), so the page cannot show wording the
// bridge does not also serve — the gate compares them byte for byte.
type page struct {
	Version string
	Device  string
	tmpl    *template.Template
}

func mustPage() *template.Template {
	return template.Must(template.ParseFS(web.FS, "index.html"))
}

func (p *page) render(w io.Writer, d pageData) error {
	return p.tmpl.Execute(w, d)
}
