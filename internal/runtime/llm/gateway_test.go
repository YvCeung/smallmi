package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/YvCeung/smallmi/config"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestGateway(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model     string
			Messages  []struct{ Role, Content string }
			Stream    bool
			MaxTokens int `json:"max_tokens"`
		}
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("模型地址或密钥错误")
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "chat" || body.MaxTokens != 16 ||
			len(body.Messages) != 1 || body.Messages[0].Role != "user" || body.Messages[0].Content != "你好" {
			t.Error("模型请求参数错误")
		}
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: "+`{"choices":[{"index":0,"delta":{"role":"assistant","content":"流式回复"}}]}`+"\n\ndata: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"普通回复"}}]}`)
	}))
	defer server.Close()

	g, err := NewGateway(config.Config{
		LLMBaseURL: server.URL + "/v1", LLMAPIKey: "test-key", LLMModel: "chat", LLMTimeout: 5 * time.Second,
	})
	if err != nil || g.timeout != 5*time.Second {
		t.Fatal("网关初始化失败", err)
	}
	messages := []*schema.Message{schema.UserMessage("你好")}
	reply, err := g.Generate(t.Context(), messages, model.WithMaxTokens(16))
	if err != nil || reply.Content != "普通回复" {
		t.Fatal("普通调用失败", err)
	}
	stream, err := g.Stream(t.Context(), messages, model.WithMaxTokens(16))
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	chunk, err := stream.Recv()
	if err != nil || chunk.Content != "流式回复" {
		t.Fatal("流式调用失败", err)
	}
}

func TestMissingModel(t *testing.T) {
	for _, g := range []*Gateway{nil, {}} {
		if _, err := g.Generate(t.Context(), nil); err == nil {
			t.Error("未初始化模型时 Generate 应报错")
		}
		if _, err := g.Stream(t.Context(), nil); err == nil {
			t.Error("未初始化模型时 Stream 应报错")
		}
	}
}
