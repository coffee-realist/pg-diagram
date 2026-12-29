ALTER TABLE products DROP COLUMN legacy_code;
ALTER TABLE products ALTER COLUMN price TYPE numeric(12,2);
ALTER TABLE products ADD COLUMN sku text UNIQUE;
