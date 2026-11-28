package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	Port        string
	DatabaseURL string
}

func Load() (Config, error) {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return Config{}, fmt.Errorf("PORT must be a number between 1 and 65535")
	}

	baseURL := os.Getenv("DATABASE_URL")
	if baseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}

	return Config{Port: port, DatabaseURL: baseURL}, nil
}
