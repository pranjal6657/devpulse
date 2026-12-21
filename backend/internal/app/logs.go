package app

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ---------- logs ----------

type LogEntry struct {
	ID        int64     `json:"id"`
	AppID     *int      `json:"app_id"`
	AppName   string    `json:"app_name"`
	Level     string    `json:"level"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Server) listLogs(w http.ResponseWriter, r *http.Request) {
	u := r.Context().Value(userKey{}).(User)
	qs := r.URL.Query()
	q := "SELECT l.id,l.app_id,COALESCE(a.name,''),l.level,l.message,l.created_at FROM logs l LEFT JOIN apps a ON a.id=l.app_id WHERE l.user_id=$1"
	args := []any{u.ID}
	add := func(cond string, v any) {
		args = append(args, v)
		q += " AND " + strings.Replace(cond, "?", "$"+strconv.Itoa(len(args)), 1)
	}
	if n, err := strconv.Atoi(qs.Get("app_id")); err == nil {
		add("l.app_id=?", n)
	}
	if lv := strings.ToUpper(qs.Get("level")); lv == "INFO" || lv == "WARN" || lv == "ERROR" {
		add("l.level=?", lv)
	}
	if v := strings.TrimSpace(qs.Get("q")); v != "" {
		add("l.message ILIKE ?", "%"+v+"%")
	}
	args = append(args, qint(r, "limit", 50, 200), qint(r, "offset", 0, 100000))
	rows := s.rows(w, r, q+" ORDER BY l.created_at DESC, l.id DESC LIMIT $"+strconv.Itoa(len(args)-1)+" OFFSET $"+strconv.Itoa(len(args)), args...)
	if rows == nil {
		return
	}
	defer rows.Close()
	out := []LogEntry{}
	for rows.Next() {
		var l LogEntry
		if rows.Scan(&l.ID, &l.AppID, &l.AppName, &l.Level, &l.Message, &l.CreatedAt) == nil {
			out = append(out, l)
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) addLog(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AppID   *int   `json:"app_id"`
		Level   string `json:"level"`
		Message string `json:"message"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Level = strings.ToUpper(in.Level)
	if in.Level != "INFO" && in.Level != "WARN" && in.Level != "ERROR" {
		fail(w, 400, "Level must be INFO, WARN or ERROR.")
		return
	}
	if in.Message = strings.TrimSpace(in.Message); in.Message == "" || len(in.Message) > 2000 {
		fail(w, 400, "Message must be 1 to 2000 characters.")
		return
	}
	var tagRows int64
	if in.AppID == nil {
		tag, err := s.exec(r.Context(), "INSERT INTO logs(user_id,level,message) VALUES($1,$2,$3)", s.adminID, in.Level, in.Message)
		if err == nil {
			tagRows = tag.RowsAffected()
		} else {
			fail(w, 500, "Could not store the log.")
			return
		}
	} else {
		tag, err := s.exec(r.Context(), "INSERT INTO logs(user_id,app_id,level,message) SELECT user_id,id,$3,$4 FROM apps WHERE id=$1 AND user_id=$2", *in.AppID, s.adminID, in.Level, in.Message)
		if err != nil {
			fail(w, 500, "Could not store the log.")
			return
		}
		tagRows = tag.RowsAffected()
	}
	if tagRows == 0 {
		fail(w, 400, "Could not store the log. Check that app_id exists.")
		return
	}
	writeJSON(w, 201, map[string]string{"status": "stored"})
}
