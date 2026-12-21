package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	httpReqs     = promauto.NewCounterVec(prometheus.CounterOpts{Name: "devpulse_http_requests_total", Help: "API requests."}, []string{"method", "route", "code"})
	checkTotal   = promauto.NewCounterVec(prometheus.CounterOpts{Name: "devpulse_health_checks_total", Help: "Health checks by result."}, []string{"app", "result"})
	appUp        = promauto.NewGaugeVec(prometheus.GaugeOpts{Name: "devpulse_app_up", Help: "1 when the app is not DOWN."}, []string{"app"})
	appLatency   = promauto.NewGaugeVec(prometheus.GaugeOpts{Name: "devpulse_app_latency_ms", Help: "Last response time in ms."}, []string{"app"})
	alertsActive = promauto.NewGauge(prometheus.GaugeOpts{Name: "devpulse_alerts_active", Help: "Currently active alerts."})
)

// allowPrivate lets checks reach localhost and private networks. Turn it off in production.
var allowPrivate = true

// ssrfGuard stops health checks from reaching cloud metadata (169.254.x.x) and other special addresses.
func ssrfGuard(network, address string, _ syscall.RawConn) error {
	return ssrfGuardPolicy(network, address, allowPrivate)
}

func ssrfGuardPolicy(network, address string, allowPrivateTargets bool) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); ip != nil && (ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() || (!allowPrivateTargets && (ip.IsLoopback() || ip.IsPrivate()))) {
		return fmt.Errorf("blocked address %s", host)
	}
	return nil
}

var client = &http.Client{
	Timeout:       8 * time.Second,
	Transport:     &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second, Control: ssrfGuard}).DialContext},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, // 3xx counts as healthy
}

var publicClient = &http.Client{
	Timeout: 8 * time.Second,
	Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second, Control: func(network, address string, _ syscall.RawConn) error {
		return ssrfGuardPolicy(network, address, false)
	}}).DialContext},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (s *Server) worker(ctx context.Context) {
	for ctx.Err() == nil {
		s.tick(ctx)
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

// classify turns a check result into a status. Kept separate so it is easy to test.
func classify(failed bool, code, ms, slowMS int) string {
	if failed || code >= 400 {
		return "DOWN"
	}
	if ms > slowMS {
		return "DEGRADED"
	}
	return "UP"
}

func (s *Server) tick(ctx context.Context) {
	rows, err := s.db.Query(ctx, "SELECT "+appCols+" FROM apps WHERE last_checked IS NULL OR last_checked + make_interval(secs => interval_sec) <= now()")
	if err != nil {
		return
	}
	var due []App
	for rows.Next() {
		if a, err := scanApp(rows); err == nil {
			due = append(due, a)
		}
	}
	rows.Close()
	var wg sync.WaitGroup
	for _, a := range due {
		s.exec(ctx, "UPDATE apps SET last_checked=now() WHERE id=$1", a.ID)
		wg.Add(1)
		go func(a App) { defer wg.Done(); s.check(ctx, a) }(a)
	}
	wg.Wait()
	var n int
	if s.db.QueryRow(ctx, "SELECT count(*) FROM alerts WHERE status='ACTIVE'").Scan(&n) == nil {
		alertsActive.Set(float64(n))
	}
}

// check pings one app, stores the result, then lets react() manage alerts and incidents.
func (s *Server) check(ctx context.Context, a App) {
	slowMS, err := s.settingInt(ctx, a.UserID, "slow_ms", s.cfg.SlowMS)
	if err != nil {
		slog.Error("workspace threshold lookup failed", "err", err, "app_id", a.ID)
		return
	}
	start := time.Now()
	var resp *http.Response
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err == nil {
		req.Header.Set("User-Agent", "DevPulse/1.0")
		checker := publicClient
		if a.UserID == s.adminID {
			checker = client
		}
		resp, err = checker.Do(req)
	}
	ms := int(time.Since(start).Milliseconds())
	code, errMsg := 0, ""
	if err != nil {
		errMsg = err.Error()
	} else {
		code = resp.StatusCode
		resp.Body.Close()
	}
	st := classify(err != nil, code, ms, slowMS)
	s.exec(ctx, "INSERT INTO checks(app_id,status,status_code,latency_ms,error) VALUES($1,$2,$3,$4,$5)", a.ID, st, code, ms, errMsg)
	s.exec(ctx, "UPDATE apps SET status=$2,last_checked=now(),last_latency_ms=$3 WHERE id=$1", a.ID, st, ms)
	checkTotal.WithLabelValues(a.Name, st).Inc()
	appLatency.WithLabelValues(a.Name).Set(float64(ms))
	if st == "DOWN" {
		appUp.WithLabelValues(a.Name).Set(0)
	} else {
		appUp.WithLabelValues(a.Name).Set(1)
	}
	reason := errMsg
	if reason == "" {
		reason = fmt.Sprintf("HTTP %d in %dms", code, ms)
	}
	s.react(ctx, a, st, reason)
}

func (s *Server) react(ctx context.Context, a App, st, reason string) {
	switch st {
	case "DOWN":
		s.raise(ctx, a, "down", "CRITICAL", a.Name+" is down", reason)
		s.resolveAlert(ctx, a, "slow")
		var id int
		err := s.db.QueryRow(ctx, "INSERT INTO incidents(app_id,title,severity) VALUES($1,$2,'CRITICAL') ON CONFLICT DO NOTHING RETURNING id", a.ID, a.Name+" is unreachable").Scan(&id)
		if err == nil { // only the first failing check opens an incident
			s.event(ctx, id, "Incident created")
			s.event(ctx, id, "Failure detected: "+reason)
			s.event(ctx, id, "Critical alert generated")
		}
	case "DEGRADED":
		s.recovered(ctx, a, reason)
		s.raise(ctx, a, "slow", "WARNING", a.Name+" is responding slowly", reason)
	default:
		s.recovered(ctx, a, reason)
		s.resolveAlert(ctx, a, "slow")
	}
	if a.Status != st && !(a.Status == "UNKNOWN" && st == "UP") {
		lvl := map[string]string{"DOWN": "ERROR", "DEGRADED": "WARN", "UP": "INFO"}[st]
		s.logf(ctx, a.UserID, a.ID, lvl, fmt.Sprintf("%s changed from %s to %s (%s)", a.Name, a.Status, st, reason))
	}
}

func (s *Server) raise(ctx context.Context, a App, kind, sev, title, desc string) {
	tag, err := s.exec(ctx, "INSERT INTO alerts(app_id,kind,title,severity,description) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", a.ID, kind, title, sev, desc)
	if err == nil && tag.RowsAffected() == 1 { // only new alerts notify, never duplicates
		s.notify(fmt.Sprintf("[%s] %s (%s)", sev, title, desc))
	}
}

// notify posts to a Slack/Discord-style webhook. The URL is a secret, so it is never logged.
func (s *Server) notify(msg string) {
	if s.cfg.WebhookURL == "" {
		return
	}
	go func() {
		b, _ := json.Marshal(map[string]string{"text": msg, "content": msg})
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Post(s.cfg.WebhookURL, "application/json", bytes.NewReader(b))
		if err != nil {
			slog.Warn("webhook delivery failed")
			return
		}
		resp.Body.Close()
	}()
}

func (s *Server) resolveAlert(ctx context.Context, a App, kind string) {
	s.exec(ctx, "UPDATE alerts SET status='RESOLVED',resolved_at=now() WHERE app_id=$1 AND kind=$2 AND status='ACTIVE'", a.ID, kind)
}

func (s *Server) recovered(ctx context.Context, a App, reason string) {
	s.resolveAlert(ctx, a, "down")
	var id int
	if s.db.QueryRow(ctx, "UPDATE incidents SET status='RESOLVED',resolved_at=now() WHERE app_id=$1 AND status='OPEN' RETURNING id", a.ID).Scan(&id) == nil {
		s.event(ctx, id, "Recovery detected: "+reason)
		s.event(ctx, id, "Alert resolved automatically")
		s.event(ctx, id, "Incident resolved")
		s.notify("Recovered: " + a.Name + " (" + reason + ")")
	}
}

func (s *Server) event(ctx context.Context, incident int, msg string) {
	s.exec(ctx, "INSERT INTO incident_events(incident_id,message) VALUES($1,$2)", incident, msg)
}

func (s *Server) logf(ctx context.Context, userID, appID int, level, msg string) {
	s.exec(ctx, "INSERT INTO logs(user_id,app_id,level,message) VALUES($1,$2,$3,$4)", userID, appID, level, msg)
}

// retentionLoop keeps the database from growing forever.
func (s *Server) retentionLoop(ctx context.Context) {
	for ctx.Err() == nil {
		s.exec(ctx, "DELETE FROM logs l WHERE l.created_at < now() - make_interval(days => COALESCE((SELECT value::int FROM settings WHERE user_id=l.user_id AND key='retention_days'),$1))", s.cfg.RetentionDays)
		s.exec(ctx, "DELETE FROM checks c USING apps a WHERE c.app_id=a.id AND c.checked_at < now() - make_interval(days => COALESCE((SELECT value::int FROM settings WHERE user_id=a.user_id AND key='retention_days'),$1))", s.cfg.RetentionDays)
		s.exec(ctx, "DELETE FROM sessions WHERE expires_at < now()")
		select {
		case <-ctx.Done():
		case <-time.After(time.Hour):
		}
	}
}
