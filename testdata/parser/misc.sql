--
-- PostgreSQL database dump
--
SET statement_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET default_table_access_method = heap;
CREATE EXTENSION IF NOT EXISTS citext WITH SCHEMA public;
COMMENT ON EXTENSION citext IS 'case-insensitive text';
CREATE SCHEMA crm;
ALTER SCHEMA crm OWNER TO postgres;
COMMENT ON SCHEMA crm IS 'Customers';
CREATE TYPE crm.status AS ENUM ('lead', 'customer', 'it''s complicated');
CREATE TYPE crm.addr AS (street text, city text);
CREATE DOMAIN crm.email AS text CHECK (VALUE ~ '@');
CREATE TYPE crm.empty_enum AS ENUM ();
CREATE FUNCTION crm.touch() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
  NEW.updated_at := now(); -- semicolons; inside
  RETURN NEW;
END;
$$;
CREATE FUNCTION crm.add(a integer, b integer) RETURNS integer LANGUAGE sql IMMUTABLE AS $_$ SELECT $1 + $2 $_$;
CREATE PROCEDURE crm.p() LANGUAGE sql BEGIN ATOMIC SELECT 1; SELECT 2; END;
CREATE TABLE crm.accounts (id integer NOT NULL, status crm.status DEFAULT 'lead'::crm.status, mail crm.email, updated_at timestamp with time zone);
COMMENT ON TABLE crm.accounts IS 'All accounts';
COMMENT ON COLUMN crm.accounts.status IS 'Funnel stage
on two lines';
COMMENT ON COLUMN crm.accounts.id IS NULL;
CREATE VIEW crm.v AS SELECT id FROM crm.accounts;
COMMENT ON VIEW crm.v IS 'A view';
COMMENT ON TYPE crm.status IS 'stage';
COMMENT ON CONSTRAINT x ON crm.accounts IS 'c';
COMMENT ON INDEX crm.nope IS 'i';
CREATE TRIGGER accounts_touch BEFORE UPDATE ON crm.accounts FOR EACH ROW EXECUTE FUNCTION crm.touch();
CREATE POLICY own ON crm.accounts USING (true);
GRANT SELECT ON TABLE crm.accounts TO PUBLIC;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
ALTER DEFAULT PRIVILEGES IN SCHEMA crm GRANT SELECT ON TABLES TO postgres;
CREATE SEQUENCE crm.accounts_id_seq START 1;
SELECT pg_catalog.setval('crm.accounts_id_seq', 1, false);
SET search_path = crm, public;
CREATE TABLE unqualified (id int, acc int REFERENCES accounts);
RESET search_path;
CREATE TABLE after_reset (id int);
SET search_path TO DEFAULT;
SET LOCAL search_path TO "crm";
CREATE TABLE quoted_path (id int);
SET SESSION search_path = '$user', public;
CREATE TABLE user_path (id int);
COPY crm.accounts (id, status) FROM stdin;
1	lead
2	customer
\.
CREATE TABLE after_copy (id int);
\connect other
BEGIN;
COMMIT;
DO $$ BEGIN PERFORM 1; END $$;
CREATE OR REPLACE RULE r AS ON INSERT TO crm.accounts DO INSTEAD NOTHING;
CREATE STATISTICS crm.s ON id, status FROM crm.accounts;
CREATE PUBLICATION pub FOR ALL TABLES;
