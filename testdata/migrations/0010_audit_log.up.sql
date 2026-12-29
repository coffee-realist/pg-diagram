CREATE TABLE audit_log (
    id          bigserial PRIMARY KEY,
    customer_id bigint REFERENCES customers (id) ON DELETE SET NULL,
    action      text NOT NULL,
    at          timestamptz NOT NULL DEFAULT now()
);

DROP INDEX orders_user_id_idx;
CREATE INDEX orders_customer_created_idx ON orders (customer_id, created_at);
