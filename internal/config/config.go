package config

import "os"

type Config struct {
	Port string
}

func Load() Config {
	port := os.Getenv("PORT")//读取操作系统环境变量PORT，如果没有设置，则使用默认值8080

	if port == "" {
		port = "8080"
	}

	return Config{
		Port: port,
	}
}
