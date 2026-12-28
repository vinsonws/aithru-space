package main

import (
	"encoding/json"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"unicode/utf8"
)

type demoInput struct {
	Email string `json:"email"`
	Name  string `json:"name"`
	Topic string `json:"topic"`
}

func (d *demoInput) valid() bool {
	d.Email = strings.TrimSpace(d.Email)
	d.Name = strings.TrimSpace(d.Name)
	d.Topic = strings.TrimSpace(d.Topic)
	email, err := mail.ParseAddress(d.Email)
	return err == nil && email.Address == d.Email && len(d.Email) <= 254 &&
		utf8.RuneCountInString(d.Name) <= 80 && utf8.RuneCountInString(d.Topic) <= 1000 &&
		!strings.ContainsRune(d.Name, 0) && !strings.ContainsRune(d.Topic, 0)
}

func (c *cloud) requestDemo(w http.ResponseWriter, r *http.Request) {
	if limited("demo-ip:"+peer(r), 10) {
		failure(w, 429, "RATE_LIMIT", "提交过于频繁，请稍后重试。")
		return
	}
	var input demoInput
	if decode(r, &input) != nil || !input.valid() {
		failure(w, 400, "INVALID_REQUEST", "请检查工作邮箱和填写内容。")
		return
	}
	if _, err := c.db.ExecContext(r.Context(), "INSERT INTO demo_request(email,name,topic) VALUES($1,$2,$3)", input.Email, input.Name, input.Topic); err != nil {
		appError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *cloud) demoRequests(w http.ResponseWriter, r *http.Request) {
	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			failure(w, 400, "INVALID_REQUEST", "无效的预约编号")
			return
		}
		before = n
	}
	var data json.RawMessage
	err := c.db.QueryRowContext(r.Context(), `SELECT coalesce(json_agg(d ORDER BY id DESC),'[]')
   FROM (SELECT id,email,name,topic,created_at FROM demo_request
         WHERE $1::bigint=0 OR id<$1 ORDER BY id DESC LIMIT 51) d`, before).Scan(&data)
	if err != nil {
		appError(w, err)
		return
	}
	jsonOut(w, data)
}
