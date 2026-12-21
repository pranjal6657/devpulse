package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Input is everything the helper may look at. It is built from recorded data only, never from secrets.
type Input struct {
	App     string
	Host    string
	Open    bool
	Started time.Time
	Ended   *time.Time
	Events  []string
	Errors  []string
	Logs    []string
}

// Analysis is always a suggestion, never a guaranteed diagnosis.
type Analysis struct {
	Provider string    `json:"provider"`
	Summary  string    `json:"summary"`
	Causes   []string  `json:"causes"`
	Steps    []string  `json:"steps"`
	Note     string    `json:"note,omitempty"`
	At       time.Time `json:"at"`
}

// LLM is the provider-independent interface. Add a new provider by implementing Complete.
type LLM interface {
	Complete(ctx context.Context, prompt string) (string, error)
}

// Analyzer uses an LLM when configured and always falls back to built-in rules.
type Analyzer struct {
	name string
	llm  LLM
}

func New(provider, baseURL, model, key string) *Analyzer {
	c := &http.Client{Timeout: 20 * time.Second}
	base := strings.TrimRight(baseURL, "/")
	switch strings.ToLower(provider) {
	case "ollama":
		if base == "" {
			base = "http://localhost:11434"
		}
		if model == "" {
			model = "llama3.2"
		}
		return &Analyzer{"ollama", &ollama{c, base, model}}
	case "openai": // any OpenAI-compatible API: OpenAI, Groq, OpenRouter, LM Studio...
		if base == "" {
			base = "https://api.openai.com/v1"
		}
		if model == "" {
			model = "gpt-4o-mini"
		}
		return &Analyzer{"openai", &openAI{c, base, model, key}}
	}
	return &Analyzer{name: "rules"}
}

func (a *Analyzer) Provider() string { return a.name }

// Analyze never fails: if the provider is down or answers badly, the rule-based result is returned.
func (a *Analyzer) Analyze(ctx context.Context, in Input) Analysis {
	base := rules(in)
	base.At = time.Now().UTC()
	if a.llm == nil {
		return base
	}
	out, err := a.llm.Complete(ctx, buildPrompt(in))
	if err == nil {
		if res, ok := parse(out); ok {
			res.Provider, res.At = a.name, base.At
			return res
		}
		err = errors.New("unreadable response")
	}
	slog.Warn("AI provider failed, using rule-based analysis", "provider", a.name, "err", err)
	base.Note = "The AI provider was unavailable, so this is a rule-based analysis."
	return base
}

type ollama struct {
	c           *http.Client
	base, model string
}

func (o *ollama) Complete(ctx context.Context, prompt string) (string, error) {
	var res struct {
		Response string `json:"response"`
	}
	err := post(ctx, o.c, o.base+"/api/generate", "", map[string]any{"model": o.model, "prompt": prompt, "stream": false, "format": "json"}, &res)
	return res.Response, err
}

type openAI struct {
	c                *http.Client
	base, model, key string
}

func (o *openAI) Complete(ctx context.Context, prompt string) (string, error) {
	var res struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	body := map[string]any{"model": o.model, "temperature": 0.2, "messages": []map[string]string{{"role": "user", "content": prompt}}}
	if err := post(ctx, o.c, o.base+"/chat/completions", o.key, body, &res); err != nil {
		return "", err
	}
	if len(res.Choices) == 0 {
		return "", errors.New("empty response")
	}
	return res.Choices[0].Message.Content, nil
}

func post(ctx context.Context, c *http.Client, url, key string, body, out any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("provider returned HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

var secretRe = regexp.MustCompile(`(?i)(password|passwd|pwd|secret|token|api[_-]?key|authorization|bearer)(["'\s:=]+)[^\s"',;]+`)

var bearerRe = regexp.MustCompile(`(?i)(bearer\s+)[^\s"',;]+`)

// Redact hides anything that looks like a credential before text leaves the server.
func Redact(s string) string {
	s = bearerRe.ReplaceAllString(s, "${1}[redacted]")
	return secretRe.ReplaceAllString(s, "${1}${2}[redacted]")
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "..."
	}
	return s
}

func clean(list []string, items, width int) []string {
	out := []string{}
	for _, s := range list {
		if s = clip(Redact(s), width); s != "" && len(out) < items {
			out = append(out, s)
		}
	}
	return out
}

func buildPrompt(in Input) string {
	var b strings.Builder
	b.WriteString("You are an SRE assistant. Analyse this monitoring incident. Reply with ONLY a JSON object: {\"summary\": string, \"causes\": [string], \"steps\": [string]}. Give at most 4 likely causes and 6 troubleshooting steps. These are suggestions, not certain diagnoses.\n")
	fmt.Fprintf(&b, "Application: %s (host %s)\nStatus: %s, started %s\n", clip(in.App, 80), clip(in.Host, 80), map[bool]string{true: "still open", false: "resolved"}[in.Open], in.Started.UTC().Format(time.RFC3339))
	for _, sec := range []struct {
		title string
		lines []string
	}{{"Timeline", in.Events}, {"Failed checks", in.Errors}, {"Related logs", in.Logs}} {
		if l := clean(sec.lines, 10, 300); len(l) > 0 {
			b.WriteString(sec.title + ":\n- " + strings.Join(l, "\n- ") + "\n")
		}
	}
	return b.String()
}

func parse(s string) (Analysis, bool) {
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j <= i {
		return Analysis{}, false
	}
	var raw struct {
		Summary string   `json:"summary"`
		Causes  []string `json:"causes"`
		Steps   []string `json:"steps"`
	}
	if json.Unmarshal([]byte(s[i:j+1]), &raw) != nil || strings.TrimSpace(raw.Summary) == "" {
		return Analysis{}, false
	}
	return Analysis{Summary: clip(raw.Summary, 600), Causes: clean(raw.Causes, 4, 300), Steps: clean(raw.Steps, 6, 300)}, true
}
