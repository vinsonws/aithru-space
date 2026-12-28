-- The bundled database is private to Cloud. Only the application role can
-- authenticate over TCP. Keep postgres administration on the local socket.
\getenv password POSTGRES_PASSWORD
CREATE ROLE space LOGIN PASSWORD :'password';
ALTER DATABASE space OWNER TO space;
ALTER ROLE postgres PASSWORD NULL;
