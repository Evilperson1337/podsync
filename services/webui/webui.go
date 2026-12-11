// Package webui serves the new Podsync interface: the shell page, its modules, and the
// design-system components, all embedded in the binary. There is no build step.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// Prefix is the path the interface is mounted at. index.html and routes.js use it too.
const Prefix = "/app/"

//go:embed index.html *.js *.css components/*.js
var files embed.FS

// shell is the page served for every app path. The router in app.js draws the workspace.
//
//go:embed index.html
var shell []byte

// Handler serves the interface for paths under Prefix:
//   - an embedded file is served as it is, except a test (components/testing is not embedded);
//   - a path whose last segment has no file extension, such as /app/feeds/abc, gets the shell;
//   - anything else is a 404, never the shell, so a missing script or stylesheet fails plainly.
//
// The extension is read from the escaped path, so an ID with an encoded dot (news%2Edaily, as
// routes.js writes it) still gets the shell.
func Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		escaped, ok := strings.CutPrefix(r.URL.EscapedPath(), Prefix)
		if !ok {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, Prefix)
		switch {
		case servable(name):
			http.ServeFileFS(w, r, files, name)
		case path.Ext(path.Base("/"+escaped)) == "":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(shell)
		default:
			http.NotFound(w, r)
		}
	})
}

// servable reports whether name is an embedded file the browser may load: not a directory, and
// not a test (tests are embedded only because the *.js pattern cannot leave them out).
func servable(name string) bool {
	info, err := fs.Stat(files, name)
	return err == nil && !info.IsDir() && !strings.HasSuffix(name, "_test.js")
}
