CREATE TABLE ok1 (id int);
CREATE TABLE broken (id int,, name text);
CREATE TABLE ok2 (id int);
CREATE TABLE broken2 (id int
  name text);
CREATE TABLE ok3 (id int REFERENCES ok1);
CREATE INDEX ON ok1 ();
CREATE VIEW broken_view AS SELECT FROM WHERE;
CREATE TABLE ok4 (id int);
ALTER TABLE ok1 ADD CONSTRAINT PRIMARY KEY;
CREATE TABLE (id int);
CREATE TABLE select (id int);
CREATE TABLE ok5 ("" int);
