package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	var gotToken string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/health" {
			http.NotFound(w, r)
			return
		}
		gotToken = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"status":"ok","version":"v1.2.3","format":2}`))
	}))
	defer ts.Close()

	health, err := New(ts.URL, "demo", "secret").Health(context.Background())
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if health.Version != "v1.2.3" || health.Format != 2 {
		t.Errorf("health = %+v", health)
	}
	if gotToken != "Bearer secret" {
		t.Errorf("authorization = %q", gotToken)
	}
}
