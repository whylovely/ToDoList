package main

import (
	"fmt"
	"os"
	"todoapi/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	fmt.Printf("TaskAPI starting on port %s\n", cfg.Port)
}
