// Package loginpage serves the member sign-in form on Cloud and Gateway.
package loginpage

import (
	"embed"
	"html/template"
	"log"
	"net/http"

	"github.com/vinsonws/aithru-space/shared/workspace"
)

//go:embed login.html login-assets
var files embed.FS

var page = template.Must(template.ParseFS(files, "login.html"))

// Mount registers the public login page and its assets for the selected entry point.
func Mount(mux *http.ServeMux, cloud bool) {
	path, prefix := "/space/login", "/space"
	if cloud {
		path, prefix = "/login", "/static/space"
	}
	mux.Handle("GET "+prefix+"/login-assets/{file}", http.StripPrefix(prefix, http.FileServerFS(files)))
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		var org, next string
		if cloud {
			org, next = workspace.LoginTarget(r.URL.Query().Get("next"))
			w.Header().Set("Referrer-Policy", "no-referrer")
		}
		if err := page.Execute(w, struct {
			Cloud           bool
			Prefix          string
			TargetOrg, Next string
		}{cloud, prefix, org, next}); err != nil {
			log.Printf("render member login: %v", err)
		}
	})
}
