package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/sPROFFEs/PrAImate/internal/ollama"
)

func openCodeLaunchContent(cfg *EffectiveExecutionConfig) string {
	if raw, ok := cfg.Env["OPENCODE_CONFIG_CONTENT"]; ok {
		return raw
	}
	return os.Getenv("OPENCODE_CONFIG_CONTENT")
}

func openCodeLaunchConfig(cfg *EffectiveExecutionConfig) (map[string]any, error) {
	config := map[string]any{}
	if raw := openCodeLaunchContent(cfg); raw != "" && (ollama.UnmarshalOpenCodeConfig([]byte(raw), &config) != nil || config == nil) {
		return nil, errors.New("invalid OpenCode launch configuration")
	}
	return config, nil
}

func saveOpenCodeLaunchConfig(cfg *EffectiveExecutionConfig, config map[string]any) error {
	raw, err := json.Marshal(config)
	if err != nil {
		return err
	}
	if cfg.Env == nil {
		cfg.Env = map[string]string{}
	}
	cfg.Env["OPENCODE_CONFIG_CONTENT"] = string(raw)
	return nil
}

func openCodeConfigChild(parent map[string]any, key string) (map[string]any, error) {
	object, err := openCodeConfigObject(parent, key)
	if err == nil {
		parent[key] = object
	}
	return object, err
}

func openCodeLaunchProvider(config map[string]any, route ollama.OpenCodeRoute) (provider, settings map[string]any, err error) {
	group, options := "provider", "options"
	if route.V2 {
		group, options = "providers", "settings"
	}
	providers, err := openCodeConfigChild(config, group)
	if err != nil {
		return nil, nil, err
	}
	provider, err = openCodeConfigChild(providers, route.Provider)
	if err != nil {
		return nil, nil, err
	}
	settings, err = openCodeConfigChild(provider, options)
	return provider, settings, err
}

// A managed key and its endpoint are declared together in the launch overlay.
// This also repairs registrations made before a host had a key in the vault.
func (c *Core) prepareOpenCodeAuth(ctx context.Context, cfg *EffectiveExecutionConfig) error {
	routes, _, err := ollama.OpenCodeProviderRoutes(cfg.Cwd, openCodeLaunchContent(cfg))
	if err != nil {
		return err
	}
	config := map[string]any{}
	changed := false
	for name, route := range routes {
		if route.CustomKey || (name != "praimate-local" && !strings.HasPrefix(name, "praimate_")) || (name == "praimate-local" && cfg.Local != nil) {
			continue
		}
		variable := ollama.OpenCodeAPIKeyEnv(name)
		if _, present := cfg.Env[variable]; !present {
			continue
		}
		key, managed, err := c.localEndpointCredentialForRoute(ctx, route.Endpoint)
		if err != nil {
			return err
		}
		cfg.Env[variable] = key
		if !managed || key == "" {
			continue
		}
		if !changed {
			config, err = openCodeLaunchConfig(cfg)
			if err != nil {
				return err
			}
		}
		_, settings, err := openCodeLaunchProvider(config, route)
		if err != nil {
			return err
		}
		settings["apiKey"] = "{env:" + variable + "}"
		settings["baseURL"] = ollama.OpenAIEndpoint(route.Endpoint)
		changed = true
	}
	if cfg.Local != nil {
		if !changed {
			config, err = openCodeLaunchConfig(cfg)
			if err != nil {
				return err
			}
		}
		route := routes["praimate-local"]
		route.Provider = "praimate-local"
		provider, settings, err := openCodeLaunchProvider(config, route)
		if err != nil {
			return err
		}
		if provider["name"] == nil {
			provider["name"] = "PrAImate local endpoint"
		}
		if route.V2 {
			if provider["package"] == nil {
				provider["package"] = "aisdk:@ai-sdk/openai-compatible"
			}
		} else if provider["npm"] == nil {
			provider["npm"] = "@ai-sdk/openai-compatible"
		}
		models, err := openCodeConfigChild(provider, "models")
		if err != nil {
			return err
		}
		if models[cfg.Local.Model] == nil {
			models[cfg.Local.Model] = map[string]any{"name": cfg.Local.Model}
		}
		settings["baseURL"] = ollama.OpenAIEndpoint(cfg.Local.Endpoint)
		settings["apiKey"] = "{env:OPENAI_API_KEY}"
		changed = true
	}
	if changed {
		return saveOpenCodeLaunchConfig(cfg, config)
	}
	return nil
}

// PrepareOpenCodeTerminal shares the backend's local auth and TLS setup with
// Studio's authenticated terminal RPC, without rewriting the project config.
func (c *Core) PrepareOpenCodeTerminal(ctx context.Context, req ExecutionRequest) (*EffectiveExecutionConfig, error) {
	cfg, err := c.ResolveExecutionConfig(ctx, req)
	if err != nil {
		return nil, err
	}
	route, err := ollama.ConfiguredOpenCodeRoute(cfg.Model, cfg.Cwd)
	if err != nil {
		return nil, err
	}
	selected := ""
	if route != nil && cfg.Local == nil {
		selected = ollama.OpenCodeAPIKeyEnv(route.Provider)
	}
	for name := range cfg.Env {
		if strings.HasPrefix(name, "PRAIMATE_LLM_") && name != selected {
			delete(cfg.Env, name)
		}
	}
	return cfg, c.prepareOpenCodeLaunch(ctx, cfg)
}

func (c *Core) prepareOpenCodeLaunch(ctx context.Context, cfg *EffectiveExecutionConfig) error {
	if err := c.prepareOpenCodeAuth(ctx, cfg); err != nil {
		return fmt.Errorf("prepare OpenCode local credentials: %w", err)
	}
	if err := c.prepareOpenCodeLocalBudget(ctx, cfg); err != nil {
		return fmt.Errorf("prepare local OpenCode model limits: %w", err)
	}
	if err := c.prepareCLIHostTLS(ctx, cfg); err != nil {
		return fmt.Errorf("prepare host certificates: %w", err)
	}
	return nil
}
