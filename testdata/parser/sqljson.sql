CREATE TABLE public.docs (
    id integer NOT NULL,
    body jsonb DEFAULT JSON_OBJECT('kind': 'doc', 'tags': JSON_ARRAY() RETURNING jsonb),
    raw text,
    xml_body xml DEFAULT XMLELEMENT(NAME doc, XMLATTRIBUTES(1 AS version), 'empty'),
    meta json DEFAULT JSON_ARRAY(1, 'two', NULL NULL ON NULL),
    title text GENERATED ALWAYS AS (JSON_VALUE(body, '$.title' RETURNING text DEFAULT 'untitled' ON EMPTY)) STORED,
    tag_count integer GENERATED ALWAYS AS (JSON_VALUE(body, 'lax $.tags.size()' RETURNING integer NULL ON ERROR)) STORED,
    has_owner boolean GENERATED ALWAYS AS (JSON_EXISTS(body, '$.owner' FALSE ON ERROR)) STORED,
    owner jsonb GENERATED ALWAYS AS (JSON_QUERY(body, '$.owner' WITH CONDITIONAL WRAPPER EMPTY OBJECT ON EMPTY)) STORED,
    pretty text GENERATED ALWAYS AS (XMLSERIALIZE(CONTENT xml_body AS text INDENT)) STORED,
    CONSTRAINT docs_body_check CHECK (body IS JSON OBJECT WITH UNIQUE KEYS),
    CONSTRAINT docs_raw_check CHECK (raw IS NULL OR JSON_EXISTS(JSON(raw), '$.id')),
    CONSTRAINT docs_xml_check CHECK (XMLEXISTS('/doc' PASSING BY REF xml_body))
);
ALTER TABLE ONLY public.docs ADD CONSTRAINT docs_pkey PRIMARY KEY (id);
CREATE INDEX docs_title_idx ON public.docs USING btree (JSON_VALUE(body, '$.title'));
CREATE INDEX docs_owner_idx ON public.docs USING btree ((JSON_QUERY(body, '$.owner.id' OMIT QUOTES)));
CREATE INDEX docs_serial_idx ON public.docs USING btree (JSON_SERIALIZE(body RETURNING text));
CREATE TABLE public.items (
    doc_id integer NOT NULL REFERENCES public.docs(id),
    pos integer NOT NULL,
    item jsonb DEFAULT JSON_SCALAR(0)
);
CREATE VIEW public.doc_items AS
 SELECT d.id, jt.ord, jt.name, jt.qty, jt.flagged
   FROM public.docs d,
    LATERAL JSON_TABLE(d.body, '$.items[*]' AS items COLUMNS (ord FOR ORDINALITY, name text PATH '$.name', qty integer PATH '$.qty' DEFAULT 0 ON EMPTY, flagged boolean EXISTS PATH '$.flag', NESTED PATH '$.parts[*]' COLUMNS (part text PATH '$'))) jt;
CREATE VIEW public.doc_summary AS
 SELECT d.id, JSON_OBJECTAGG(i.pos : i.item ABSENT ON NULL RETURNING jsonb) AS items,
    JSON_ARRAYAGG(i.item ORDER BY i.pos RETURNING jsonb) AS ordered,
    XMLAGG(XMLELEMENT(NAME item, i.item::text) ORDER BY i.pos) AS xml_items,
    XMLFOREST(d.id AS id, count(*) AS n) AS forest
   FROM public.docs d JOIN public.items i ON i.doc_id = d.id
  GROUP BY d.id;
CREATE VIEW public.doc_xml AS
 SELECT x.name, x.size
   FROM public.docs d,
    LATERAL XMLTABLE('/doc/part' PASSING BY REF d.xml_body COLUMNS name text PATH '@name', size integer PATH 'size' DEFAULT 0 NOT NULL) x;
CREATE VIEW public.doc_tree AS
 WITH RECURSIVE t(id, parent) AS (
         SELECT docs.id, NULL::integer FROM public.docs
        UNION ALL
         SELECT i.pos, t.id FROM t JOIN public.items i ON i.doc_id = t.id
        ) SEARCH DEPTH FIRST BY id SET ord CYCLE id SET is_cycle USING path
 SELECT id, parent FROM t;
