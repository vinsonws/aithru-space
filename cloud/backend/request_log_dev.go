//go:build space_dev

package main

import (
	"log"
	"net/http"
	"strings"
	"time"
)

type devResponseWriter struct {
	http.ResponseWriter
	status int
}

func (w *devResponseWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *devResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func devRequestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		response := &devResponseWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(response, r)
		// Log the registered route, so query parameters and user-supplied paths stay private.
		_, route, ok := strings.Cut(r.Pattern, " ")
		if !ok {
			route = r.Pattern
		}
		if route == "/assets/" && response.status < 400 {
			return
		}
		log.Printf("[HTTP] %s %s → %d (%s)", r.Method, route, response.status, time.Since(start).Round(time.Microsecond))
	})
}
