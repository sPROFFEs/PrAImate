package core

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Codex's turn.completed usage covers the whole thread, including turns that
// an earlier process already recorded.
const codexThreadTotal = `{"type":"turn.completed","usage":{"input_tokens":360,"cached_input_tokens":150,"output_tokens":120}}`

func postCodexUsage(t *testing.T, u *codexUsage, second, input, output int) {
	t.Helper()
	body := fmt.Sprintf(`{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"timeUnixNano":"%d","attributes":[{"key":"event.name","value":{"stringValue":"codex.sse_event"}},{"key":"event.kind","value":{"stringValue":"response.completed"}},{"key":"conversation.id","value":{"stringValue":"thread"}},{"key":"input_token_count","value":{"intValue":"%d"}},{"key":"output_token_count","value":{"intValue":"%d"}}]}]}]}]}`, second, input, output)
	req, err := http.NewRequest("POST", u.receiver.endpoint+"/v1/logs", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+u.receiver.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("receiver status: %d", res.StatusCode)
	}
}

func TestCodexUsageCountsOnlyThisProcess(t *testing.T) {
	for _, tc := range []struct {
		name          string
		resumed       bool
		reports       int
		input, output int64
		calls         int
	}{
		{"resumed turn uses its own responses", true, 2, 240, 80, 2},
		{"new thread uses its own responses", false, 2, 240, 80, 2},
		{"resumed turn without reports stays unknown", true, 0, 0, 0, 0},
		{"new thread without reports uses the stream", false, 0, 360, 120, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var total UsageAccumulator
			u := beginCodexUsage("model", nil, total.Observe, tc.resumed)
			defer u.Close()
			if u.receiver == nil {
				t.Fatal("usage receiver did not start")
			}
			parseCodexStream(strings.NewReader(codexThreadTotal), u.handler())
			for i := 0; i < tc.reports; i++ {
				postCodexUsage(t, u, i+1, 120, 40)
			}
			u.flush()
			input, output, calls, _ := total.Snapshot()
			if input != tc.input || output != tc.output || calls != tc.calls {
				t.Fatalf("got %d/%d in %d reports, want %d/%d in %d", input, output, calls, tc.input, tc.output, tc.calls)
			}
		})
	}
}

func TestCodexResumeStreamDoesNotRecordThreadTotal(t *testing.T) {
	skipOnWindows(t)
	root := t.TempDir()
	t.Setenv("PRAIMATE_CODEX_FIXTURE_ARGS", filepath.Join(root, "args"))
	fakeBinOnPath(t, "codex", `
printf '%s\n' "$@" > "$PRAIMATE_CODEX_FIXTURE_ARGS"
cat > /dev/null
printf '%s\n' '{"type":"thread.started","thread_id":"thread"}' '{"type":"item.completed","item":{"id":"m","type":"agent_message","text":"ok"}}' '`+codexThreadTotal+`'
`)
	var total UsageAccumulator
	reply, err := NewCodexAdapter().ResumeStream(context.Background(), "thread", ResumeOpts{Cwd: root, Message: "again"}, total.Observe)
	if err != nil || reply.Text != "ok" {
		t.Fatalf("resume failed: %+v %v", reply, err)
	}
	if input, output, calls, _ := total.Snapshot(); input != 0 || output != 0 || calls != 0 {
		t.Fatalf("thread total recorded as one turn: %d/%d in %d reports", input, output, calls)
	}
	args, err := os.ReadFile(filepath.Join(root, "args"))
	if err != nil || !strings.Contains(string(args), "otel.exporter.otlp-http.endpoint=") || !strings.HasSuffix(string(args), "\nthread\n-\n") {
		t.Fatalf("wrong resume invocation: %q %v", args, err)
	}
}

// Three identical turns must cost the same each, although Codex's own counter
// grows from one to the next.
func TestCodexInstalledResumedUsageCompatibility(t *testing.T) {
	bin := os.Getenv("PRAIMATE_TEST_CODEX_BINARY")
	if bin == "" {
		t.Skip("set PRAIMATE_TEST_CODEX_BINARY to test an installed Codex version")
	}
	backend := codexUsageBackend()
	defer backend.Close()
	home, workspace := t.TempDir(), t.TempDir()
	config := fmt.Sprintf(`model_provider = "fixture"
check_for_update_on_startup = false
analytics.enabled = false
[model_providers.fixture]
name = "fixture"
base_url = "%s/v1"
wire_api = "responses"
requires_openai_auth = false
supports_websockets = false
`, backend.URL)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", home)
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	a := NewCodexAdapter()
	session := ""
	for turn := 1; turn <= 3; turn++ {
		var total UsageAccumulator
		var reply *Reply
		var err error
		if session == "" {
			reply, err = a.SingleShotStream(ctx, SingleShotOpts{Cwd: workspace, Message: "Reply ok.", Model: "praimate-usage-fixture"}, total.Observe)
		} else {
			reply, err = a.ResumeStream(ctx, session, ResumeOpts{Cwd: workspace, Message: "Reply ok.", Model: "praimate-usage-fixture"}, total.Observe)
		}
		if err != nil {
			t.Fatalf("turn %d: %v", turn, err)
		}
		session = reply.SessionID
		if input, output, calls, _ := total.Snapshot(); input != 120 || output != 40 || calls != 1 {
			t.Fatalf("turn %d: got %d/%d in %d reports, want 120/40 in 1", turn, input, output, calls)
		}
	}
}
