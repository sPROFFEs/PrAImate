package core

import (
	"context"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestNativeTurnReusesVerifiedTLSAcrossToolSteps(t *testing.T) {
	c := nativeTestCore(t)
	run := nativeTestRun(c)
	var requests, connections atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if requests.Add(1) == 1 {
			fmt.Fprint(w, nativeSSE("", "tool_calls", nativeCall("read", "read_file", `{"path":"missing-fixture.txt"}`)))
			return
		}
		fmt.Fprint(w, nativeSSE("done", "stop"))
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connections.Add(1)
		}
	}
	srv.StartTLS()
	defer srv.Close()
	run.local.Endpoint = srv.URL
	run.local.TLSCertificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	adapter := &nativeCLIAdapter{}
	reply, err := adapter.SingleShotStream(withNativeExecution(context.Background(), run), SingleShotOpts{Cwd: t.TempDir(), Message: "Run the fixture"}, nil)
	if err != nil || reply == nil || reply.Text != "done" || requests.Load() != 2 || connections.Load() != 1 {
		t.Fatalf("tool loop reused %d connections for %d requests: %v", connections.Load(), requests.Load(), err)
	}
}
