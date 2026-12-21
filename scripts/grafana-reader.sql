-- The database user of Grafana (P174 part 2): it can read the numbers of the views of the dashboard
-- "Лили по дни" and nothing else - no message, no memory, no bill. scripts\grafana.ps1 runs this file
-- every time it starts Grafana (a restored backup carries no privileges) and then sets the password.
DO $$
BEGIN
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'grafana_reader') THEN
        CREATE ROLE grafana_reader;
    END IF;
END
$$;
ALTER ROLE grafana_reader LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 5;
ALTER ROLE grafana_reader SET default_transaction_read_only = on;
ALTER ROLE grafana_reader SET statement_timeout = '15s';
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM grafana_reader;
GRANT SELECT ON answer_days, answer_version_changes TO grafana_reader;
