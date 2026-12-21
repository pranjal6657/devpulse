package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"devpulse/internal/security"
	"github.com/jackc/pgx/v5"
)

const resetResponse = "If an account exists for that email, a reset link has been sent."

func validEmail(email string) bool {
	if len(email) > 254 {
		return false
	}
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email && strings.Contains(email, "@")
}

func parsePasswordResetBase(publicURL string) (*url.URL, error) {
	u, err := url.Parse(publicURL)
	if err != nil {
		return nil, errors.New("PUBLIC_URL must use HTTPS and must not include credentials, query, or fragment; HTTP is allowed only for localhost or loopback during local development")
	}
	host := u.Hostname()
	localHost := strings.EqualFold(host, "localhost")
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		localHost = true
	}
	if (!strings.EqualFold(u.Scheme, "https") && !(strings.EqualFold(u.Scheme, "http") && localHost)) ||
		u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("PUBLIC_URL must use HTTPS and must not include credentials, query, or fragment; HTTP is allowed only for localhost or loopback during local development")
	}
	return u, nil
}

func passwordResetLink(publicURL, token string) (string, error) {
	u, err := parsePasswordResetBase(publicURL)
	if err != nil {
		return "", err
	}
	u.Path = path.Join(u.Path, "login.html")
	u.RawPath = ""
	q := u.Query()
	q.Set("reset", token)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func (s *Server) requestPasswordReset(w http.ResponseWriter, r *http.Request) {
	if s.cfg.SMTPHost == "" || s.cfg.SMTPFrom == "" {
		fail(w, http.StatusServiceUnavailable, "Password recovery is not configured. Contact your administrator.")
		return
	}
	var in struct {
		Email string `json:"email"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if !validEmail(in.Email) {
		fail(w, http.StatusBadRequest, "Enter a valid email address.")
		return
	}

	var userID int
	err := s.db.QueryRow(r.Context(), "SELECT id FROM users WHERE lower(email)=$1", in.Email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusOK, map[string]string{"message": resetResponse})
		return
	}
	if err != nil {
		slog.Error("password reset lookup failed", "err", err)
		fail(w, http.StatusInternalServerError, "Something went wrong. Please try again.")
		return
	}

	token := security.RandomToken(32)
	tokenHash := security.HashToken(token)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		slog.Error("password reset transaction failed", "err", err)
		fail(w, http.StatusInternalServerError, "Something went wrong. Please try again.")
		return
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(r.Context(), "DELETE FROM password_reset_tokens WHERE user_id=$1", userID); err != nil {
		slog.Error("password reset token cleanup failed", "err", err)
		fail(w, http.StatusInternalServerError, "Something went wrong. Please try again.")
		return
	}
	if _, err := tx.Exec(r.Context(), "INSERT INTO password_reset_tokens(token_hash,user_id,expires_at) VALUES($1,$2,now()+interval '30 minutes')", tokenHash, userID); err != nil {
		slog.Error("password reset token creation failed", "err", err)
		fail(w, http.StatusInternalServerError, "Something went wrong. Please try again.")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		slog.Error("password reset token commit failed", "err", err)
		fail(w, http.StatusInternalServerError, "Something went wrong. Please try again.")
		return
	}

	link, err := passwordResetLink(s.cfg.PublicURL, token)
	if err == nil {
		err = s.sendPasswordResetEmail(r.Context(), in.Email, link)
	}
	if err != nil {
		slog.Error("password reset email delivery failed", "err", err)
		if _, deleteErr := s.db.Exec(r.Context(), "DELETE FROM password_reset_tokens WHERE token_hash=$1", tokenHash); deleteErr != nil {
			slog.Error("failed to remove undelivered password reset token", "err", deleteErr)
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": resetResponse})
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Token == "" {
		fail(w, http.StatusBadRequest, "This reset link is invalid or has expired. Request a new one.")
		return
	}
	if n := len(in.Password); n < 10 || n > 128 {
		fail(w, http.StatusBadRequest, "Password must be 10 to 128 characters.")
		return
	}
	hash, err := security.HashPassword(in.Password)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Could not reset the password. Please try again.")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		slog.Error("password reset transaction failed", "err", err)
		fail(w, http.StatusInternalServerError, "Something went wrong. Please try again.")
		return
	}
	defer tx.Rollback(context.Background())

	var userID int
	err = tx.QueryRow(r.Context(), "SELECT user_id FROM password_reset_tokens WHERE token_hash=$1 AND expires_at>now() FOR UPDATE", security.HashToken(in.Token)).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, http.StatusBadRequest, "This reset link is invalid or has expired. Request a new one.")
		return
	}
	if err != nil {
		slog.Error("password reset token lookup failed", "err", err)
		fail(w, http.StatusInternalServerError, "Something went wrong. Please try again.")
		return
	}
	var username, email string
	if err := tx.QueryRow(r.Context(), "SELECT username,email FROM users WHERE id=$1", userID).Scan(&username, &email); err != nil {
		slog.Error("password reset account lookup failed", "err", err)
		fail(w, http.StatusInternalServerError, "Something went wrong. Please try again.")
		return
	}
	if strings.EqualFold(in.Password, email) || strings.EqualFold(in.Password, username) {
		fail(w, http.StatusBadRequest, "Choose a password that differs from your username and email.")
		return
	}
	if _, err := tx.Exec(r.Context(), "UPDATE users SET password_hash=$2,failed_attempts=0,locked_until=NULL WHERE id=$1", userID, hash); err != nil {
		slog.Error("password reset update failed", "err", err)
		fail(w, http.StatusInternalServerError, "Could not reset the password. Please try again.")
		return
	}
	if _, err := tx.Exec(r.Context(), "DELETE FROM password_reset_tokens WHERE user_id=$1", userID); err != nil {
		slog.Error("password reset token deletion failed", "err", err)
		fail(w, http.StatusInternalServerError, "Could not reset the password. Please try again.")
		return
	}
	if _, err := tx.Exec(r.Context(), "DELETE FROM sessions WHERE user_id=$1", userID); err != nil {
		slog.Error("password reset session cleanup failed", "err", err)
		fail(w, http.StatusInternalServerError, "Could not reset the password. Please try again.")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		slog.Error("password reset commit failed", "err", err)
		fail(w, http.StatusInternalServerError, "Could not reset the password. Please try again.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) sendPasswordResetEmail(ctx context.Context, recipient, link string) error {
	from, err := mail.ParseAddress(s.cfg.SMTPFrom)
	if err != nil {
		return errors.New("SMTP_FROM must be a valid email address")
	}
	to, err := mail.ParseAddress(recipient)
	if err != nil {
		return err
	}
	port, err := strconv.Atoi(s.cfg.SMTPPort)
	if err != nil || port < 1 || port > 65535 {
		return errors.New("SMTP_PORT must be between 1 and 65535")
	}
	if (s.cfg.SMTPUsername == "") != (s.cfg.SMTPPassword == "") {
		return errors.New("SMTP_USERNAME and SMTP_PASSWORD must both be set or both be empty")
	}
	host := s.cfg.SMTPHost
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer client.Close()
	if ok, _ := client.Extension("STARTTLS"); !ok {
		return errors.New("SMTP server does not support required STARTTLS")
	}
	if err := client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
		return err
	}
	if s.cfg.SMTPUsername != "" {
		auth := smtp.PlainAuth("", s.cfg.SMTPUsername, s.cfg.SMTPPassword, host)
		if err := client.Auth(auth); err != nil {
			return err
		}
	}
	if err := client.Mail(from.Address); err != nil {
		return err
	}
	if err := client.Rcpt(to.Address); err != nil {
		return err
	}
	body, err := client.Data()
	if err != nil {
		return err
	}
	message := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: Reset your DevPulse password\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nReset your DevPulse password using this one-time link (it expires in 30 minutes):\r\n\r\n%s\r\n\r\nIf you did not request this, you can ignore this email.\r\n", from.String(), to.String(), link)
	if _, err := fmt.Fprint(body, message); err != nil {
		body.Close()
		return err
	}
	return body.Close()
}
