package main

import (
	"fmt"
	"net/http"
	"os"
	"todoapi/internal/config"
	"todoapi/internal/httpserver"
	"todoapi/internal/taskstore"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	memory := taskstore.NewMemoryStore()

	handler := httpserver.NewHandler(memory)
	server := httpserver.New(":"+cfg.Port, handler)

	fmt.Printf("TaskAPI listening on %s\n", server.Addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
