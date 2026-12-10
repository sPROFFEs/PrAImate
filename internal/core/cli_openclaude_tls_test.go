package core

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sPROFFEs/PrAImate/internal/hosttls"
)

func openClaudeTLSFixture(t *testing.T, ctx context.Context) (*Core, *EffectiveExecutionConfig) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("OPENCLAUDE_CONFIG_DIR", filepath.Join(home, ".openclaude"))
	t.Setenv("DISABLE_NON_ESSENTIAL_MODEL_CALLS", "1")
	t.Setenv("CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "1")
	t.Setenv("NODE_EXTRA_CA_CERTS", "")
	t.Setenv("NODE_TLS_REJECT_UNAUTHORIZED", "")
	c := nativeTestCore(t)
	upstream := missingIssuerServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-key" || r.Header.Get(cliTLSHeader) != "" {
			t.Error("incorrect provider authentication")
			http.Error(w, "bad fixture credentials", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/fixture/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			w.Write([]byte(nativeSSE("trusted-openclaude-ok", "stop")))
		case "/fixture/v1/models":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"object":"list","data":[{"id":"fixture","object":"model"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	cert, err := hosttls.Inspect(ctx, upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.TrustLocalHostCertificate(ctx, upstream.URL, cert.Trust); err != nil {
		t.Fatal(err)
	}
	endpoint := upstream.URL + "/fixture/v1"
	if _, err := c.SaveLocalHost(ctx, LocalHost{ID: "openclaude-fixture", Endpoint: endpoint, APIKey: "fixture-key"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := c.ResolveExecutionConfig(ctx, ExecutionRequest{
		Surface: SurfaceChat, CLI: "openclaude", Cwd: t.TempDir(),
		Local: &ChatLocalEndpoint{Endpoint: endpoint, Model: "fixture", ContextTokens: 65536, OutputTokens: 2048},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.PrepareExecution(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	return c, cfg
}

func TestOpenClaudeLocalHTTPSUsesScopedTrust(t *testing.T) {
	ctx := context.Background()
	c, cfg := openClaudeTLSFixture(t, ctx)
	base, credential := cfg.Env["OPENAI_BASE_URL"], cfg.Env["OPENAI_API_KEY"]
	if !strings.HasPrefix(base, "http://127.0.0.1:") || !strings.HasSuffix(base, "/fixture/v1") || credential == "" || credential == cfg.Local.APIKey {
		t.Fatal("OpenClaude launch did not receive a scoped bridge credential")
	}
	var limits map[string]int
	if err := json.Unmarshal([]byte(cfg.Env["CLAUDE_CODE_OPENAI_MAX_OUTPUT_TOKENS"]), &limits); err != nil || limits["fixture"] != 2048 {
		t.Fatal("model output limit was lost at launch")
	}
	get := func(url, key, origin string, want int) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Origin", origin)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("status = %d, want %d", resp.StatusCode, want)
		}
	}
	get(base+"/models", credential, "", http.StatusOK)
	get(base+"/models", "wrong", "", http.StatusUnauthorized)
	get(base+"/models", credential, "https://example.test", http.StatusUnauthorized)
	get(strings.TrimSuffix(base, "/fixture/v1")+"/outside", credential, "", http.StatusNotFound)
	get(base+"/%2e%2e/outside", credential, "", http.StatusNotFound)
	// A terminal launched with the globally registered OpenClaude model also
	// inherits TLS and token settings, even without an explicit local override.
	terminal, err := c.ResolveExecutionConfig(ctx, ExecutionRequest{Surface: SurfaceTerminal, CLI: "openclaude", Cwd: cfg.Cwd})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.PrepareExecution(ctx, terminal); err != nil {
		t.Fatal(err)
	}
	if terminal.Env["OPENAI_BASE_URL"] != base || terminal.Env["CLAUDE_CODE_OPENAI_MAX_OUTPUT_TOKENS"] != cfg.Env["CLAUDE_CODE_OPENAI_MAX_OUTPUT_TOKENS"] {
		t.Fatal("terminal did not inherit the registered local route")
	}
	if err := c.RemoveLocalHostCertificate(ctx, cfg.Local.Endpoint); err != nil {
		t.Fatal(err)
	}
	get(base+"/models", credential, "", http.StatusBadRequest)
}

func TestOpenClaudeInstalledHostTLS(t *testing.T) {
	bin := os.Getenv("PRAIMATE_TEST_OPENCLAUDE_BINARY")
	if bin == "" {
		t.Skip("set PRAIMATE_TEST_OPENCLAUDE_BINARY to test installed OpenClaude with HTTPS")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	c, cfg := openClaudeTLSFixture(t, ctx)
	adapter := NewOpenClaudeAdapter()
	adapter.BinaryPath = bin
	reply, err := adapter.SingleShotStream(ctx, SingleShotOpts{Cwd: cfg.Cwd, Message: "Say hello", Model: cfg.Model, Env: cfg.Env}, nil)
	if err != nil || reply == nil || reply.ExitCode != 0 || reply.SessionID == "" || !strings.Contains(reply.Text, "trusted-openclaude-ok") {
		t.Fatalf("OpenClaude did not complete over trusted HTTPS: reply=%+v err=%v", reply, err)
	}
	resumed, err := adapter.ResumeStream(ctx, reply.SessionID, ResumeOpts{Cwd: cfg.Cwd, Message: "Say hello again", Model: cfg.Model, Env: cfg.Env}, nil)
	if err != nil || resumed == nil || resumed.ExitCode != 0 || !strings.Contains(resumed.Text, "trusted-openclaude-ok") {
		t.Fatalf("OpenClaude did not resume over trusted HTTPS: reply=%+v err=%v", resumed, err)
	}
	if err := c.RemoveLocalHostCertificate(ctx, cfg.Local.Endpoint); err != nil {
		t.Fatal(err)
	}
	if err := c.PrepareExecution(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	failed, err := adapter.SingleShotStream(ctx, SingleShotOpts{Cwd: cfg.Cwd, Message: "Say hello", Model: cfg.Model, Env: cfg.Env}, nil)
	if err == nil || ctx.Err() != nil {
		t.Fatalf("untrusted issuer should fail without timing out: %v", err)
	}
	detail := err.Error()
	if failed != nil {
		detail += failed.Text
	}
	if !strings.Contains(detail, "Review this host in Local LLM settings") {
		t.Fatalf("untrusted issuer did not produce an actionable error: %s", detail)
	}
}
