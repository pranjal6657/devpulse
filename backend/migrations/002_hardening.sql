-- Data integrity: the database itself rejects impossible values.
ALTER TABLE apps ADD CONSTRAINT apps_status_chk CHECK (status IN ('UP','DOWN','DEGRADED','UNKNOWN'));
ALTER TABLE apps ADD CONSTRAINT apps_interval_chk CHECK (interval_sec BETWEEN 5 AND 3600);
ALTER TABLE checks ADD CONSTRAINT checks_status_chk CHECK (status IN ('UP','DOWN','DEGRADED'));
ALTER TABLE alerts ADD CONSTRAINT alerts_severity_chk CHECK (severity IN ('INFO','WARNING','CRITICAL'));
ALTER TABLE alerts ADD CONSTRAINT alerts_status_chk CHECK (status IN ('ACTIVE','RESOLVED'));
ALTER TABLE incidents ADD CONSTRAINT incidents_status_chk CHECK (status IN ('OPEN','RESOLVED'));
ALTER TABLE logs ADD CONSTRAINT logs_level_chk CHECK (level IN ('INFO','WARN','ERROR'));
-- Indexes for the dashboard's common queries.
CREATE INDEX IF NOT EXISTS alerts_status_time ON alerts(status, created_at DESC);
CREATE INDEX IF NOT EXISTS incidents_status_time ON incidents(status, created_at DESC);
CREATE INDEX IF NOT EXISTS logs_app_time ON logs(app_id, created_at DESC);
CREATE INDEX IF NOT EXISTS logs_level_time ON logs(level, created_at DESC);
CREATE INDEX IF NOT EXISTS incident_events_incident ON incident_events(incident_id, id);
