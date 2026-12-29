CREATE TABLE payments (
    id       bigserial PRIMARY KEY,
    order_id bigint NOT NULL REFERENCES orders (id),
    amount   numeric(12,2) NOT NULL,
    paid_at  timestamptz
);

-- Seed data does not change the diagram.
INSERT INTO products (name, price) VALUES ('Sample', 1.00);
