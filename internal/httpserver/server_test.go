package httpserver

import (
	"net/http"
	"testing"
	"time"
)

func TestNewServerTimeouts(t *testing.T) {
	server := New(":8080", http.NotFoundHandler())
	if server.ReadHeaderTimeout != 5*time.Second {
		t.Errorf("ReadHeaderTimeout: got %v, want %v", server.ReadHeaderTimeout, 5*time.Second)
	}
	if server.ReadTimeout != 5*time.Second {
		t.Errorf("ReadTimeout: got %v, want %v", server.ReadTimeout, 5*time.Second)
	}
	if server.WriteTimeout != 5*time.Second {
		t.Errorf("WriteTimeout: got %v, want %v", server.WriteTimeout, 5*time.Second)
	}
	if server.IdleTimeout != 60*time.Second {
		t.Errorf("IdleTimeout: got %v, want %v", server.IdleTimeout, 60*time.Second)
	}
}
