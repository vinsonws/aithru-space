package access

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vinsonws/aithru-space/shared/tunnel"
)

// Use an isolated schema so that parallel test runs never share operation IDs.
func TestManagementCancellation(t *testing.T) {
	dsn := os.Getenv("SPACE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires PostgreSQL URL in SPACE_TEST_DATABASE_URL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("invalid test database URL")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schemaName := fmt.Sprintf("space_operations_%d", time.Now().UnixNano())
	if _, err = db.ExecContext(ctx, "CREATE SCHEMA "+schemaName); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP SCHEMA " + schemaName + " CASCADE")
	q := u.Query()
	q.Set("search_path", schemaName)
	u.RawQuery = q.Encode()
	s, err := Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	i := Identity{Org: "east"}
	err = s.QueryRowContext(ctx, `WITH o AS (INSERT INTO organization(org_code,display_name) VALUES('east','East') RETURNING id),
 b AS (INSERT INTO gateway_binding(org_id,gateway_identifier,local_org_id,state) SELECT id,'gw','local','active' FROM o RETURNING id)
 INSERT INTO gateway_credential(id,binding_id,secret_digest) SELECT gen_random_uuid(),id,decode(repeat('00',32),'hex') FROM b RETURNING binding_id,id`).Scan(&i.Binding, &i.Credential)
	if err != nil {
		t.Fatal(err)
	}
	run := func(m tunnel.Command) string {
		data, err := s.Manage(ctx, i, m)
		var res struct{ Status string }
		if err != nil || json.Unmarshal(data, &res) != nil {
			t.Errorf("Manage(%s): %v", m.Action, err)
		}
		return res.Status
	}
	var predecessor string
	for _, local := range []string{"local", "another"} {
		var id string
		if err := s.QueryRowContext(ctx, `INSERT INTO gateway_binding(org_id,gateway_identifier,local_org_id,state,activated_at,retired_at)
			SELECT org_id,'previous',$2,'retired',now(),now() FROM gateway_binding WHERE id=$1 RETURNING id`, i.Binding, local).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if local == "local" {
			predecessor = id
		}
	}
	data, err := s.Manage(ctx, i, tunnel.Command{Binding: i.Binding, LocalOrg: "local", Action: "invitation.get"})
	var snapshot struct{ RetiredBindings []string }
	if err != nil || json.Unmarshal(data, &snapshot) != nil || len(snapshot.RetiredBindings) != 1 || snapshot.RetiredBindings[0] != predecessor {
		t.Fatalf("wrong retirement scope: %v %v", snapshot, err)
	}
	// Larger histories must fit the tunnel frame without losing older bindings.
	if _, err := s.ExecContext(ctx, `INSERT INTO gateway_binding(org_id,gateway_identifier,local_org_id,state,activated_at,retired_at)
        SELECT org_id,'old-'||n,'local','retired',now(),now() FROM gateway_binding, generate_series(1,512) n WHERE id=$1`, i.Binding); err != nil {
		t.Fatal(err)
	}
	cmd := tunnel.Command{Binding: i.Binding, LocalOrg: "local", Action: "invitation.get"}
	seen := map[string]bool{}
	for page := 0; page < 2; page++ {
		raw, e := s.Manage(ctx, i, cmd)
		var history struct {
			RetiredBindings     []string
			MoreRetiredBindings bool
		}
		if e != nil || len(raw) > 65536 || json.Unmarshal(raw, &history) != nil || history.MoreRetiredBindings != (page == 0) {
			t.Fatalf("retirement page %d: %v", page, e)
		}
		for _, id := range history.RetiredBindings {
			seen[id] = true
		}
		cmd.Payload.Offset += len(history.RetiredBindings)
	}
	if len(seen) != 513 || !seen[predecessor] || cmd.Payload.Offset != 513 {
		t.Fatalf("incomplete retirement history: %d", len(seen))
	}
	var version int64
	for n := 0; n < 16; n++ {
		id := fmt.Sprintf("test-%d", n)
		write := tunnel.Command{Binding: i.Binding, LocalOrg: "local", Action: "invitation.reset", Expected: &version, Operation: id}
		write.Payload.Digest = strings.Repeat("ab", 32)
		stop := tunnel.Command{Binding: i.Binding, LocalOrg: "local", Action: "operation.cancel", Target: id}
		query := stop
		query.Action = "operation.get"
		if run(query) != "unknown" {
			t.Fatal("read created an operation")
		}
		if n == 0 && run(stop) != "cancelled" {
			t.Fatal("cancel first")
		}
		if n == 1 && run(write) != "succeeded" {
			t.Fatal("write first")
		}
		results := make(chan string, 2)
		go func() { results <- run(write) }()
		go func() { results <- run(stop) }()
		got, other := <-results, <-results
		if got != other || (got != "cancelled" && got != "succeeded") || run(query) != got || run(write) != got {
			t.Fatalf("divergent results %s %s", got, other)
		}
		query.LocalOrg = "other"
		if run(query) != "denied" {
			t.Fatal("cross-organization lookup")
		}
		if got == "succeeded" {
			version++
		}
		var actual int64
		if err := s.QueryRowContext(ctx, "SELECT coalesce(max(version),0) FROM invitation").Scan(&actual); err != nil || actual != version {
			t.Fatalf("version=%d want %d: %v", actual, version, err)
		}
	}
}
