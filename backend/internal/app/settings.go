package app

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
)

func (s *Server) settingInt(ctx context.Context, userID int, key string, fallback int) (int, error) {
	var value int
	err := s.db.QueryRow(ctx, "SELECT COALESCE((SELECT value::int FROM settings WHERE user_id=$1 AND key=$2),$3)", userID, key, fallback).Scan(&value)
	return value, err
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	u := r.Context().Value(userKey{}).(User)
	slowMS, err := s.settingInt(r.Context(), u.ID, "slow_ms", s.cfg.SlowMS)
	if err != nil {
		slog.Error("workspace settings lookup failed", "err", err)
		fail(w, 500, "Could not load settings.")
		return
	}
	retentionDays, err := s.settingInt(r.Context(), u.ID, "retention_days", s.cfg.RetentionDays)
	if err != nil {
		slog.Error("workspace settings lookup failed", "err", err)
		fail(w, 500, "Could not load settings.")
		return
	}
	writeJSON(w, 200, map[string]any{
		"slow_ms":               slowMS,
		"retention_days":        retentionDays,
		"webhook_configured":    s.cfg.WebhookURL != "",
		"ingest_enabled":        s.cfg.IngestKey != "",
		"ai_provider":           s.ai.Provider(),
		"allow_private_targets": allowPrivate && u.ID == s.adminID,
		"can_test_webhook":      u.ID == s.adminID,
	})
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SlowMS        int `json:"slow_ms"`
		RetentionDays int `json:"retention_days"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.SlowMS < 100 || in.SlowMS > 30000 {
		fail(w, 400, "Slow threshold must be between 100 and 30000 ms.")
		return
	}
	if in.RetentionDays < 1 || in.RetentionDays > 90 {
		fail(w, 400, "Retention must be between 1 and 90 days.")
		return
	}
	u := r.Context().Value(userKey{}).(User)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		slog.Error("workspace settings transaction failed", "err", err)
		fail(w, 500, "Could not save settings.")
		return
	}
	defer tx.Rollback(context.Background())
	for key, value := range map[string]int{"slow_ms": in.SlowMS, "retention_days": in.RetentionDays} {
		if _, err := tx.Exec(r.Context(), "INSERT INTO settings(user_id,key,value) VALUES($1,$2,$3) ON CONFLICT (user_id,key) DO UPDATE SET value=EXCLUDED.value", u.ID, key, strconv.Itoa(value)); err != nil {
			slog.Error("workspace settings save failed", "err", err)
			fail(w, 500, "Could not save settings.")
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		slog.Error("workspace settings commit failed", "err", err)
		fail(w, 500, "Could not save settings.")
		return
	}
	s.getSettings(w, r)
}

func (s *Server) testWebhook(w http.ResponseWriter, r *http.Request) {
	u := r.Context().Value(userKey{}).(User)
	if u.ID != s.adminID {
		fail(w, 403, "Only the administrator can test the server notification webhook.")
		return
	}
	if s.cfg.WebhookURL == "" {
		fail(w, 400, "No WEBHOOK_URL is configured on the server.")
		return
	}
	s.notify("DevPulse test notification. Alerts will arrive here.")
	writeJSON(w, 200, map[string]string{"status": "sent"})
}
