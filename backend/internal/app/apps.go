package app

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type scanner interface{ Scan(dest ...any) error }

type App struct {
	ID          int        `json:"id"`
	UserID      int        `json:"-"`
	Name        string     `json:"name"`
	URL         string     `json:"url"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	IntervalSec int        `json:"interval_sec"`
	LastChecked *time.Time `json:"last_checked"`
	LatencyMS   *int       `json:"latency_ms"`
	CreatedAt   time.Time  `json:"created_at"`
	Recent      []string   `json:"recent"`
}

const appCols = "id,user_id,name,url,description,status,interval_sec,last_checked,last_latency_ms,created_at"

func scanApp(r scanner) (App, error) {
	var a App
	err := r.Scan(&a.ID, &a.UserID, &a.Name, &a.URL, &a.Description, &a.Status, &a.IntervalSec, &a.LastChecked, &a.LatencyMS, &a.CreatedAt)
	return a, err
}

// ---------- applications ----------

type appIn struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Description string `json:"description"`
	IntervalSec int    `json:"interval_sec"`
}

func (in *appIn) validate() string {
	in.Name, in.URL = strings.TrimSpace(in.Name), strings.TrimSpace(in.URL)
	if len(in.Name) < 1 || len(in.Name) > 80 {
		return "Name must be 1 to 80 characters."
	}
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "URL must start with http:// or https://."
	}
	if in.IntervalSec == 0 {
		in.IntervalSec = 30
	}
	if in.IntervalSec < 5 || in.IntervalSec > 3600 {
		return "Check interval must be between 5 and 3600 seconds."
	}
	if len(in.Description) > 300 {
		return "Description must be 300 characters or fewer."
	}
	return ""
}

func (s *Server) listApps(w http.ResponseWriter, r *http.Request) {
	u := r.Context().Value(userKey{}).(User)
	rows := s.rows(w, r, "SELECT "+appCols+" FROM apps WHERE user_id=$1 ORDER BY name", u.ID)
	if rows == nil {
		return
	}
	defer rows.Close()
	out := []App{}
	for rows.Next() {
		if a, err := scanApp(rows); err == nil {
			out = append(out, a)
		}
	}
	rows.Close()
	recent := map[int][]string{} // last 30 results per app, newest first, for the status bars
	if rc, err := s.db.Query(r.Context(), "SELECT app_id,status FROM (SELECT c.app_id,c.status,row_number() OVER (PARTITION BY c.app_id ORDER BY c.checked_at DESC) rn FROM checks c JOIN apps a ON a.id=c.app_id WHERE a.user_id=$1 AND c.checked_at>now()-interval '1 day') t WHERE rn<=30 ORDER BY app_id,rn", u.ID); err == nil {
		for rc.Next() {
			var id int
			var st string
			if rc.Scan(&id, &st) == nil {
				recent[id] = append(recent[id], st)
			}
		}
		rc.Close()
	}
	for i := range out {
		if out[i].Recent = recent[out[i].ID]; out[i].Recent == nil {
			out[i].Recent = []string{}
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) createApp(w http.ResponseWriter, r *http.Request) {
	var in appIn
	if !decode(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		fail(w, 400, msg)
		return
	}
	u := r.Context().Value(userKey{}).(User)
	a, err := scanApp(s.db.QueryRow(r.Context(), "INSERT INTO apps(user_id,name,url,description,interval_sec) VALUES($1,$2,$3,$4,$5) RETURNING "+appCols, u.ID, in.Name, in.URL, in.Description, in.IntervalSec))
	if err != nil {
		fail(w, 500, "Could not save the application.")
		return
	}
	go s.check(context.Background(), a)
	writeJSON(w, 201, a)
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := r.Context().Value(userKey{}).(User)
	a, err := scanApp(s.db.QueryRow(ctx, "SELECT "+appCols+" FROM apps WHERE id=$1 AND user_id=$2", pid(r), u.ID))
	if err != nil {
		fail(w, 404, "Application not found.")
		return
	}
	type chk struct {
		Status  string    `json:"status"`
		Code    int       `json:"status_code"`
		Latency int       `json:"latency_ms"`
		Error   string    `json:"error"`
		At      time.Time `json:"checked_at"`
	}
	checks := []chk{}
	rows := s.rows(w, r, "SELECT status,status_code,latency_ms,error,checked_at FROM checks WHERE app_id=$1 ORDER BY checked_at DESC LIMIT 40", a.ID)
	if rows == nil {
		return
	}
	for rows.Next() {
		var c chk
		if rows.Scan(&c.Status, &c.Code, &c.Latency, &c.Error, &c.At) == nil {
			checks = append(checks, c)
		}
	}
	rows.Close()
	var up float64
	s.db.QueryRow(ctx, "SELECT COALESCE(100.0*count(*) FILTER (WHERE status<>'DOWN')/NULLIF(count(*),0),0)::float8 FROM checks WHERE app_id=$1 AND checked_at>now()-interval '24 hours'", a.ID).Scan(&up)
	writeJSON(w, 200, map[string]any{"app": a, "checks": checks, "uptime_24h": up})
}

func (s *Server) updateApp(w http.ResponseWriter, r *http.Request) {
	var in appIn
	if !decode(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		fail(w, 400, msg)
		return
	}
	u := r.Context().Value(userKey{}).(User)
	a, err := scanApp(s.db.QueryRow(r.Context(), "UPDATE apps SET name=$2,url=$3,description=$4,interval_sec=$5 WHERE id=$1 AND user_id=$6 RETURNING "+appCols, pid(r), in.Name, in.URL, in.Description, in.IntervalSec, u.ID))
	if err != nil {
		fail(w, 404, "Application not found.")
		return
	}
	writeJSON(w, 200, a)
}

func (s *Server) deleteApp(w http.ResponseWriter, r *http.Request) {
	u := r.Context().Value(userKey{}).(User)
	tag, err := s.exec(r.Context(), "DELETE FROM apps WHERE id=$1 AND user_id=$2", pid(r), u.ID)
	if err != nil {
		fail(w, 500, "Could not delete the application.")
		return
	}
	if tag.RowsAffected() == 0 {
		fail(w, 404, "Application not found.")
		return
	}
	w.WriteHeader(204)
}

func (s *Server) checkNow(w http.ResponseWriter, r *http.Request) {
	u := r.Context().Value(userKey{}).(User)
	a, err := scanApp(s.db.QueryRow(r.Context(), "SELECT "+appCols+" FROM apps WHERE id=$1 AND user_id=$2", pid(r), u.ID))
	if err != nil {
		fail(w, 404, "Application not found.")
		return
	}
	s.check(r.Context(), a)
	a, _ = scanApp(s.db.QueryRow(r.Context(), "SELECT "+appCols+" FROM apps WHERE id=$1 AND user_id=$2", a.ID, u.ID))
	writeJSON(w, 200, a)
}
