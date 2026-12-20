// Package config 负责加载 dotenv 配置。
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const defaultFile = ".env"

// Config 保存应用配置。
type Config struct {
	HTTPAddr string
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

	httpAddr := strings.TrimSpace(values["HTTP_ADDR"])
	if httpAddr == "" {
		return nil, errors.New("HTTP_ADDR is required in .env")
	}

	return &Config{HTTPAddr: httpAddr}, nil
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
