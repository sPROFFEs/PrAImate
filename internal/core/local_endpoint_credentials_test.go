package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sPROFFEs/PrAImate/internal/ollama"
)

func TestOpenCodeLaunchUsesKeyAddedAfterRegistration(t *testing.T) {
	c := nativeTestCore(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	ctx := context.Background()
	const endpoint = "http://127.0.0.1:12345"
	const provider = "praimate_fixture"
	if _, err := ollama.ApplyOpenCodeModels(provider, "Fixture", ollama.Settings{Endpoint: endpoint}, []string{"test-model"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SaveLocalHost(ctx, LocalHost{ID: "fixture", Endpoint: endpoint, APIKey: "fixture-key"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := c.ResolveExecutionConfig(ctx, ExecutionRequest{Surface: SurfaceChat, CLI: "praimate-code", Cwd: t.TempDir(), Model: provider + "/test-model"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.PrepareExecution(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	variable := ollama.OpenCodeAPIKeyEnv(provider)
	config := cfg.Env["OPENCODE_CONFIG_CONTENT"]
	if cfg.Env[variable] != "fixture-key" || !strings.Contains(config, "{env:"+variable+"}") || strings.Contains(config, "fixture-key") {
		t.Fatal("launch must reference the newly saved key without embedding it")
	}
}

func TestLocalModelExecutionKeepsEachProviderCredential(t *testing.T) {
	c := nativeTestCore(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	for _, host := range []LocalHost{{ID: "a", Endpoint: "https://a.test", APIKey: "key-a"}, {ID: "b", Endpoint: "https://b.test", APIKey: "key-b"}} {
		if _, err := c.SaveLocalHost(ctx, host); err != nil {
			t.Fatal(err)
		}
		if _, err := ollama.ApplyOpenCodeModels("praimate_"+host.ID, host.ID, ollama.Settings{Endpoint: host.Endpoint, APIKey: host.APIKey}, []string{"same/model"}, false); err != nil {
			t.Fatal(err)
		}
	}
	for _, cli := range []string{"opencode", "praimate-code", "openclaude"} {
		cfg, err := c.ResolveExecutionConfig(ctx, ExecutionRequest{Surface: SurfaceChat, CLI: cli, Cwd: t.TempDir(), Local: &ChatLocalEndpoint{Endpoint: "https://b.test", Model: "same/model"}})
		if err != nil || cfg.Env["OPENAI_API_KEY"] != "key-b" {
			t.Fatalf("%s lost non-default host credential: %v", cli, err)
		}
	}
	for _, model := range []string{"praimate_a/same/model", "praimate_b/same/model"} {
		cfg, err := c.ResolveExecutionConfig(ctx, ExecutionRequest{Surface: SurfaceTerminal, CLI: "praimate-code", Cwd: t.TempDir(), Model: model})
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Env[ollama.OpenCodeAPIKeyEnv("praimate_a")] != "key-a" || cfg.Env[ollama.OpenCodeAPIKeyEnv("praimate_b")] != "key-b" {
			t.Fatal("provider keys were mixed")
		}
	}
	key, err := c.localEndpointCredential(ctx, "https://unregistered.test")
	if err != nil || key != "" {
		t.Fatal("default credential leaked to unrelated endpoint")
	}
	if _, err := c.SaveLocalHost(ctx, LocalHost{ID: "b", Endpoint: "https://b.test", RemoveAPIKey: true}); err != nil {
		t.Fatal(err)
	}
	cfg, err := c.ResolveExecutionConfig(ctx, ExecutionRequest{Surface: SurfaceTerminal, CLI: "praimate-code", Cwd: t.TempDir(), Model: "praimate_b/same/model"})
	if err != nil {
		t.Fatal(err)
	}
	if value, exists := cfg.Env["OPENAI_API_KEY"]; !exists || value != "" || cfg.Env[ollama.OpenCodeAPIKeyEnv("praimate_b")] != "" {
		t.Fatal("removed key can fall back to an inherited credential")
	}
}

func TestOpenCodeV2LaunchKeepsKeysScopedToEffectiveRoute(t *testing.T) {
	c := nativeTestCore(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("OPENCODE_CONFIG", "")
	ctx := context.Background()
	project := t.TempDir()
	const provider = "praimate_fixture"
	const endpoint = "http://127.0.0.1:12345"
	const other = "http://127.0.0.1:12346"
	for _, host := range []LocalHost{{ID: "fixture", Endpoint: endpoint, APIKey: "fixture-first-key"}, {ID: "other", Endpoint: other, APIKey: "fixture-second-key"}} {
		if _, err := c.SaveLocalHost(ctx, host); err != nil {
			t.Fatal(err)
		}
	}
	config := `{
	  // OpenCode 2.x accepts JSONC and an object model selector.
	  "model": {"providerID":"praimate_fixture","model":"hf/model"},
	  "providers": {"praimate_fixture":{"settings":{"baseURL":"` + endpoint + `/v1"}, "models":{"hf/model":{"limit":{"context":65536,"output":3000}}},},},
	}`
	if err := os.WriteFile(filepath.Join(project, "opencode.jsonc"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	variable := ollama.OpenCodeAPIKeyEnv(provider)
	for _, tc := range []struct{ name, launch, key string }{
		{"saved", "", "fixture-first-key"},
		{"changed", `{"providers":{"praimate_fixture":{"settings":{"baseURL":"` + other + `/v1"}}}}`, "fixture-second-key"},
		{"unmanaged", `{"providers":{"praimate_fixture":{"settings":{"baseURL":"http://127.0.0.1:12347/v1"}}}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OPENCODE_CONFIG_CONTENT", tc.launch)
			cfg, err := c.ResolveExecutionConfig(ctx, ExecutionRequest{Surface: SurfaceChat, CLI: "praimate-code", Cwd: project})
			if err != nil {
				t.Fatal(err)
			}
			if err := c.PrepareExecution(ctx, cfg); err != nil {
				t.Fatal(err)
			}
			raw := cfg.Env["OPENCODE_CONFIG_CONTENT"]
			if cfg.Env[variable] != tc.key || strings.Contains(raw, "fixture-first-key") || strings.Contains(raw, "fixture-second-key") {
				t.Fatal("wrong provider key or leaked credential")
			}
			if tc.key != "" && (!strings.Contains(raw, `"settings":`) || !strings.Contains(raw, "{env:"+variable+"}") || !strings.Contains(raw, "65536") || strings.Contains(raw, `"provider":`)) {
				t.Fatal("invalid V2 launch overlay")
			}
		})
	}
}
