package app

import (
	"encoding/json"
	"net/http"
	"time"
)

// ---------- summary, alerts, incidents ----------

func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := r.Context().Value(userKey{}).(User)
	counts := map[string]int{"UP": 0, "DOWN": 0, "DEGRADED": 0, "UNKNOWN": 0}
	rows := s.rows(w, r, "SELECT status,count(*) FROM apps WHERE user_id=$1 GROUP BY status", u.ID)
	if rows == nil {
		return
	}
	for rows.Next() {
		var st string
		var n int
		if rows.Scan(&st, &n) == nil {
			counts[st] = n
		}
	}
	rows.Close()
	var alerts, incidents int
	var avg, up float64
	s.db.QueryRow(ctx, "SELECT count(*) FROM alerts al JOIN apps a ON a.id=al.app_id WHERE a.user_id=$1 AND al.status='ACTIVE'", u.ID).Scan(&alerts)
	s.db.QueryRow(ctx, "SELECT count(*) FROM incidents i JOIN apps a ON a.id=i.app_id WHERE a.user_id=$1 AND i.status='OPEN'", u.ID).Scan(&incidents)
	s.db.QueryRow(ctx, "SELECT COALESCE(avg(c.latency_ms),0)::float8 FROM checks c JOIN apps a ON a.id=c.app_id WHERE a.user_id=$1 AND c.status<>'DOWN' AND c.checked_at>now()-interval '1 hour'", u.ID).Scan(&avg)
	s.db.QueryRow(ctx, "SELECT COALESCE(100.0*count(*) FILTER (WHERE c.status<>'DOWN')/NULLIF(count(*),0),0)::float8 FROM checks c JOIN apps a ON a.id=c.app_id WHERE a.user_id=$1 AND c.checked_at>now()-interval '24 hours'", u.ID).Scan(&up)
	type pt struct {
		T  time.Time `json:"t"`
		MS float64   `json:"ms"`
	}
	series := []pt{}
	if rows = s.rows(w, r, "SELECT date_trunc('minute',c.checked_at) t, avg(c.latency_ms)::float8 FROM checks c JOIN apps a ON a.id=c.app_id WHERE a.user_id=$1 AND c.status<>'DOWN' AND c.checked_at>now()-interval '60 minutes' GROUP BY t ORDER BY t", u.ID); rows == nil {
		return
	}
	for rows.Next() {
		var p pt
		if rows.Scan(&p.T, &p.MS) == nil {
			series = append(series, p)
		}
	}
	rows.Close()
	writeJSON(w, 200, map[string]any{"counts": counts, "total": counts["UP"] + counts["DOWN"] + counts["DEGRADED"] + counts["UNKNOWN"],
		"active_alerts": alerts, "open_incidents": incidents, "avg_latency_ms": avg, "uptime_24h": up, "latency_series": series})
}

type Alert struct {
	ID          int        `json:"id"`
	AppID       int        `json:"app_id"`
	AppName     string     `json:"app_name"`
	Title       string     `json:"title"`
	Severity    string     `json:"severity"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	ResolvedAt  *time.Time `json:"resolved_at"`
}

func (s *Server) listAlerts(w http.ResponseWriter, r *http.Request) {
	u := r.Context().Value(userKey{}).(User)
	q := "SELECT al.id,al.app_id,a.name,al.title,al.severity,al.description,al.status,al.created_at,al.resolved_at FROM alerts al JOIN apps a ON a.id=al.app_id WHERE a.user_id=$1"
	args := []any{u.ID}
	if r.URL.Query().Get("status") == "active" {
		q += " AND al.status='ACTIVE'"
	}
	rows := s.rows(w, r, q+" ORDER BY al.created_at DESC LIMIT 100", args...)
	if rows == nil {
		return
	}
	defer rows.Close()
	out := []Alert{}
	for rows.Next() {
		var a Alert
		if rows.Scan(&a.ID, &a.AppID, &a.AppName, &a.Title, &a.Severity, &a.Description, &a.Status, &a.CreatedAt, &a.ResolvedAt) == nil {
			out = append(out, a)
		}
	}
	writeJSON(w, 200, out)
}

type Event struct {
	Message string    `json:"message"`
	At      time.Time `json:"at"`
}

type Incident struct {
	ID         int             `json:"id"`
	AppID      int             `json:"app_id"`
	AppName    string          `json:"app_name"`
	Title      string          `json:"title"`
	Severity   string          `json:"severity"`
	Status     string          `json:"status"`
	CreatedAt  time.Time       `json:"created_at"`
	ResolvedAt *time.Time      `json:"resolved_at"`
	Events     []Event         `json:"events"`
	Analysis   json.RawMessage `json:"analysis,omitempty"`
}

func (s *Server) listIncidents(w http.ResponseWriter, r *http.Request) {
	u := r.Context().Value(userKey{}).(User)
	rows := s.rows(w, r, "SELECT i.id,i.app_id,a.name,i.title,i.severity,i.status,i.created_at,i.resolved_at FROM incidents i JOIN apps a ON a.id=i.app_id WHERE a.user_id=$1 ORDER BY i.created_at DESC LIMIT $2", u.ID, qint(r, "limit", 30, 100))
	if rows == nil {
		return
	}
	out := []Incident{}
	for rows.Next() {
		i := Incident{Events: []Event{}}
		if rows.Scan(&i.ID, &i.AppID, &i.AppName, &i.Title, &i.Severity, &i.Status, &i.CreatedAt, &i.ResolvedAt) == nil {
			out = append(out, i)
		}
	}
	rows.Close()
	for k := range out {
		ev, err := s.db.Query(r.Context(), "SELECT ev.message,ev.created_at FROM incident_events ev JOIN incidents i ON i.id=ev.incident_id JOIN apps a ON a.id=i.app_id WHERE ev.incident_id=$1 AND a.user_id=$2 ORDER BY ev.id", out[k].ID, u.ID)
		if err != nil {
			continue
		}
		for ev.Next() {
			var e Event
			if ev.Scan(&e.Message, &e.At) == nil {
				out[k].Events = append(out[k].Events, e)
			}
		}
		ev.Close()
	}
	if ids := incidentIDs(out); len(ids) > 0 {
		if ar, err := s.db.Query(r.Context(), "SELECT DISTINCT ON (ar.incident_id) ar.incident_id,ar.analysis FROM ai_analyses ar JOIN incidents i ON i.id=ar.incident_id JOIN apps a ON a.id=i.app_id WHERE a.user_id=$2 AND ar.incident_id=ANY($1) ORDER BY ar.incident_id,ar.created_at DESC", ids, u.ID); err == nil {
			found := map[int]json.RawMessage{}
			for ar.Next() {
				var id int
				var raw []byte
				if ar.Scan(&id, &raw) == nil {
					found[id] = json.RawMessage(append([]byte(nil), raw...))
				}
			}
			ar.Close()
			for k := range out {
				out[k].Analysis = found[out[k].ID]
			}
		}
	}
	writeJSON(w, 200, out)
}

func incidentIDs(l []Incident) []int {
	ids := make([]int, 0, len(l))
	for _, i := range l {
		ids = append(ids, i.ID)
	}
	return ids
}
