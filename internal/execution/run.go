// Package execution 只接收当前任务获准使用的资源。
package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

const MaxBytes = 64 << 10
const Lifetime = 30 * time.Second

type Identity struct {
	WorkspaceID, AgentID, RunID string
	ExpiresAt                   time.Time
}
type Step struct {
	WorkspaceID, AgentID, ID, Value string
}
type Plan struct {
	Identity      Identity
	Tools, Skills []Step
	Instructions  string
	Model         model.BaseChatModel
}

var invalidScope = errors.New("运行授权已过期或资源不属于当前任务")

func (id Identity) allows(step Step) bool {
	return id.RunID != "" && id.AgentID != "" && id.WorkspaceID != "" && step.ID != "" && step.WorkspaceID == id.WorkspaceID && step.AgentID == id.AgentID && time.Now().Before(id.ExpiresAt)
}

func ValidTool(op string) bool {
	switch op {
	case "trim", "unique_lines", "format_json", "count", "uppercase":
		return true
	}
	return false
}

func tool(op, input string) (string, error) {
	switch op {
	case "trim":
		return strings.TrimSpace(input), nil
	case "uppercase":
		return strings.ToUpper(input), nil
	case "count":
		return fmt.Sprintf("%d", utf8.RuneCountInString(input)), nil
	case "unique_lines":
		seen := map[string]bool{}
		out := []string{}
		for _, line := range strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n") {
			if !seen[line] {
				out = append(out, line)
				seen[line] = true
			}
		}
		return strings.Join(out, "\n"), nil
	case "format_json":
		// 限制缩进深度，避免深层 JSON 放大输出。
		dec := json.NewDecoder(strings.NewReader(input))
		depth := 0
		for {
			token, err := dec.Token()
			if err != nil {
				break
			}
			if d, ok := token.(json.Delim); ok {
				if d == '{' || d == '[' {
					depth++
				} else {
					depth--
				}
				if depth > 32 {
					return "", errors.New("JSON 嵌套过深")
				}
			}
		}
		var b bytes.Buffer
		if err := json.Indent(&b, []byte(input), "", "  "); err != nil {
			return "", errors.New("请输入有效的 JSON")
		}
		return b.String(), nil
	}
	return "", errors.New("未授权的工具类型")
}

func render(pattern, input string) string {
	if pattern == "" {
		return input
	}
	if strings.Contains(pattern, "{{input}}") {
		return strings.Replace(pattern, "{{input}}", input, 1)
	}
	return pattern + "\n" + input
}

func (p Plan) Run(ctx context.Context, input string) (string, error) {
	if p.Identity.RunID == "" || p.Identity.WorkspaceID == "" || p.Identity.AgentID == "" || !time.Now().Before(p.Identity.ExpiresAt) {
		return "", invalidScope
	}
	ctx, cancel := context.WithDeadline(ctx, p.Identity.ExpiresAt)
	defer cancel()
	value := input
	for i, steps := range [][]Step{p.Tools, p.Skills} {
		for _, step := range steps {
			if !p.Identity.allows(step) || ctx.Err() != nil {
				return "", invalidScope
			}
			if i == 0 {
				result, err := tool(step.Value, value)
				if err != nil {
					return "", err
				}
				value = result
			} else {
				value = render(step.Value, value)
			}
			if len(value) > MaxBytes {
				return "", errors.New("处理结果超过 64 KiB")
			}
		}
	}
	if ctx.Err() != nil {
		return "", invalidScope
	}
	if p.Model != nil {
		messages := make([]*schema.Message, 0, 2)
		if p.Instructions != "" {
			messages = append(messages, schema.SystemMessage(p.Instructions))
		}
		messages = append(messages, schema.UserMessage(value))
		response, err := p.Model.Generate(ctx, messages)
		if err != nil {
			// 运行记录不保存上游错误正文。
			return "", errors.New("模型请求失败或超时")
		}
		if response == nil || response.Content == "" || len(response.Content) > MaxBytes {
			return "", errors.New("模型未返回有效文本")
		}
		return response.Content, nil
	}
	value = render(p.Instructions, value)
	if len(value) > MaxBytes {
		return "", errors.New("输出超过 64 KiB")
	}
	return value, nil
}
