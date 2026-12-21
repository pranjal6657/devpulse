package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
)

// ---------- helpers ----------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, 400, "request body must be valid JSON")
		return false
	}
	return true
}

func pid(r *http.Request) int { n, _ := strconv.Atoi(chi.URLParam(r, "id")); return n }

func qint(r *http.Request, k string, d, max int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(k))
	if err != nil || n < 0 {
		return d
	}
	if n > max {
		return max
	}
	return n
}

func (s *Server) rows(w http.ResponseWriter, r *http.Request, sql string, args ...any) pgx.Rows {
	rows, err := s.db.Query(r.Context(), sql, args...)
	if err != nil {
		slog.Error("query failed", "err", err)
		fail(w, 500, "database error")
		return nil
	}
	return rows
}

func (s *Server) metricsMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		code := ww.Status()
		if code == 0 {
			code = 200
		}
		httpReqs.WithLabelValues(r.Method, chi.RouteContext(r.Context()).RoutePattern(), strconv.Itoa(code)).Inc()
	})
}

// demoFlaky cycles through healthy, slow and failing each minute so the demo shows every state.
func demoFlaky(w http.ResponseWriter, r *http.Request) {
	switch (time.Now().Unix() / 60) % 3 {
	case 1:
		time.Sleep(2 * time.Second)
	case 2:
		http.Error(w, "simulated outage", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ok"))
}

func (s *Server) backfillWorkspace(ctx context.Context, adminID int) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	for _, query := range []string{
		"UPDATE apps SET user_id=$1 WHERE user_id IS NULL",
		"UPDATE logs SET user_id=$1 WHERE user_id IS NULL",
		"UPDATE settings SET user_id=$1 WHERE user_id IS NULL",
	} {
		if _, err := tx.Exec(ctx, query, adminID); err != nil {
			return err
		}
	}
	for _, query := range []string{
		"ALTER TABLE apps ALTER COLUMN user_id SET NOT NULL",
		"ALTER TABLE logs ALTER COLUMN user_id SET NOT NULL",
		"ALTER TABLE settings ALTER COLUMN user_id SET NOT NULL",
	} {
		if _, err := tx.Exec(ctx, query); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Server) seed(ctx context.Context, adminID int) {
	var n int
	s.db.QueryRow(ctx, "SELECT count(*) FROM apps WHERE user_id=$1", adminID).Scan(&n)
	if n > 0 {
		return
	}
	s.exec(ctx, `INSERT INTO apps(user_id,name,url,description,interval_sec) VALUES
	($1,'DevPulse API','http://localhost:8080/healthz','Monitors itself and should stay up.',15),
	($1,'Flaky demo service','http://localhost:8080/demo/flaky','Cycles through healthy, slow and failing every minute so you can watch alerts and incidents appear.',10)`, adminID)
}
