//go:build integration

package llm

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/YvCeung/smallmi/config"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

func TestDeepSeekGateway(t *testing.T) {
	if testing.Short() {
		t.Skip("跳过真实模型请求")
	}
	cfg, err := config.LoadFile("../../../.env")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("未找到本地 .env")
	}
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(cfg.LLMAPIKey) == "" {
		t.Skip("未配置 LLM_API_KEY")
	}
	cfg.LLMBaseURL = strings.TrimSuffix(cfg.LLMBaseURL, "/")
	if cfg.LLMBaseURL != "https://api.deepseek.com" || cfg.LLMModel != "deepseek-flash" {
		t.Fatal("请检查 DeepSeek 的 LLM_BASE_URL 和 LLM_MODEL")
	}
	g, err := NewGateway(*cfg)
	if err != nil {
		t.Fatalf("网关初始化失败 (%T)", err)
	}
	const want = "SMALLMI_OK"
	messages := []*schema.Message{schema.UserMessage("请原样回复 " + want + "，不要加引号、标点或解释。")}
	opts := []model.Option{
		model.WithMaxTokens(32),
		model.WithTemperature(0),
		openai.WithExtraFields(map[string]any{"thinking": map[string]string{"type": "disabled"}}),
	}

	t.Run("Generate", func(t *testing.T) {
		reply, err := g.Generate(t.Context(), messages, opts...)
		if err != nil {
			failDeepSeek(t, err)
		}
		if reply == nil || reply.Role != schema.Assistant || strings.TrimSpace(reply.Content) != want {
			t.Fatal("普通回复的角色或内容不符合预期")
		}
	})

	t.Run("Stream", func(t *testing.T) {
		stream, err := g.Stream(t.Context(), messages, opts...)
		if err != nil {
			failDeepSeek(t, err)
		}
		defer stream.Close()
		var text strings.Builder
		for {
			chunk, err := stream.Recv()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				failDeepSeek(t, err)
			}
			if chunk == nil {
				t.Fatal("流式回复包含空消息")
			}
			text.WriteString(chunk.Content)
		}
		if strings.TrimSpace(text.String()) != want {
			t.Fatal("流式回复拼接后不符合预期")
		}
	})

	t.Run("Generate", func(t *testing.T) {
		msg := []*schema.Message{schema.UserMessage("介绍下你自己")}
		reply, _ := g.Generate(t.Context(), msg, opts...)
		fmt.Print(reply)
	})
}

// 避免上游错误正文泄露密钥。
func failDeepSeek(t *testing.T, err error) {
	t.Helper()
	var apiErr *openai.APIError
	var netErr *url.Error
	switch {
	case errors.As(err, &apiErr):
		t.Fatalf("DeepSeek 请求失败，HTTP %d", apiErr.HTTPStatusCode)
	case errors.As(err, &netErr):
		t.Fatalf("DeepSeek 网络请求失败 (%T)", netErr.Err)
	default:
		t.Fatalf("DeepSeek 调用失败 (%T)", err)
	}
}
