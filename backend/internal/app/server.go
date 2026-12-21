
package app

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"devpulse/internal/ai"
	"devpulse/internal/migrate"
	"devpulse/migrations"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Server struct {
	db       *pgxpool.Pool
	cfg      Config
	ai       *ai.Analyzer
	loginLim *limiter
	adminID  int
}

// Run starts the API and the background workers.
func Run(ctx context.Context) error {
	cfg := LoadConfig()
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	if _, err := parsePasswordResetBase(cfg.PublicURL); err != nil {
		return err
	}

	pool, err := connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := migrate.Run(ctx, pool, migrations.FS); err != nil {
		return fmt.Errorf("migrations: %w", err)
	}

	s := &Server{
		db:       pool,
		cfg:      cfg,
		ai:       ai.New(cfg.AIProvider, cfg.AIBaseURL, cfg.AIModel, cfg.AIKey),
		loginLim: &limiter{max: 10},
	}

	allowPrivate = cfg.AllowPrivate

	if err := s.bootstrapAdmin(ctx); err != nil {
		return err
	}

	if err := pool.QueryRow(ctx, "SELECT id FROM users WHERE username=$1", cfg.AdminUsername).Scan(&s.adminID); err != nil {
		return fmt.Errorf("load admin workspace: %w", err)
	}

	if err := s.backfillWorkspace(ctx, s.adminID); err != nil {
		return fmt.Errorf("assign existing data to admin workspace: %w", err)
	}

	if cfg.SeedDemo {
		s.seed(ctx, s.adminID)
	}

	if !cfg.CookieSecure {
		slog.Warn("COOKIE_SECURE is false. Set it to true when the site is served over HTTPS.")
	}

	go s.worker(ctx)
	go s.retentionLoop(ctx)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      40 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errc := make(chan error, 1)
	go func() {
		errc <- srv.ListenAndServe()
	}()

	slog.Info("DevPulse API listening", "addr", srv.Addr, "ai", s.ai.Provider())

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		sc, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(sc)
	}
}

func connect(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("DATABASE_URL is not valid")
	}

	cfg.MaxConns, cfg.MinConns = 10, 1
	cfg.MaxConnLifetime, cfg.HealthCheckPeriod = time.Hour, time.Minute

	var last error

	for i := 1; i <= 30 && ctx.Err() == nil; i++ {
		pool, err := pgxpool.NewWithConfig(ctx, cfg)
		if err == nil {
			if err = pool.Ping(ctx); err == nil {
				return pool, nil
			}
			pool.Close()
		}

		last = err
		slog.Warn("waiting for the database", "attempt", i)
		time.Sleep(time.Second)
	}

	return nil, fmt.Errorf("database unreachable: %w", last)
}

func (s *Server) routes() http.Handler {
	lim := &limiter{max: s.cfg.RateLimit}
	r := chi.NewRouter()

	r.Use(middleware.Recoverer, middleware.Timeout(30*time.Second), s.metricsMW)

	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		fail(w, 404, "Not found.")
	})

	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		fail(w, 405, "Method not allowed.")
	})

	r.Get("/healthz", s.health)

	// Protected Prometheus metrics endpoint.
	r.Handle("/metrics", s.metricsAuth(promhttp.Handler()))

	r.Get("/demo/flaky", demoFlaky)

	r.Route("/api", func(r chi.Router) {
		r.Use(apiHeaders, lim.middleware)

		r.Route("/auth", func(r chi.Router) {
			r.With(s.loginLim.middleware).Post("/login", s.login)
			r.With(s.loginLim.middleware).Post("/register", s.register)
			r.With(s.loginLim.middleware).Post("/forgot-password", s.requestPasswordReset)
			r.With(s.loginLim.middleware).Post("/reset-password", s.resetPassword)
			r.Post("/logout", s.logout)

			r.Group(func(r chi.Router) {
				r.Use(s.requireSession)
				r.Get("/me", s.me)
				r.With(s.loginLim.middleware).Post("/password", s.changePassword)
			})
		})

		r.With(s.ingestKey).Post("/ingest/logs", s.addLog)

		r.Group(func(r chi.Router) {
			r.Use(s.requireSession)

			r.Get("/summary", s.summary)
			r.Get("/apps", s.listApps)
			r.Post("/apps", s.createApp)
			r.Get("/apps/{id}", s.getApp)
			r.Put("/apps/{id}", s.updateApp)
			r.Delete("/apps/{id}", s.deleteApp)
			r.Post("/apps/{id}/check", s.checkNow)
			r.Get("/alerts", s.listAlerts)
			r.Get("/incidents", s.listIncidents)
			r.Post("/incidents/{id}/analyze", s.analyzeIncident)
			r.Get("/logs", s.listLogs)
			r.Get("/settings", s.getSettings)
			r.Put("/settings", s.putSettings)
			r.Post("/settings/test-webhook", s.testWebhook)
		})
	})

	return r
}

func (s *Server) metricsAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.MetricsUsername == "" || s.cfg.MetricsPassword == "" {
			http.Error(w, "Metrics authentication not configured", http.StatusServiceUnavailable)
			return
		}

		username, password, ok := r.BasicAuth()

		if !ok ||
			subtle.ConstantTimeCompare([]byte(username), []byte(s.cfg.MetricsUsername)) != 1 ||
			subtle.ConstantTimeCompare([]byte(password), []byte(s.cfg.MetricsPassword)) != 1 {

			w.Header().Set("WWW-Authenticate", `Basic realm="DevPulse Metrics"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := s.db.Ping(ctx); err != nil {
		fail(w, 503, "Database unavailable.")
		return
	}

	writeJSON(w, 200, map[string]string{"status": "ok"})
}

// exec runs a write and logs failures once.
func (s *Server) exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	tag, err := s.db.Exec(ctx, sql, args...)

	if err != nil && ctx.Err() == nil {
		slog.Error("database write failed", "err", err)
	}

	return tag, err
}

func apiHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}

	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	return ip
}

// limiter allows max requests per client IP per minute.
type limiter struct {
	mu    sync.Mutex
	hits  map[string]int
	reset time.Time
	max   int
}

func (l *limiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if time.Now().After(l.reset) {
		l.hits, l.reset = map[string]int{}, time.Now().Add(time.Minute)
	}

	l.hits[ip]++
	return l.hits[ip] <= l.max
}

func (l *limiter) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.allow(clientIP(r)) {
			w.Header().Set("Retry-After", "60")
			fail(w, 429, "Too many requests. Try again in a minute.")
			return
		}

		next.ServeHTTP(w, r)
	})
}
