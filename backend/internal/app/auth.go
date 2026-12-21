package app

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"devpulse/internal/security"
	"github.com/jackc/pgx/v5"
)

const (
	cookieName = "dp_session"
	badLogin   = "Invalid email or password."
)

var errNoSession = errors.New("no session")

type User struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
}

type userKey struct{}

// bootstrapAdmin creates the first account and assigns its configured email.
func (s *Server) bootstrapAdmin(ctx context.Context) error {
	var n int
	if err := s.db.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&n); err != nil {
		return err
	}
	if !validEmail(s.cfg.AdminEmail) {
		return errors.New("ADMIN_EMAIL must be a valid email address")
	}
	if n > 0 {
		tag, err := s.db.Exec(ctx, "UPDATE users SET email=$1 WHERE username=$2 AND email IS DISTINCT FROM $1", s.cfg.AdminEmail, s.cfg.AdminUsername)
		if err != nil {
			return errors.New("could not assign ADMIN_EMAIL to the configured admin account")
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			if err := s.db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE username=$1 AND email=$2)", s.cfg.AdminUsername, s.cfg.AdminEmail).Scan(&exists); err != nil {
				return err
			}
			if !exists {
				return errors.New("ADMIN_USERNAME must match an existing account so ADMIN_EMAIL can be assigned")
			}
		}
		return nil
	}
	pw, generated := s.cfg.AdminPassword, false
	if pw == "" {
		pw, generated = security.RandomToken(12), true
	}
	if len(pw) < 10 || len(s.cfg.AdminUsername) < 3 {
		return errors.New("ADMIN_PASSWORD must be at least 10 characters and ADMIN_USERNAME at least 3")
	}
	hash, err := security.HashPassword(pw)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, "INSERT INTO users(username,email,password_hash) VALUES($1,$2,$3)", s.cfg.AdminUsername, s.cfg.AdminEmail, hash); err != nil {
		return err
	}
	if generated {
		slog.Warn("Created the admin account with a generated password. Sign in, then change it in Settings.", "username", s.cfg.AdminUsername, "password", pw)
	} else {
		slog.Info("Created the admin account", "username", s.cfg.AdminUsername)
	}
	return nil
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	ctx := r.Context()
	var id, failed int
	var username, hash string
	var locked *time.Time
	err := s.db.QueryRow(ctx, "SELECT id,username,password_hash,failed_attempts,locked_until FROM users WHERE lower(email)=$1", in.Email).Scan(&id, &username, &hash, &failed, &locked)
	if errors.Is(err, pgx.ErrNoRows) {
		security.VerifyPassword(in.Password, security.DummyHash) // same time as a real check, so emails cannot be guessed
		fail(w, 401, badLogin)
		return
	}
	if err != nil {
		slog.Error("login lookup failed", "err", err)
		fail(w, 500, "Something went wrong. Please try again.")
		return
	}
	if locked != nil && locked.After(time.Now()) {
		fail(w, 429, "Too many failed attempts. Try again in a few minutes.")
		return
	}
	if !security.VerifyPassword(in.Password, hash) {
		s.exec(ctx, "UPDATE users SET locked_until=CASE WHEN failed_attempts+1>=5 THEN now()+interval '15 minutes' ELSE locked_until END, failed_attempts=CASE WHEN failed_attempts+1>=5 THEN 0 ELSE failed_attempts+1 END WHERE id=$1", id)
		slog.Warn("failed login", "email", in.Email, "ip", clientIP(r))
		fail(w, 401, badLogin)
		return
	}
	s.exec(ctx, "UPDATE users SET failed_attempts=0,locked_until=NULL,last_login_at=now() WHERE id=$1", id)
	if err := s.startSession(w, r, id); err != nil {
		fail(w, 500, "Could not start a session. Please try again.")
		return
	}
	writeJSON(w, 200, User{ID: id, Username: username, Email: in.Email})
}

func validUsername(username string) bool {
	if len(username) < 3 || len(username) > 40 {
		return false
	}
	for _, c := range username {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if !validUsername(in.Username) {
		fail(w, 400, "Username must be 3 to 40 characters and use letters, numbers, dots, underscores or hyphens.")
		return
	}
	if !validEmail(in.Email) {
		fail(w, 400, "Enter a valid email address.")
		return
	}
	if n := len(in.Password); n < 10 || n > 128 {
		fail(w, 400, "Password must be 10 to 128 characters.")
		return
	}
	if strings.EqualFold(in.Password, in.Username) || strings.EqualFold(in.Password, in.Email) {
		fail(w, 400, "Choose a password that differs from your username and email.")
		return
	}
	hash, err := security.HashPassword(in.Password)
	if err != nil {
		fail(w, 500, "Could not create the account. Please try again.")
		return
	}
	var id int
	err = s.db.QueryRow(r.Context(), "INSERT INTO users(username,email,password_hash) VALUES($1,$2,$3) ON CONFLICT DO NOTHING RETURNING id", in.Username, in.Email, hash).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, 409, "That username or email is already registered.")
		return
	}
	if err != nil {
		slog.Error("account registration failed", "err", err)
		fail(w, 500, "Could not create the account. Please try again.")
		return
	}
	if err := s.startSession(w, r, id); err != nil {
		fail(w, 500, "Account created, but could not start a session. Please sign in.")
		return
	}
	writeJSON(w, 201, User{ID: id, Username: in.Username, Email: in.Email})
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID int) error {
	token := security.RandomToken(32)
	exp := time.Now().Add(time.Duration(s.cfg.SessionHours) * time.Hour)
	ua := r.UserAgent()
	if len(ua) > 200 {
		ua = ua[:200]
	}
	if _, err := s.exec(r.Context(), "INSERT INTO sessions(token_hash,user_id,expires_at,ip,user_agent) VALUES($1,$2,$3,$4,$5)", security.HashToken(token), userID, exp, clientIP(r), ua); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", Expires: exp, HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
	return nil
}

func (s *Server) sessionUser(r *http.Request) (User, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return User{}, errNoSession
	}
	var u User
	err = s.db.QueryRow(r.Context(), "SELECT u.id,u.username,u.email FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=$1 AND s.expires_at>now()", security.HashToken(c.Value)).Scan(&u.ID, &u.Username, &u.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, errNoSession
	}
	return u, err
}

// requireSession lets only signed-in users through. Changing requests also need the custom header,
// which a malicious website cannot add (a second layer on top of SameSite=Strict cookies).
func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := s.sessionUser(r)
		if errors.Is(err, errNoSession) {
			fail(w, 401, "Sign in required.")
			return
		}
		if err != nil {
			slog.Error("session lookup failed", "err", err)
			fail(w, 500, "Something went wrong. Please try again.")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-Requested-With") != "devpulse" {
			fail(w, 403, "Missing request header.")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, r.Context().Value(userKey{}).(User))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Requested-With") != "devpulse" {
		fail(w, 403, "Missing request header.")
		return
	}
	if c, err := r.Cookie(cookieName); err == nil {
		s.exec(r.Context(), "DELETE FROM sessions WHERE token_hash=$1", security.HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(204)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	u := r.Context().Value(userKey{}).(User)
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !decode(w, r, &in) {
		return
	}
	if n := len(in.New); n < 10 || n > 128 {
		fail(w, 400, "New password must be 10 to 128 characters.")
		return
	}
	if strings.EqualFold(in.New, u.Email) || strings.EqualFold(in.New, u.Username) || in.New == in.Current {
		fail(w, 400, "Choose a password that differs from your username, email and current password.")
		return
	}
	var hash string
	if err := s.db.QueryRow(r.Context(), "SELECT password_hash FROM users WHERE id=$1", u.ID).Scan(&hash); err != nil {
		fail(w, 500, "Something went wrong. Please try again.")
		return
	}
	if !security.VerifyPassword(in.Current, hash) {
		fail(w, 403, "Current password is incorrect.")
		return
	}
	nh, err := security.HashPassword(in.New)
	if err != nil {
		fail(w, 500, "Something went wrong. Please try again.")
		return
	}
	if _, err := s.exec(r.Context(), "UPDATE users SET password_hash=$2 WHERE id=$1", u.ID, nh); err != nil {
		fail(w, 500, "Could not update the password.")
		return
	}
	cur := ""
	if c, err := r.Cookie(cookieName); err == nil {
		cur = c.Value
	}
	s.exec(r.Context(), "DELETE FROM sessions WHERE user_id=$1 AND token_hash<>$2", u.ID, security.HashToken(cur)) // sign out other devices
	w.WriteHeader(204)
}

// ingestKey protects POST /api/ingest/logs. It is a separate, limited credential for your services.
func (s *Server) ingestKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.IngestKey == "" {
			fail(w, 403, "Log ingestion is disabled. Set INGEST_KEY on the server.")
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-API-Key")), []byte(s.cfg.IngestKey)) != 1 {
			fail(w, 401, "Missing or invalid API key.")
			return
		}
		next.ServeHTTP(w, r)
	})
}
