package execution

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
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

type testModel struct {
	model.BaseChatModel
	input []*schema.Message
}

func (m *testModel) Generate(ctx context.Context, input []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	m.input = input
	return schema.AssistantMessage("done", nil), nil
}

func TestModel(t *testing.T) {
	plan := localPlan()
	plan.Instructions = "总结"
	chat := &testModel{}
	plan.Model = chat
	output, err := plan.Run(t.Context(), "a\na")
	if err != nil || output != "done" {
		t.Fatal("模型调用失败", err)
	}
	if len(chat.input) != 2 || chat.input[0].Role != schema.System || chat.input[0].Content != "总结" || chat.input[1].Role != schema.User || chat.input[1].Content != "清单 a" {
		t.Fatal("模型指令或输入不匹配")
	}
}
