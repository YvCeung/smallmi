package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	template, err := os.ReadFile("../.env.example")
	if err != nil {
		t.Fatal(err)
	}
	data := strings.NewReplacer("HTTP_ADDR=:8080", `export HTTP_ADDR = "127.0.0.1:8081" # 本地地址`,
		"DB_PASSWORD=", "DB_PASSWORD=a@bc", "JWT_SECRET=", "JWT_SECRET="+strings.Repeat("s", 32)).Replace(string(template))
	err = os.WriteFile(path, []byte(data), 0o600)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "127.0.0.1:8081" {
		t.Fatalf("HTTPAddr = %q, want %q", cfg.HTTPAddr, "127.0.0.1:8081")
	}
	if cfg.JWT.AccessTTL != 15*time.Minute || cfg.JWT.RefreshTTL != 168*time.Hour || !strings.Contains(cfg.DatabaseURL, "a%40bc") {
		t.Fatal("invalid defaults")
	}
	if cfg.LLMTimeout != 30*time.Second {
		t.Fatal("模型默认超时错误")
	}
	modelData := data + "\nLLM_API_KEY=test-only\nLLM_BASE_URL=https://model.example.com/v1\nLLM_MODEL=chat\nLLM_TIMEOUT=5s\n"
	if err := os.WriteFile(path, []byte(modelData), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadFile(path)
	if err != nil || cfg.LLMAPIKey != "test-only" || cfg.LLMBaseURL != "https://model.example.com/v1" || cfg.LLMModel != "chat" || cfg.LLMTimeout != 5*time.Second {
		t.Fatal("模型配置加载失败", err)
	}
	for _, key := range []string{"JWT_SECRET", "DB_PORT", "JWT_ACCESS_TTL", "JWT_REFRESH_TTL", "LLM_TIMEOUT"} {
		bad := strings.Replace(data, key+"=", key+"=x\nIGNORED=", 1)
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("expected %s error, got %v", key, err)
		}
	}
}

func TestLoadFileRequiresHTTPAddr(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("OTHER=value\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadFile(path); err == nil {
		t.Fatal("LoadFile succeeded, want an error when HTTP_ADDR is missing")
	}
}

func TestLoadFileRejectsInvalidEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("HTTP_ADDR\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadFile(path); err == nil {
		t.Fatal("LoadFile succeeded, want an invalid-entry error")
	}
}

func TestWorkspaceModels(t *testing.T) {
	const workspace = "334567890012345678"
	sample := `{"` + workspace + `":{"name":"test","endpoint":"https://inference.example.org/v1/chat/completions","apiKey":"test-only"}}`
	models, err := modelsForSpaces(sample)
	if err != nil || models[workspace].Name != "test" {
		t.Fatal("model not loaded", err)
	}
	for _, v := range []string{strings.Replace(sample, workspace, "wrong", 1), strings.Replace(sample, "https:", "http:", 1), sample + sample} {
		if _, err := modelsForSpaces(v); err == nil || strings.Contains(err.Error(), "test-only") {
			t.Fatal("expected safe validation error")
		}
	}
}
