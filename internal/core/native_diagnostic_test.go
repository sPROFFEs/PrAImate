package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNativeDiagnosticRedactsAuthenticationFailures(t *testing.T) {
	core := nativeTestCore(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Error("diagnostic did not use configured credential")
		}
		http.Error(w, "fixture-key was not accepted", http.StatusUnauthorized)
	}))
	defer srv.Close()
	result := core.DiagnoseNative(context.Background(), &ChatLocalEndpoint{Endpoint: srv.URL, Model: "fixture", APIKey: "fixture-key"}, "")
	encoded, err := json.Marshal(result)
	if err != nil || result.OK || result.Catalogue != "authentication_failed" || result.HTTPStatus != 401 || !result.KeyConfigured || strings.Contains(string(encoded), "fixture-key") {
		t.Fatal("doctor did not return a redacted authentication failure")
	}
}
