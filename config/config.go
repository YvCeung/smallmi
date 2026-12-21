// Package config 负责加载 dotenv 配置。
package config

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/YvCeung/smallmi/internal/snowflake"
)

const defaultFile = ".env"

// Config 保存应用配置。
type Config struct {
	HTTPAddr    string
	DatabaseURL string
	JWT         JWTConfig
	Models      map[string]Model
	LLMAPIKey   string
	LLMBaseURL  string
	LLMModel    string
	LLMTimeout  time.Duration
}

type Model struct {
	Endpoint string `json:"endpoint"`
	Name     string `json:"name"`
	APIKey   string `json:"apiKey"`
}

func modelsForSpaces(value string) (map[string]Model, error) {
	if value == "" {
		return nil, nil
	}
	var models map[string]Model
	decoder := json.NewDecoder(strings.NewReader(value))
	decoder.DisallowUnknownFields()
	if !json.Valid([]byte(value)) || decoder.Decode(&models) != nil || models == nil {
		return nil, errors.New("invalid WORKSPACE_MODELS")
	}
	for id, m := range models {
		if !snowflake.Valid(id) || strings.TrimSpace(m.Name) == "" {
			return nil, errors.New("invalid workspace or model name in WORKSPACE_MODELS")
		}
		u, err := url.Parse(m.Endpoint)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return nil, errors.New("invalid model endpoint")
		}
		if !strings.HasSuffix(m.Endpoint, "/chat/completions") {
			return nil, errors.New("WORKSPACE_MODELS endpoint 必须以 /chat/completions 结尾")
		}
		local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
		if u.Scheme != "https" && !(local && u.Scheme == "http") {
			return nil, errors.New("model endpoint requires HTTPS outside loopback")
		}
	}
	return models, nil
}

type JWTConfig struct {
	Secret, Issuer, Audience string
	AccessTTL, RefreshTTL    time.Duration
}

// Load 读取默认的 .env 文件。
func Load() (*Config, error) {
	return LoadFile(defaultFile)
}

// LoadFile 读取指定的 dotenv 文件。
func LoadFile(path string) (*Config, error) {
	values, err := parseFile(path)
	if err != nil {
		return nil, err
	}

	for _, key := range []string{
		"HTTP_ADDR", "DB_HOST", "DB_PORT", "DB_NAME", "DB_USER", "DB_PASSWORD", "DB_SSLMODE",
		"JWT_SECRET", "JWT_ISSUER", "JWT_AUDIENCE", "JWT_ACCESS_TTL", "JWT_REFRESH_TTL",
	} {
		if strings.TrimSpace(values[key]) == "" {
			return nil, fmt.Errorf("%s is required in %s", key, path)
		}
	}
	port, err := strconv.ParseUint(values["DB_PORT"], 10, 16)
	if err != nil || port == 0 {
		return nil, errors.New("invalid DB_PORT")
	}
	if len(strings.TrimSpace(values["JWT_SECRET"])) < 32 {
		return nil, errors.New("JWT_SECRET must be at least 32 bytes")
	}
	access, err := time.ParseDuration(values["JWT_ACCESS_TTL"])
	if err != nil || access < time.Second {
		return nil, errors.New("invalid JWT_ACCESS_TTL")
	}
	refresh, err := time.ParseDuration(values["JWT_REFRESH_TTL"])
	if err != nil || refresh <= access {
		return nil, errors.New("JWT_REFRESH_TTL must exceed JWT_ACCESS_TTL")
	}

	dbURL := url.URL{
		Scheme: "postgres", Host: net.JoinHostPort(values["DB_HOST"], values["DB_PORT"]),
		User:     url.UserPassword(values["DB_USER"], values["DB_PASSWORD"]),
		Path:     "/" + values["DB_NAME"],
		RawQuery: url.Values{"sslmode": {values["DB_SSLMODE"]}, "connect_timeout": {"5"}}.Encode(),
	}
	if strings.HasPrefix(values["DB_HOST"], "/") {
		q := dbURL.Query()
		q.Set("host", values["DB_HOST"])
		dbURL.RawQuery = q.Encode()
		dbURL.Host = net.JoinHostPort("localhost", values["DB_PORT"])
	}
	models, err := modelsForSpaces(values["WORKSPACE_MODELS"])
	if err != nil {
		return nil, err
	}
	timeout := 30 * time.Second
	if value := values["LLM_TIMEOUT"]; value != "" {
		timeout, err = time.ParseDuration(value)
		if err != nil || timeout <= 0 {
			return nil, errors.New("invalid LLM_TIMEOUT")
		}
	}
	return &Config{
		Models:      models,
		LLMAPIKey:   values["LLM_API_KEY"],
		LLMBaseURL:  values["LLM_BASE_URL"],
		LLMModel:    values["LLM_MODEL"],
		LLMTimeout:  timeout,
		HTTPAddr:    strings.TrimSpace(values["HTTP_ADDR"]),
		DatabaseURL: dbURL.String(),
		JWT: JWTConfig{
			Secret: values["JWT_SECRET"], Issuer: values["JWT_ISSUER"], Audience: values["JWT_AUDIENCE"],
			AccessTTL: access, RefreshTTL: refresh,
		},
	}, nil
}

func parseFile(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open config file %q: %w", path, err)
	}
	defer file.Close()

	values := make(map[string]string)
	scanner := bufio.NewScanner(file)
	for lineNumber := 1; scanner.Scan(); lineNumber++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}

		separator := strings.IndexByte(line, '=')
		found := separator >= 0
		key, value := line, ""
		if found {
			key, value = line[:separator], line[separator+1:]
		}
		key = strings.TrimSpace(key)
		if !found || key == "" {
			return nil, fmt.Errorf("invalid config entry on line %d", lineNumber)
		}

		parsedValue, err := parseValue(strings.TrimSpace(value))
		if err != nil {
			return nil, fmt.Errorf("parse config entry %q on line %d: %w", key, lineNumber, err)
		}
		values[key] = parsedValue
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read config file %q: %w", path, err)
	}

	return values, nil
}

func parseValue(value string) (string, error) {
	if strings.HasPrefix(value, "'") {
		end := strings.IndexByte(value[1:], '\'')
		if end < 0 {
			return "", errors.New("unterminated single-quoted value")
		}
		return value[1 : end+1], nil
	}
	if strings.HasPrefix(value, "\"") {
		end := closingDoubleQuote(value)
		if end < 0 {
			return "", errors.New("unterminated double-quoted value")
		}
		parsed, err := strconv.Unquote(value[:end+1])
		if err != nil {
			return "", err
		}
		return parsed, nil
	}

	if comment := strings.Index(value, " #"); comment >= 0 {
		value = strings.TrimSpace(value[:comment])
	}
	return value, nil
}

func closingDoubleQuote(value string) int {
	escaped := false
	for index := 1; index < len(value); index++ {
		switch {
		case escaped:
			escaped = false
		case value[index] == '\\':
			escaped = true
		case value[index] == '"':
			return index
		}
	}
	return -1
}
