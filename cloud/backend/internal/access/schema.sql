CREATE TABLE organization (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 org_code text NOT NULL UNIQUE CHECK (org_code ~ '^[a-z0-9][a-z0-9_-]{0,62}$'),
 display_name text NOT NULL,
 enabled boolean NOT NULL DEFAULT true
);
CREATE TABLE gateway_binding (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), org_id uuid NOT NULL REFERENCES organization,
 state text NOT NULL CHECK(state IN ('pending','active','retired')),
 replaces_id uuid, created_at timestamptz NOT NULL DEFAULT now(), activated_at timestamptz, retired_at timestamptz,
 UNIQUE(org_id,id), FOREIGN KEY(org_id,replaces_id) REFERENCES gateway_binding(org_id,id)
);
CREATE UNIQUE INDEX one_active_exit ON gateway_binding(org_id) WHERE state='active';
CREATE UNIQUE INDEX one_pending_exit ON gateway_binding(org_id) WHERE state='pending';

CREATE TABLE cloud_admin (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), login_name text UNIQUE NOT NULL, password_hash text NOT NULL, enabled boolean NOT NULL DEFAULT true
);
CREATE TABLE registration_grant (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), binding_id uuid NOT NULL REFERENCES gateway_binding, issued_by uuid NOT NULL REFERENCES cloud_admin,
 purpose text NOT NULL CHECK(purpose IN ('activate','rotate')), code_digest bytea UNIQUE NOT NULL CHECK(octet_length(code_digest)=32),
 expires_at timestamptz NOT NULL, used_at timestamptz, revoked_at timestamptz, last_rejected_at timestamptz
);
CREATE INDEX grant_binding ON registration_grant(binding_id);
CREATE TABLE gateway_credential (
 id uuid PRIMARY KEY, binding_id uuid NOT NULL REFERENCES gateway_binding, auth_method text NOT NULL DEFAULT 'bearer',
 secret_digest bytea NOT NULL CHECK(octet_length(secret_digest)=32), created_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz, revoked_at timestamptz, superseded boolean NOT NULL DEFAULT false
);
CREATE INDEX credential_binding ON gateway_credential(binding_id);
CREATE TABLE admin_session (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), admin_id uuid NOT NULL REFERENCES cloud_admin, token_digest bytea UNIQUE NOT NULL,
 expires_at timestamptz NOT NULL, revoked_at timestamptz
);
CREATE TABLE invitation (
 binding_id uuid PRIMARY KEY REFERENCES gateway_binding,
 version bigint NOT NULL DEFAULT 0, enabled boolean NOT NULL DEFAULT false,
 digest text UNIQUE, expires_at timestamptz, max_uses bigint CHECK(max_uses>0),
 used_count bigint NOT NULL DEFAULT 0
);
CREATE TABLE management_result (
 binding_id uuid REFERENCES gateway_binding, operation_id text, fingerprint bytea,
 created_at timestamptz NOT NULL DEFAULT now(), response jsonb NOT NULL, PRIMARY KEY(binding_id,operation_id)
);
CREATE INDEX management_detail_expiry ON management_result(created_at) WHERE response->'result' ? 'enabled';
CREATE TABLE browser_grant (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), binding_id uuid NOT NULL REFERENCES gateway_binding,
 temporary boolean NOT NULL,version bigint NOT NULL, token_digest bytea UNIQUE NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), revoked_at timestamptz
);
CREATE INDEX browser_scope ON browser_grant(binding_id,created_at);
CREATE TABLE add_confirmation (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), binding_id uuid NOT NULL REFERENCES gateway_binding,
 version bigint NOT NULL, browser bytea NOT NULL, expires_at timestamptz NOT NULL,
 grant_id uuid REFERENCES browser_grant
);
CREATE TABLE login_attempt (
 grant_id uuid NOT NULL REFERENCES browser_grant, temporary boolean NOT NULL,
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), binding_id uuid NOT NULL REFERENCES gateway_binding, browser_nonce_digest bytea UNIQUE NOT NULL,
 expires_at timestamptz NOT NULL, consumed_at timestamptz
);
CREATE TABLE remote_session (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), binding_id uuid NOT NULL REFERENCES gateway_binding, token_digest bytea UNIQUE NOT NULL,
 grant_id uuid NOT NULL REFERENCES browser_grant, temporary boolean NOT NULL, expires_at timestamptz NOT NULL, revoked_at timestamptz
);
CREATE INDEX login_binding ON login_attempt(binding_id);
CREATE INDEX remote_binding ON remote_session(binding_id);
CREATE INDEX login_expiry ON login_attempt(expires_at);
CREATE INDEX remote_expiry ON remote_session(expires_at);
CREATE TABLE audit_event (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(), occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(), actor_kind text NOT NULL,
 actor_id text NOT NULL, action text NOT NULL, org_id uuid REFERENCES organization, binding_id uuid REFERENCES gateway_binding,
 target_id text, outcome text NOT NULL DEFAULT 'success'
);
CREATE INDEX audit_recent ON audit_event(occurred_at DESC);

CREATE INDEX session_grant ON remote_session(grant_id);
CREATE INDEX audit_binding_recent ON audit_event(binding_id,occurred_at DESC,id DESC);
-- A short-lived browser rendezvous. Never link grants across organizations long term.
CREATE TABLE login_slot (
 browser bytea PRIMARY KEY, attempt_id uuid NOT NULL, session_id uuid,
 busy_until timestamptz, expires_at timestamptz NOT NULL
);
CREATE INDEX slot_expiry ON login_slot(expires_at);
CREATE INDEX confirmation_browser ON add_confirmation(browser,binding_id);

CREATE TABLE demo_request (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 email varchar(254) NOT NULL,
 name varchar(80) NOT NULL,
 topic varchar(1000) NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE space_schema_version (version integer PRIMARY KEY);
INSERT INTO space_schema_version VALUES (1);
