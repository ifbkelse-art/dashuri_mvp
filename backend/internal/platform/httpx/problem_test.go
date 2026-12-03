package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"dashuri/backend/internal/platform/apperr"
)

func TestWriteErrorUsesProblemURN(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/x", nil)
	WriteError(rec, req, apperr.NotFound("host"))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
	var p Problem
	if err := json.NewDecoder(rec.Body).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if p.Type != "urn:dashuri:problem:not_found" || p.Code != "not_found" {
		t.Fatalf("type %q code %q", p.Type, p.Code)
	}
}
