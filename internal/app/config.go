package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"supportai/pkg/envfile"
	"time"
)

type Config struct {
	Address, OpenAIKey, OpenAIModel string
	Attempts                        int
	ModelTimeout                    time.Duration
}

func LoadConfig() (Config, error) {
	if err := envfile.Load(".env"); err != nil {
		return Config{}, err
	}
	return loadConfig(os.Getenv)
}

func loadConfig(get func(string) string) (Config, error) {
	value := func(key, fallback string) string {
		if v := strings.TrimSpace(get(key)); v != "" {
			return v
		}
		return fallback
	}
	c := Config{Address: value("HTTP_ADDRESS", "127.0.0.1:8080"), OpenAIKey: value("OPENAI_API_KEY", ""), OpenAIModel: value("OPENAI_MODEL", "gpt-5.6-luna")}
	if c.OpenAIKey == "" {
		return c, fmt.Errorf("OPENAI_API_KEY is required; copy .env.example to .env and add your key")
	}
	var err error
	c.Attempts, err = strconv.Atoi(value("DEPENDENCY_MAX_ATTEMPTS", "3"))
	if err != nil || c.Attempts < 1 || c.Attempts > 10 {
		return c, fmt.Errorf("DEPENDENCY_MAX_ATTEMPTS must be 1 to 10")
	}
	c.ModelTimeout, err = time.ParseDuration(value("MODEL_TIMEOUT", "120s"))
	if err != nil || c.ModelTimeout <= 0 || c.ModelTimeout > 10*time.Minute {
		return c, fmt.Errorf("MODEL_TIMEOUT must be positive and at most 10m")
	}
	return c, nil
}
