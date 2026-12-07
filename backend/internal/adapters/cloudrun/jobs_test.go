package cloudrun

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStartRunsTheJobWithTheRuntimeToken(t *testing.T) {
	var ran bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if r.Header.Get("Metadata-Flavor") != "Google" {
				t.Errorf("metadata header missing")
			}
			_, _ = w.Write([]byte(`{"access_token":"tok"}`))
		case "/v2/projects/p/locations/l/jobs/j:run":
			ran = r.Method == http.MethodPost && r.Header.Get("Authorization") == "Bearer tok"
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	j := Job{Name: "projects/p/locations/l/jobs/j", MetadataURL: srv.URL + "/token", Endpoint: srv.URL}
	if err := j.Start(context.Background()); err != nil || !ran {
		t.Fatalf("Start: err=%v ran=%v", err, ran)
	}
	j.Name = "projects/p/locations/l/jobs/missing"
	if err := j.Start(context.Background()); err == nil {
		t.Fatal("want an error for a refused run")
	}
}
