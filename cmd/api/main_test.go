package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestRunServerGracefulShutdown(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "finished")
	})}
	listener := &inMemoryListener{connections: make(chan net.Conn, 1), closed: make(chan struct{})}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serverDone := make(chan error, 1)
	go func() { serverDone <- runServer(ctx, server, listener) }()

	responseDone := make(chan error, 1)
	go func() {
		transport := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
			clientConn, serverConn := net.Pipe()
			select {
			case listener.connections <- serverConn:
				return clientConn, nil
			case <-listener.closed:
				_ = clientConn.Close()
				_ = serverConn.Close()
				return nil, net.ErrClosed
			}
		}}
		client := &http.Client{Transport: transport}
		defer transport.CloseIdleConnections()
		response, err := client.Get("http://test/slow")
		if err != nil {
			responseDone <- err
			return
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err == nil && (response.StatusCode != http.StatusOK || string(body) != "finished") {
			err = &unexpectedResponseError{status: response.StatusCode, body: string(body)}
		}
		responseDone <- err
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("request did not enter handler")
	}
	cancel()
	select {
	case err := <-serverDone:
		t.Fatalf("server exited before active request completed: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	close(release)

	select {
	case err := <-responseDone:
		if err != nil {
			t.Fatalf("active request failed during shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("active request did not finish")
	}
	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatalf("runServer: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not shut down")
	}
}

type unexpectedResponseError struct {
	status int
	body   string
}

type inMemoryListener struct {
	connections chan net.Conn
	closed      chan struct{}
	closeOnce   sync.Once
}

func (l *inMemoryListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.connections:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *inMemoryListener) Close() error {
	l.closeOnce.Do(func() { close(l.closed) })
	return nil
}

func (l *inMemoryListener) Addr() net.Addr {
	return inMemoryAddr("test")
}

type inMemoryAddr string

func (a inMemoryAddr) Network() string { return "memory" }
func (a inMemoryAddr) String() string  { return string(a) }

func (e *unexpectedResponseError) Error() string {
	return "unexpected response: status=" + http.StatusText(e.status) + " body=" + e.body
}
