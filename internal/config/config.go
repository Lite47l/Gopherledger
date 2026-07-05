package config

import (
	"gopkg.in/yaml.v3"
	"os"
)

// Config содержит параметры запуска сервера.
type Config struct {
	ServerHost             string `yaml:"server_host"`
	ServerPort             int    `yaml:"server_port"`
	LogLevel               string `yaml:"log_level"`
	AccrualIntervalSeconds int    `yaml:"accrual_interval_seconds"`
	WorkerConcurrency      int    `yaml:"worker_concurrency"`
}

// Load читает конфигурацию из файла config.yaml.
// Если файл не найден или поле не задано, применяются значения по умолчанию.

func Load() (*Config, error) {
	cfg := &Config{
		ServerHost:             "localhost",
		ServerPort:             8080,
		LogLevel:               "info",
		AccrualIntervalSeconds: 3,
		WorkerConcurrency:      5,
	}

	data, err := os.ReadFile("config.yaml")
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, err
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}
