package config

import "os"

type Config struct {
	DiagnosisProvider string
	DeepSeekAPIKey    string
	Port              string
	Storage           string
	MySQLUser         string
	MySQLPassword     string
	MySQLAddr         string
	MySQLDatabase     string
}

func Load() Config {
	return Config{
		DiagnosisProvider: envOrDefault("DIAGNOSIS_PROVIDER", "simulated"),
		DeepSeekAPIKey:    os.Getenv("DEEPSEEK_API_KEY"),
		Port:              envOrDefault("PORT", "8080"),
		Storage:           envOrDefault("STORAGE", "memory"),
		MySQLUser:         envOrDefault("MYSQL_USER", "root"),
		MySQLPassword:     os.Getenv("MYSQL_PASSWORD"),
		MySQLAddr:         envOrDefault("MYSQL_ADDR", "127.0.0.1:3306"),
		MySQLDatabase:     envOrDefault("MYSQL_DATABASE", "aiops_copilot"),
	}
}

func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
