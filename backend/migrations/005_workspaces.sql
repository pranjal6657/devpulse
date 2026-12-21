ALTER TABLE apps ADD COLUMN user_id INT REFERENCES users(id) ON DELETE CASCADE;
CREATE INDEX apps_owner_name ON apps(user_id,name);

ALTER TABLE logs ADD COLUMN user_id INT REFERENCES users(id) ON DELETE CASCADE;
CREATE INDEX logs_owner_time ON logs(user_id,created_at DESC);

ALTER TABLE settings ADD COLUMN user_id INT REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE settings DROP CONSTRAINT settings_pkey;
CREATE UNIQUE INDEX settings_owner_key ON settings(user_id,key);
