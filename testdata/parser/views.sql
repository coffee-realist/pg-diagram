CREATE SCHEMA IF NOT EXISTS rep;
CREATE TABLE public.u (id int PRIMARY KEY, name text, org_id int, created_at timestamptz);
CREATE TABLE public.o (id int PRIMARY KEY, title text);
CREATE TABLE rep.e (id bigint, u_id int, kind text, amount numeric(10,2));
CREATE VIEW public.v_simple AS SELECT id, name FROM public.u;
CREATE VIEW public.v_star AS SELECT * FROM public.u;
CREATE VIEW public.v_qstar AS SELECT u.*, o.title FROM public.u JOIN public.o ON o.id = u.org_id;
CREATE VIEW public.v_alias (a, b) AS SELECT id, name FROM u;
CREATE OR REPLACE VIEW public.v_join AS
 SELECT u.id AS user_id, o.title, count(e.id) AS events, sum(e.amount)::numeric(12,2) AS total, max(u.created_at) AS last
   FROM ((public.u
     LEFT JOIN public.o ON ((o.id = u.org_id)))
     JOIN rep.e ON ((e.u_id = u.id)))
  WHERE (e.kind <> 'x'::text)
  GROUP BY u.id, o.title
 HAVING (count(*) > 1)
  ORDER BY u.id;
CREATE VIEW public.v_cte AS
 WITH recent AS (SELECT * FROM rep.e WHERE id > 10), named AS (SELECT id FROM public.u)
 SELECT r.kind, n.id FROM recent r, named n;
CREATE VIEW public.v_sub AS SELECT x.id FROM (SELECT id FROM public.o) x WHERE x.id IN (SELECT org_id FROM public.u) AND EXISTS (SELECT 1 FROM rep.e);
CREATE VIEW public.v_union AS SELECT id, name FROM public.u UNION ALL SELECT id, title FROM public.o EXCEPT SELECT 1, 'x';
CREATE VIEW public.v_lateral AS SELECT u.id, l.kind FROM public.u, LATERAL (SELECT e.kind FROM rep.e e WHERE e.u_id = u.id LIMIT 1) l;
CREATE VIEW public.v_values AS SELECT * FROM (VALUES (1, 'a'), (2, 'b')) t(n, s);
CREATE VIEW public.v_func AS SELECT g AS n FROM generate_series(1, 10) g;
CREATE VIEW public.v_exprs AS SELECT id, name::varchar(20) AS short, CAST(id AS bigint) AS big, now() AS t, 1 AS one, 'a' AS s, true AS flag, NULL::text AS nothing, upper(name), name || 'x', CASE WHEN id > 1 THEN 'big' END AS size, COALESCE(name, '') AS cname, id + 1, (SELECT max(id) FROM public.o) AS maxo, ARRAY[1,2] AS arr, ROW(1, 2) AS r FROM public.u;
CREATE VIEW rep.v_view_of_view AS SELECT * FROM public.v_simple WHERE id < 5;
CREATE VIEW public.v_distinct AS SELECT DISTINCT ON (org_id) org_id, id FROM public.u ORDER BY org_id, id DESC LIMIT 10 OFFSET 2;
CREATE VIEW public.v_window AS SELECT id, row_number() OVER (PARTITION BY org_id ORDER BY created_at) AS rn, rank() OVER w FROM public.u WINDOW w AS (ORDER BY id);
CREATE VIEW public.v_filter AS SELECT org_id, count(*) FILTER (WHERE name IS NOT NULL) AS named, array_agg(name ORDER BY name) AS names, string_agg(DISTINCT name, ',') FROM public.u GROUP BY org_id;
CREATE VIEW public.v_check AS SELECT id FROM public.u WITH LOCAL CHECK OPTION;
CREATE VIEW public.v_opts WITH (security_barrier = true) AS SELECT id FROM public.u;
CREATE RECURSIVE VIEW public.v_rec (n) AS VALUES (1) UNION ALL SELECT n + 1 FROM v_rec WHERE n < 10;
CREATE VIEW public.v_quoted AS SELECT "u"."id" AS "Id", u.name AS "Name With Space" FROM "public"."u";
CREATE VIEW public.v_full AS SELECT a.id, b.id AS bid FROM public.u a FULL OUTER JOIN public.o b USING (id) CROSS JOIN rep.e NATURAL JOIN public.o;
CREATE MATERIALIZED VIEW public.mv_daily AS
 SELECT date_trunc('day'::text, u.created_at) AS day, count(*) AS n
   FROM public.u
  GROUP BY (date_trunc('day'::text, u.created_at))
  WITH NO DATA;
CREATE MATERIALIZED VIEW IF NOT EXISTS rep.mv2 AS SELECT kind, sum(amount) AS total FROM rep.e GROUP BY kind;
CREATE TABLE public.t_as AS SELECT id, name FROM public.u WHERE false;
CREATE TABLE public.t_as2 (a, b) AS SELECT id, title FROM public.o WITH NO DATA;
CREATE VIEW public.v_missing AS SELECT * FROM public.does_not_exist;
CREATE VIEW public.v_typed AS SELECT id::text AS sid, created_at::date AS d, -id AS neg, id * 2.5 AS f, name IS NULL AS isnull, id BETWEEN 1 AND 2 AS btw, name LIKE 'a%' AS lk, name ~ '^a' AS re, id = ANY (ARRAY[1,2]) AS anyv, interval '1 day' AS iv, EXTRACT(year FROM created_at) AS y, x'1F'::int AS hex FROM public.u;
