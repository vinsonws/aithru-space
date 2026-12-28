CREATE TABLE demo_request (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 email varchar(254) NOT NULL,
 name varchar(80) NOT NULL,
 topic varchar(1000) NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO space_schema_version VALUES(8);
