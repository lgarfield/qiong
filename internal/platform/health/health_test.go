package health

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandlerReportsService(t *testing.T) {
	for _, service := range []string{"api", "worker"} {
		t.Run(service, func(t *testing.T) {
			response := httptest.NewRecorder()
			Handler(service).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))

			if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("unexpected health response: %d %s", response.Code, response.Header())
			}
			var body struct {
				Status  string
				Service string
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode health response: %v", err)
			}
			if body.Status != "ok" || body.Service != service {
				t.Fatalf("unexpected health payload: %+v", body)
			}
		})
	}
}

func TestHandlerRejectsWritingHealth(t *testing.T) {
	response := httptest.NewRecorder()
	Handler("api").ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/healthz", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
}
