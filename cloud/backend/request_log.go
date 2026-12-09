//go:build !space_dev

package main

import "net/http"

func devRequestLog(next http.Handler) http.Handler { return next }
