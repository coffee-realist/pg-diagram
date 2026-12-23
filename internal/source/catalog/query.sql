-- pgdiagram catalog query: prints the schema of the current database as one
-- JSON document in the format of internal/schema (see internal/source/catalog).
--
--   psql -XAtq -d mydb -f query.sql > schema.json
--
-- It reads only pg_catalog and covers every user schema; pg_catalog,
-- information_schema, pg_toast, temporary schemas and objects that belong
-- to extensions are left out. Names are ordered byte-wise (COLLATE "C") so
-- the output is stable.

-- format_type prints types of public unqualified and all others qualified;
-- catalog.Parse removes the quotes it puts around identifiers ("Mood"), so
-- the enum keys below are built from the raw names.
SET search_path = public;

WITH nsp AS (
    SELECT n.oid, n.nspname
    FROM pg_namespace n
    WHERE n.nspname NOT IN ('pg_catalog', 'information_schema', 'pg_toast')
      AND n.nspname NOT LIKE 'pg\_temp\_%'
      AND n.nspname NOT LIKE 'pg\_toast\_temp\_%'
      AND NOT EXISTS (
          SELECT 1 FROM pg_depend d
          WHERE d.classid = 'pg_namespace'::regclass AND d.objid = n.oid AND d.deptype = 'e')
),
rel AS (
    SELECT c.oid, n.nspname, c.relname, c.relkind, c.relispartition
    FROM pg_class c
    JOIN nsp n ON n.oid = c.relnamespace
    WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f')
      AND NOT EXISTS (
          SELECT 1 FROM pg_depend d
          WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e')
),
relations AS (
    SELECT r.nspname, r.relname, json_strip_nulls(json_build_object(
        'name', json_build_object('schema', r.nspname, 'name', r.relname),
        'kind', CASE r.relkind
                    WHEN 'r' THEN 'table'
                    WHEN 'p' THEN 'partitioned_table'
                    WHEN 'v' THEN 'view'
                    WHEN 'm' THEN 'materialized_view'
                    WHEN 'f' THEN 'foreign_table'
                END,
        'comment', obj_description(r.oid, 'pg_class'),
        'columns', coalesce((
            SELECT json_agg(json_build_object(
                       'name', a.attname,
                       'type', format_type(a.atttypid, a.atttypmod),
                       'notNull', nullif(a.attnotnull, false),
                       'default', CASE WHEN a.attgenerated = '' THEN pg_get_expr(ad.adbin, ad.adrelid) END,
                       'generated', CASE
                                        WHEN a.attidentity <> '' THEN 'identity'
                                        WHEN a.attgenerated <> '' THEN pg_get_expr(ad.adbin, ad.adrelid)
                                    END,
                       'comment', col_description(r.oid, a.attnum))
                   ORDER BY a.attnum)
            FROM pg_attribute a
            LEFT JOIN pg_attrdef ad ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
            WHERE a.attrelid = r.oid AND a.attnum > 0 AND NOT a.attisdropped), '[]'::json),
        'primaryKey', (
            SELECT json_agg(a.attname ORDER BY k.ord)
            FROM pg_constraint co
            CROSS JOIN LATERAL unnest(co.conkey) WITH ORDINALITY AS k(attnum, ord)
            JOIN pg_attribute a ON a.attrelid = co.conrelid AND a.attnum = k.attnum
            WHERE co.conrelid = r.oid AND co.contype = 'p'),
        'uniques', (
            SELECT json_agg(json_build_object(
                       'name', co.conname,
                       'columns', (
                           SELECT json_agg(a.attname ORDER BY k.ord)
                           FROM unnest(co.conkey) WITH ORDINALITY AS k(attnum, ord)
                           JOIN pg_attribute a ON a.attrelid = co.conrelid AND a.attnum = k.attnum))
                   ORDER BY co.conname COLLATE "C")
            FROM pg_constraint co
            WHERE co.conrelid = r.oid AND co.contype = 'u'),
        -- Constraints cloned onto partitions (conparentid <> 0) are left
        -- out: the parent's constraint stands for them, as in pg_dump.
        'foreignKeys', (
            SELECT json_agg(json_build_object(
                       'name', co.conname,
                       'columns', (
                           SELECT json_agg(a.attname ORDER BY k.ord)
                           FROM unnest(co.conkey) WITH ORDINALITY AS k(attnum, ord)
                           JOIN pg_attribute a ON a.attrelid = co.conrelid AND a.attnum = k.attnum),
                       'refTable', json_build_object('schema', fn.nspname, 'name', fc.relname),
                       'refColumns', (
                           SELECT json_agg(a.attname ORDER BY k.ord)
                           FROM unnest(co.confkey) WITH ORDINALITY AS k(attnum, ord)
                           JOIN pg_attribute a ON a.attrelid = co.confrelid AND a.attnum = k.attnum),
                       'onDelete', CASE co.confdeltype
                                       WHEN 'c' THEN 'CASCADE'
                                       WHEN 'n' THEN 'SET NULL'
                                       WHEN 'd' THEN 'SET DEFAULT'
                                       WHEN 'r' THEN 'RESTRICT'
                                   END,
                       'onUpdate', CASE co.confupdtype
                                       WHEN 'c' THEN 'CASCADE'
                                       WHEN 'n' THEN 'SET NULL'
                                       WHEN 'd' THEN 'SET DEFAULT'
                                       WHEN 'r' THEN 'RESTRICT'
                                   END)
                   ORDER BY co.conname COLLATE "C")
            FROM pg_constraint co
            JOIN pg_class fc ON fc.oid = co.confrelid
            JOIN pg_namespace fn ON fn.oid = fc.relnamespace
            WHERE co.conrelid = r.oid AND co.contype = 'f' AND co.conparentid = 0),
        -- Indexes that implement a primary key, unique or exclusion
        -- constraint are described by the constraint instead.
        'indexes', (
            SELECT json_agg(json_build_object(
                       'name', ic.relname,
                       'unique', nullif(i.indisunique, false),
                       'method', am.amname,
                       'columns', (
                           SELECT json_agg(pg_get_indexdef(i.indexrelid, k, true) ORDER BY k)
                           FROM generate_series(1, i.indnkeyatts) AS k),
                       'include', (
                           SELECT json_agg(pg_get_indexdef(i.indexrelid, k, true) ORDER BY k)
                           FROM generate_series(i.indnkeyatts + 1, i.indnatts) AS k),
                       'predicate', pg_get_expr(i.indpred, i.indrelid, true))
                   ORDER BY ic.relname COLLATE "C")
            FROM pg_index i
            JOIN pg_class ic ON ic.oid = i.indexrelid
            JOIN pg_am am ON am.oid = ic.relam
            WHERE i.indrelid = r.oid
              AND NOT EXISTS (
                  SELECT 1 FROM pg_constraint co
                  WHERE co.conrelid = i.indrelid AND co.conindid = i.indexrelid
                    AND co.contype IN ('p', 'u', 'x'))),
        -- A view's rewrite rule depends on every relation its query reads.
        'dependsOn', (
            SELECT json_agg(json_build_object('schema', dn.nspname, 'name', dc.relname)
                   ORDER BY dn.nspname COLLATE "C", dc.relname COLLATE "C")
            FROM (
                SELECT DISTINCT d.refobjid
                FROM pg_rewrite rw
                JOIN pg_depend d ON d.classid = 'pg_rewrite'::regclass AND d.objid = rw.oid
                                AND d.refclassid = 'pg_class'::regclass
                WHERE rw.ev_class = r.oid AND d.refobjid <> r.oid) AS x
            JOIN pg_class dc ON dc.oid = x.refobjid
            JOIN pg_namespace dn ON dn.oid = dc.relnamespace
            WHERE r.relkind IN ('v', 'm') AND dc.relkind IN ('r', 'p', 'v', 'm', 'f')),
        'partitionOf', (
            SELECT json_build_object('schema', pn.nspname, 'name', pc.relname)
            FROM pg_inherits ih
            JOIN pg_class pc ON pc.oid = ih.inhparent
            JOIN pg_namespace pn ON pn.oid = pc.relnamespace
            WHERE ih.inhrelid = r.oid AND r.relispartition),
        'inherits', (
            SELECT json_agg(json_build_object('schema', pn.nspname, 'name', pc.relname)
                   ORDER BY ih.inhseqno)
            FROM pg_inherits ih
            JOIN pg_class pc ON pc.oid = ih.inhparent
            JOIN pg_namespace pn ON pn.oid = pc.relnamespace
            WHERE ih.inhrelid = r.oid AND NOT r.relispartition)
    )) AS obj
    FROM rel r
),
enums AS (
    SELECT json_object_agg(n.nspname || '.' || t.typname, (
               SELECT json_agg(e.enumlabel ORDER BY e.enumsortorder)
               FROM pg_enum e
               WHERE e.enumtypid = t.oid)
           ORDER BY n.nspname COLLATE "C", t.typname COLLATE "C") AS obj
    FROM pg_type t
    JOIN nsp n ON n.oid = t.typnamespace
    WHERE t.typtype = 'e'
      AND NOT EXISTS (
          SELECT 1 FROM pg_depend d
          WHERE d.classid = 'pg_type'::regclass AND d.objid = t.oid AND d.deptype = 'e')
)
SELECT json_strip_nulls(json_build_object(
    'relations', coalesce((
        SELECT json_agg(obj ORDER BY nspname COLLATE "C", relname COLLATE "C") FROM relations), '[]'::json),
    'enums', (SELECT obj FROM enums)));
