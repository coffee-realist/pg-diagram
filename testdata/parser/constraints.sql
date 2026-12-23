-- Keys and constraints, inline and at table level.
CREATE TABLE customers (
    id bigint PRIMARY KEY,
    email text NOT NULL UNIQUE,
    code text CONSTRAINT customers_code_key UNIQUE,
    age int CHECK (age >= 0),
    region text DEFAULT 'eu' NOT NULL
);
CREATE TABLE orders (
    id bigint GENERATED ALWAYS AS IDENTITY,
    customer_id bigint NOT NULL REFERENCES customers,
    ref_id bigint REFERENCES customers (id) ON DELETE CASCADE ON UPDATE RESTRICT,
    parent_id bigint,
    status text DEFAULT 'new'::text,
    CONSTRAINT orders_pkey PRIMARY KEY (id),
    CONSTRAINT orders_parent_fk FOREIGN KEY (parent_id) REFERENCES orders (id) ON DELETE SET NULL,
    UNIQUE (customer_id, status),
    CHECK (status IN ('new', 'paid'))
);
CREATE TABLE lines (
    order_id bigint,
    n int,
    product text,
    PRIMARY KEY (order_id, n) INCLUDE (product),
    FOREIGN KEY (order_id) REFERENCES orders ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED,
    EXCLUDE USING gist (product WITH =)
);
CREATE TABLE pairs (
    a int, b int, c int, d int,
    FOREIGN KEY (a, b) REFERENCES lines (order_id, n) MATCH FULL ON DELETE SET DEFAULT ON UPDATE CASCADE,
    CONSTRAINT pairs_cd UNIQUE NULLS NOT DISTINCT (c, d),
    CONSTRAINT pairs_ab_set FOREIGN KEY (a, b) REFERENCES lines ON DELETE SET NULL (a) NOT VALID
);
CREATE TABLE selfref (id int PRIMARY KEY, up int REFERENCES selfref);
CREATE TABLE one_to_one (id int PRIMARY KEY REFERENCES customers (id), note text);
CREATE TABLE nulls (a int NULL, b int NOT NULL, c int NULL DEFAULT 3, d int CONSTRAINT d_nn NOT NULL);
