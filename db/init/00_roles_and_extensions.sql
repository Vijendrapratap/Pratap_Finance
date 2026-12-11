-- Bootstrap least-privilege roles and required extensions for FinOS.
-- Executed automatically by official Postgres container on first volume init.

CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE EXTENSION IF NOT EXISTS vector;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'finos_migrator') THEN
        CREATE ROLE finos_migrator WITH LOGIN PASSWORD 'finos_migrator_dev' CREATEDB;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'finos_app') THEN
        CREATE ROLE finos_app WITH LOGIN PASSWORD 'finos_app_dev' NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
    END IF;
END
$$;

GRANT ALL PRIVILEGES ON DATABASE finos TO finos_migrator;
GRANT CONNECT ON DATABASE finos TO finos_app;
GRANT USAGE ON SCHEMA public TO finos_migrator, finos_app;
ALTER DEFAULT PRIVILEGES FOR ROLE finos_migrator IN SCHEMA public
    GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO finos_app;
ALTER DEFAULT PRIVILEGES FOR ROLE finos_migrator IN SCHEMA public
    GRANT USAGE, SELECT ON SEQUENCES TO finos_app;
