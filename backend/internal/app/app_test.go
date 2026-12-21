package app

import (
	"strings"
	"testing"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		failed         bool
		code, ms, slow int
		want           string
	}{
		{false, 200, 100, 1500, "UP"},
		{false, 301, 100, 1500, "UP"},
		{false, 200, 2000, 1500, "DEGRADED"},
		{false, 500, 50, 1500, "DOWN"},
		{false, 404, 50, 1500, "DOWN"},
		{true, 0, 8000, 1500, "DOWN"},
	}
	for _, c := range cases {
		if got := classify(c.failed, c.code, c.ms, c.slow); got != c.want {
			t.Errorf("classify(%v,%d,%d)=%s want %s", c.failed, c.code, c.ms, got, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	bad := []appIn{{Name: "", URL: "http://x.com"}, {Name: "a", URL: "ftp://x.com"}, {Name: "a", URL: "not a url"}, {Name: "a", URL: "http://x.com", IntervalSec: 1}}
	for _, in := range bad {
		if in.validate() == "" {
			t.Errorf("expected %+v to be rejected", in)
		}
	}
	ok := appIn{Name: " API ", URL: "https://x.com/health"}
	if msg := ok.validate(); msg != "" || ok.IntervalSec != 30 || ok.Name != "API" {
		t.Errorf("valid input rejected or not normalised: %q %+v", msg, ok)
	}
}

func TestSSRFGuard(t *testing.T) {
	allowPrivate = false
	defer func() { allowPrivate = true }()
	for addr, blocked := range map[string]bool{"169.254.169.254:80": true, "127.0.0.1:80": true, "10.0.0.5:80": true, "8.8.8.8:443": false} {
		if (ssrfGuard("tcp", addr, nil) != nil) != blocked {
			t.Errorf("%s: blocked should be %v", addr, blocked)
		}
	}
	allowPrivate = true
	if ssrfGuard("tcp", "127.0.0.1:80", nil) != nil || ssrfGuard("tcp", "169.254.169.254:80", nil) == nil {
		t.Error("with private targets allowed, loopback passes and metadata stays blocked")
	}
	if ssrfGuardPolicy("tcp", "127.0.0.1:80", false) == nil || ssrfGuardPolicy("tcp", "8.8.8.8:443", false) != nil {
		t.Error("public workspaces must block private targets and allow public targets")
	}
}

func TestLimiter(t *testing.T) {
	l := &limiter{max: 2}
	if !l.allow("a") || !l.allow("a") || l.allow("a") || !l.allow("b") {
		t.Error("limiter should allow 2 per IP and then block")
	}
}

func TestHostOf(t *testing.T) {
	if got := hostOf("https://user:pw@api.example.com:8443/path?token=x"); got != "api.example.com" {
		t.Errorf("hostOf leaked more than the host: %q", got)
	}
}

func TestValidEmail(t *testing.T) {
	for _, email := range []string{"owner@example.com", "first.last+alerts@example.org"} {
		if !validEmail(email) {
			t.Errorf("expected %q to be accepted", email)
		}
	}
	for _, email := range []string{"", "not-an-email", "Name <owner@example.com>", "owner@example.com\nBcc: other@example.com"} {
		if validEmail(email) {
			t.Errorf("expected %q to be rejected", email)
		}
	}
}

func TestValidUsername(t *testing.T) {
	for _, username := range []string{"pranj", "first.last_2", "service-account"} {
		if !validUsername(username) {
			t.Errorf("expected %q to be accepted", username)
		}
	}
	for _, username := range []string{"", "ab", "has spaces", "contains@symbol", strings.Repeat("a", 41)} {
		if validUsername(username) {
			t.Errorf("expected %q to be rejected", username)
		}
	}
}

func TestPasswordResetLink(t *testing.T) {
	got, err := passwordResetLink("https://status.example.com/devpulse", "a_token-123")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://status.example.com/devpulse/login.html?reset=a_token-123" {
		t.Errorf("unexpected reset link: %q", got)
	}
	for _, base := range []string{"javascript:alert(1)", "http://status.example.com", "http://localhost.evil", "https://user@example.com", "https://example.com/?next=bad"} {
		if _, err := passwordResetLink(base, "token"); err == nil {
			t.Errorf("expected invalid PUBLIC_URL %q to be rejected", base)
		}
	}
}

func TestPasswordResetLinkAllowsHTTPOnlyForLocalDevelopment(t *testing.T) {
	for _, base := range []string{"http://localhost", "http://127.0.0.1:8080/devpulse", "http://[::1]:8080"} {
		if _, err := passwordResetLink(base, "token"); err != nil {
			t.Errorf("expected local development PUBLIC_URL %q to be accepted: %v", base, err)
		}
	}
}
