ALTER TABLE databases ADD COLUMN engine TEXT NOT NULL DEFAULT 'postgres-host';
ALTER TABLE databases ADD COLUMN engine_user TEXT NOT NULL DEFAULT '';
ALTER TABLE databases ADD COLUMN engine_password TEXT NOT NULL DEFAULT '';
