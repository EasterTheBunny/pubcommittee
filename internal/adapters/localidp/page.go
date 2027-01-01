package localidp

import (
	"bytes"
	"fmt"
	"html/template"
	"net/http"
)

const pageTitle = "Stand-in sign-in (local only)"

// pageLink is one principal on the picker: its label and the pick address.
type pageLink struct {
	Label string
	Href  string
}

// pageSource has no script and no external resources. html/template escapes
// the labels and the hrefs.
const pageSource = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>{{.Title}}</title>
</head>
<body>
<h1>{{.Title}}</h1>
<p>Pick a fake principal. No password is asked.</p>
<ul>
{{range .Links}}<li><a href="{{.Href}}">{{.Label}}</a></li>
{{end}}</ul>
</body>
</html>
`

// parsePage parses the picker template; New calls it once.
func parsePage() (*template.Template, error) {
	t, err := template.New("picker").Parse(pageSource)
	if err != nil {
		return nil, fmt.Errorf("localidp: picker template: %w", err)
	}
	return t, nil
}

// writePage renders the picker. It sets Cache-Control: no-store.
func writePage(w http.ResponseWriter, picker *template.Template, links []pageLink) {
	var buf bytes.Buffer
	data := struct {
		Title string
		Links []pageLink
	}{Title: pageTitle, Links: links}
	if err := picker.Execute(&buf, data); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}
