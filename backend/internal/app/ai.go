package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"devpulse/internal/ai"
	"github.com/jackc/pgx/v5"
)

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Hostname() // never send the path, query or credentials of a URL to an AI provider
	}
	return ""
}

func (s *Server) column(ctx context.Context, sql string, args ...any) []string {
	out := []string{}
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if rows.Scan(&v) == nil {
			out = append(out, v)
		}
	}
	return out
}

func (s *Server) analyzeIncident(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), pid(r)
	u := r.Context().Value(userKey{}).(User)
	var appID int
	var name, rawURL, status string
	var started time.Time
	var ended *time.Time
	err := s.db.QueryRow(ctx, "SELECT i.app_id,a.name,a.url,i.status,i.created_at,i.resolved_at FROM incidents i JOIN apps a ON a.id=i.app_id WHERE i.id=$1 AND a.user_id=$2", id, u.ID).Scan(&appID, &name, &rawURL, &status, &started, &ended)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 404, "Incident not found.")
		return
	}
	if err != nil {
		slog.Error("analysis lookup failed", "err", err)
		fail(w, 500, "Something went wrong. Please try again.")
		return
	}
	in := ai.Input{App: name, Host: hostOf(rawURL), Open: status == "OPEN", Started: started, Ended: ended}
	in.Events = s.column(ctx, "SELECT ev.message FROM incident_events ev JOIN incidents i ON i.id=ev.incident_id JOIN apps a ON a.id=i.app_id WHERE ev.incident_id=$1 AND a.user_id=$2 ORDER BY ev.id", id, u.ID)
	in.Errors = s.column(ctx, "SELECT CASE WHEN c.error<>'' THEN c.error ELSE 'HTTP '||c.status_code END FROM checks c JOIN apps a ON a.id=c.app_id WHERE c.app_id=$1 AND a.user_id=$3 AND c.status='DOWN' AND c.checked_at>=$2 ORDER BY c.checked_at DESC LIMIT 10", appID, started, u.ID)
	in.Logs = s.column(ctx, "SELECT l.level||': '||l.message FROM logs l WHERE l.app_id=$1 AND l.user_id=$3 AND l.level IN ('WARN','ERROR') AND l.created_at>=$2 ORDER BY l.created_at DESC LIMIT 10", appID, started.Add(-10*time.Minute), u.ID)

	actx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	res := s.ai.Analyze(actx, in)
	b, _ := json.Marshal(res)
	if _, err := s.exec(ctx, "INSERT INTO ai_analyses(incident_id,provider,analysis) VALUES($1,$2,$3)", id, res.Provider, string(b)); err != nil {
		slog.Warn("could not store the analysis", "incident", id)
	}
	writeJSON(w, 200, res)
}
