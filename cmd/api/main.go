package main

import (
	"fmt"
	"net/http"
	"os"
	"todoapi/internal/config"
	"todoapi/internal/httpserver"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	handler := httpserver.NewHandler()
	server := httpserver.New(":"+cfg.Port, handler)

	fmt.Printf("TaskAPI lisntening on %s\n", server.Addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
