package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRulesConnectionRefused(t *testing.T) {
	a := New("rules", "", "", "").Analyze(context.Background(), Input{App: "API", Open: true, Started: time.Now().Add(-time.Minute),
		Errors: []string{"dial tcp 10.0.0.5:8080: connect: connection refused"}})
	if a.Provider != "rules" || len(a.Steps) == 0 || !strings.Contains(a.Causes[0], "listening") {
		t.Fatalf("unexpected analysis: %+v", a)
	}
}

func TestRedact(t *testing.T) {
	got := Redact("login failed password=hunter2 and Authorization: Bearer abc.def")
	if strings.Contains(got, "hunter2") || strings.Contains(got, "abc.def") {
		t.Fatalf("secret leaked: %s", got)
	}
}

func TestOpenAIProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content := `{"summary":"Database is down","causes":["db crashed"],"steps":["restart db"]}`
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": content}}}})
	}))
	defer srv.Close()
	res := New("openai", srv.URL, "m", "k").Analyze(context.Background(), Input{App: "API", Started: time.Now()})
	if res.Provider != "openai" || res.Summary != "Database is down" || len(res.Steps) != 1 {
		t.Fatalf("unexpected: %+v", res)
	}
}

func TestFallsBackWhenProviderFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "boom", 500) }))
	defer srv.Close()
	res := New("openai", srv.URL, "m", "k").Analyze(context.Background(), Input{App: "API", Started: time.Now()})
	if res.Provider != "rules" || res.Note == "" {
		t.Fatalf("expected rule-based fallback with a note, got %+v", res)
	}
}
