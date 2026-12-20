package execution

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/YvCeung/smallmi/config"
)

func localPlan() Plan {
	return Plan{
		Identity:     Identity{WorkspaceID: "A", AgentID: "agent", RunID: "run", ExpiresAt: time.Now().Add(Lifetime)},
		Tools:        []Step{{"A", "agent", "1", "trim"}, {"A", "agent", "2", "unique_lines"}},
		Skills:       []Step{{"A", "agent", "3", "清单 {{input}}"}},
		Instructions: "处理结果 {{input}}",
	}
}

func TestExecution(t *testing.T) {
	plan := localPlan()
	got, err := plan.Run(context.Background(), "  a\nb\na  ")
	if err != nil || got != "处理结果 清单 a\nb" {
		t.Fatalf("result %q %v", got, err)
	}
	for _, change := range []func(*Plan){
		func(p *Plan) { p.Identity.ExpiresAt = time.Now().Add(-time.Minute) },
		func(p *Plan) { p.Tools[0].WorkspaceID = "B" },
		func(p *Plan) { p.Skills[0].AgentID = "other" },
		func(p *Plan) { p.Tools[0].Value = "unknown" },
		func(p *Plan) { p.Tools[0].Value = "format_json" },
	} {
		p := localPlan()
		change(&p)
		if _, err := p.Run(context.Background(), "not json"); err == nil {
			t.Fatal("unexpected success")
		}
	}
	if v, err := tool("count", "小蜜"); err != nil || v != "2" {
		t.Fatal("bad unicode length")
	}
	if v, err := tool("format_json", `{"n":123}`); err != nil || !strings.Contains(v, "\n") {
		t.Fatal("invalid JSON output")
	}
}

type stubTransport func(*http.Request) (*http.Response, error)

func (f stubTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestModel(t *testing.T) {
	plan := localPlan()
	plan.Instructions = "总结"
	plan.Model = &config.Model{Endpoint: "https://model.invalid/chat", Name: "example", APIKey: "test-only"}
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	status := 200
	calls := 0
	http.DefaultTransport = stubTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "Bearer test-only" || r.Header.Get("Cookie") != "" || r.URL.Host != "model.invalid" {
			t.Fatal("bad model request")
		}
		var body struct {
			Model    string
			Messages []struct{ Role, Content string }
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "example" || len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Content != "清单 a" {
			t.Fatal("bad input")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://other.invalid/"}}, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"done"}}]}`))}, nil
	})
	output, err := plan.Run(context.Background(), "a\na")
	if err != nil || output != "done" {
		t.Fatal("model request failed", err)
	}
	status = 302
	if _, err := plan.Run(context.Background(), "a"); err == nil || calls != 2 {
		t.Fatal("followed a redirect")
	}
}
