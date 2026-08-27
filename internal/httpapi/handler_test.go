package httpapi_test

import (
	"archive-deacidification-chamber/internal/bootstrap"
	"archive-deacidification-chamber/internal/httpapi"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrontendBuildCallsLiveBackend(t *testing.T) {
	server := newHTTPServer(t)
	defer server.Close()
	response, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	index := readBody(t, response)
	if response.StatusCode != http.StatusOK || !strings.Contains(index, "古籍脱酸舱联锁台") || !strings.Contains(index, "/app.js") {
		t.Fatalf("unexpected frontend response: %d %s", response.StatusCode, index)
	}
	response, err = http.Get(server.URL + "/app.js")
	if err != nil {
		t.Fatal(err)
	}
	app := readBody(t, response)
	if !strings.Contains(app, "fetch(") || !strings.Contains(app, "/api/v1/batches") {
		t.Fatal("built frontend does not call the live backend")
	}
}

func TestHTTPErrorUsesStableEnvelope(t *testing.T) {
	server := newHTTPServer(t)
	defer server.Close()
	response, err := http.Post(server.URL+"/api/v1/batches", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var envelope struct {
		Error struct {
			Code  string `json:"code"`
			Field string `json:"field"`
		} `json:"error"`
	}
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusUnprocessableEntity || envelope.Error.Code != "validation_failed" || envelope.Error.Field == "" {
		t.Fatalf("unexpected error contract: status=%d body=%+v", response.StatusCode, envelope)
	}
}

func TestHTTPEventsContinueAfterSequence(t *testing.T) {
	server := newHTTPServer(t)
	defer server.Close()
	body := `{"id":"http-batch","material_category":"古籍","load_count":2,"recipe_version":"archive-paper-v1","calibration_versions":{"pressure":"identity-v1","temperature":"identity-v1","humidity":"identity-v1","concentration":"identity-v1","pump":"identity-v1"}}`
	response, err := http.Post(server.URL+"/api/v1/batches", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	_ = readBody(t, response)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create status: %d", response.StatusCode)
	}
	response, err = http.Get(server.URL + "/api/v1/batches/http-batch/events?after=0")
	if err != nil {
		t.Fatal(err)
	}
	var first struct {
		Events []struct {
			Sequence int64 `json:"sequence"`
		} `json:"events"`
	}
	if err := json.NewDecoder(response.Body).Decode(&first); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if len(first.Events) != 1 {
		t.Fatalf("expected create event, got %d", len(first.Events))
	}
	response, err = http.Get(server.URL + "/api/v1/batches/http-batch/events?after=1")
	if err != nil {
		t.Fatal(err)
	}
	var continued struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.NewDecoder(response.Body).Decode(&continued); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if len(continued.Events) != 0 {
		t.Fatalf("cursor should exclude prior event, got %d", len(continued.Events))
	}
}

func newHTTPServer(t *testing.T) *httptest.Server {
	t.Helper()
	t.Setenv("DATABASE_PATH", filepath.Join(t.TempDir(), "chamber.db"))
	application, err := bootstrap.Application()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = application.Close() })
	return httptest.NewServer(httpapi.New(application))
}

func readBody(t *testing.T, response *http.Response) string {
	t.Helper()
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
