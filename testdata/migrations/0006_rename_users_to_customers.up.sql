ALTER TABLE users RENAME TO customers;
ALTER TABLE orders RENAME COLUMN user_id TO customer_id;
