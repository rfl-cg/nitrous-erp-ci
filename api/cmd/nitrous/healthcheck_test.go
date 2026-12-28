package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestHealthcheck(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Errorf("caminho %q", r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)

	if err := healthcheck(context.Background(), ":"+u.Port()); err != nil {
		t.Fatalf("API saudável deveria passar: %v", err)
	}
	if err := healthcheck(context.Background(), "127.0.0.1:"+u.Port()); err != nil {
		t.Fatalf("com host: %v", err)
	}
	status = http.StatusServiceUnavailable
	if err := healthcheck(context.Background(), ":"+u.Port()); err == nil {
		t.Fatal("503 deveria falhar")
	}
	srv.Close()
	if err := healthcheck(context.Background(), ":"+u.Port()); err == nil {
		t.Fatal("servidor fora do ar deveria falhar")
	}
}
