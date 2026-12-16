package publicdoc

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"net/http"
	"path"
	"strconv"
	"strings"
)

//go:embed assets/doc.css assets/mark.svg assets/fonts/*.woff2
var assetFS embed.FS

type asset struct {
	body        []byte
	contentType string
}

var (
	// assetsByPath holds the served files by their published name,
	// "<hash>.<ext>": a changed file gets a new name, so each can be cached
	// for good.
	assetsByPath = map[string]asset{}
	// assetNames maps a source name ("doc.css") to its published path.
	assetNames = map[string]string{}
)

func addAsset(name string, body []byte) {
	sum := sha256.Sum256(body)
	ext := path.Ext(name)
	published := hex.EncodeToString(sum[:8]) + ext
	types := map[string]string{".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".woff2": "font/woff2"}
	assetsByPath[published] = asset{body: body, contentType: types[ext]}
	assetNames[name] = "/doc/assets/" + published
}

func init() {
	fonts, err := assetFS.ReadDir("assets/fonts")
	if err != nil {
		panic(err)
	}
	css, err := assetFS.ReadFile("assets/doc.css")
	if err != nil {
		panic(err)
	}
	// The stylesheet names the fonts by their published paths, so it is
	// built (and hashed) after them.
	for _, f := range fonts {
		b, err := assetFS.ReadFile("assets/fonts/" + f.Name())
		if err != nil {
			panic(err)
		}
		addAsset(f.Name(), b)
		css = []byte(strings.ReplaceAll(string(css), "url(fonts/"+f.Name()+")", "url("+assetNames[f.Name()]+")"))
	}
	addAsset("doc.css", css)
	mark, err := assetFS.ReadFile("assets/mark.svg")
	if err != nil {
		panic(err)
	}
	addAsset("mark.svg", mark)
	// The 404 names the stylesheet and icon by their published paths, so it
	// is rendered once they are known.
	notFoundPage = renderNotFound()
}

// assetPath is the published path of a source asset.
func assetPath(name string) string { return assetNames[name] }

// serveAsset serves one asset; unknown names are the page 404.
func serveAsset(w http.ResponseWriter, r *http.Request) {
	a, ok := assetsByPath[r.PathValue("file")]
	if !ok {
		(&Handler{}).notFound(w)
		return
	}
	h := w.Header()
	h.Set("Content-Type", a.contentType)
	h.Set("Content-Length", strconv.Itoa(len(a.body)))
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(a.body)
	}
}
