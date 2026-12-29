ALTER TYPE order_status ADD VALUE 'cancelled';

CREATE VIEW customer_orders AS
    SELECT c.email, o.id AS order_id, o.status
    FROM customers c JOIN orders o ON o.customer_id = c.id;
