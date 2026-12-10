package main

import (
	"encoding/json"
	"net/http"
)

// Calendar days in the trend use Shanghai time. The counters use a rolling 24 hours.
func (c *cloud) adminMetrics(w http.ResponseWriter, r *http.Request) {
	const query = `WITH calendar AS (
		SELECT (now() AT TIME ZONE 'Asia/Shanghai')::date AS today
	), scope AS (
		SELECT b.id,b.state,o.enabled FROM gateway_binding b JOIN organization o ON o.id=b.org_id
		WHERE $1='' OR o.org_code=$1
	), recent AS (
		SELECT e.binding_id,e.action,e.occurred_at,(e.occurred_at AT TIME ZONE 'Asia/Shanghai')::date AS day
		FROM audit_event e JOIN scope s ON s.id=e.binding_id CROSS JOIN calendar
		WHERE e.occurred_at >= ((today-($2::int-1))::timestamp AT TIME ZONE 'Asia/Shanghai')
		  AND e.action IN ('gateway.online','gateway.disconnected','enroll.activate')
	), today_counts AS (
		SELECT binding_id,count(*) FILTER (WHERE action='gateway.online') AS connects,
			count(*) FILTER (WHERE action='gateway.disconnected') AS disconnects,
			count(*) FILTER (WHERE action='enroll.activate') AS registrations
		FROM recent WHERE occurred_at >= now()-interval '24 hours' GROUP BY binding_id
	), sessions AS (
		SELECT count(*) AS total FROM remote_session r JOIN scope s ON s.id=r.binding_id
		WHERE s.enabled AND s.state='active' AND r.revoked_at IS NULL AND r.expires_at>now()
	), daily AS (
		SELECT day,count(*) FILTER (WHERE action='gateway.online') AS connects,
			count(*) FILTER (WHERE action='gateway.disconnected') AS disconnects FROM recent GROUP BY day
	), trend AS (
		SELECT today-n AS day,coalesce(d.connects,0) AS connects,coalesce(d.disconnects,0) AS disconnects
		FROM calendar CROSS JOIN generate_series(0,$2::int-1) n LEFT JOIN daily d ON d.day=today-n
	)
	SELECT json_build_object('sessions',(SELECT total FROM sessions),
		'connects',coalesce(sum(connects),0),'disconnects',coalesce(sum(disconnects),0),
		'registrations',coalesce(sum(registrations),0),
		'bindings',coalesce(json_object_agg(binding_id,row_to_json(today_counts)) FILTER (WHERE $1<>''),'{}'),
		'days',(SELECT json_agg(row_to_json(trend) ORDER BY day) FROM trend)) FROM today_counts`
	days := 7
	if r.URL.Query().Get("days") == "30" {
		days = 30
	}
	var result json.RawMessage
	if err := c.db.QueryRowContext(r.Context(), query, r.URL.Query().Get("org"), days).Scan(&result); err != nil {
		appError(w, err)
		return
	}
	jsonOut(w, result)
}
