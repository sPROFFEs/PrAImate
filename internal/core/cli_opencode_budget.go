package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/sPROFFEs/PrAImate/internal/ollama"
)

// Set model limits on the launch, including existing provider registrations.
// Leave other providers alone and keep the API key out of the config document.
func (c *Core) prepareOpenCodeLocalBudget(ctx context.Context, cfg *EffectiveExecutionConfig) error {
	route := ChatLocalEndpoint{}
	provider := "praimate-local"
	if cfg.Local != nil {
		route = *cfg.Local
	} else {
		selected, err := ollama.ConfiguredOpenCodeRoute(cfg.Model, cfg.Cwd)
		if err != nil || selected == nil {
			return err
		}
		provider = selected.Provider
		if provider != "praimate-local" && !strings.HasPrefix(provider, "praimate_") {
			_, managed, err := c.localEndpointCredentialForRoute(ctx, selected.Endpoint)
			if err != nil || !managed {
				return err
			}
		}
		route = ChatLocalEndpoint{Endpoint: selected.Endpoint, Model: selected.Model,
			ContextTokens: selected.ContextTokens, OutputTokens: selected.OutputTokens}
	}
	if route.Model == "" {
		return nil
	}

	config := map[string]any{}
	raw, provided := cfg.Env["OPENCODE_CONFIG_CONTENT"]
	if !provided {
		raw = os.Getenv("OPENCODE_CONFIG_CONTENT")
	}
	if raw != "" && (json.Unmarshal([]byte(raw), &config) != nil || config == nil) {
		return fmt.Errorf("invalid OpenCode launch configuration")
	}
	// An existing launch override can deliberately select another endpoint.
	// Do not probe a different backend or apply this host's limits to it.
	providers, _ := config["provider"].(map[string]any)
	providerConfig, _ := providers[provider].(map[string]any)
	options, _ := providerConfig["options"].(map[string]any)
	if endpoint, _ := options["baseURL"].(string); endpoint != "" && ollama.OpenAIEndpoint(endpoint) != ollama.OpenAIEndpoint(route.Endpoint) {
		return nil
	}
	models, _ := providerConfig["models"].(map[string]any)
	model, _ := models[route.Model].(map[string]any)
	limits, _ := model["limit"].(map[string]any)
	if value, ok := limits["context"].(float64); ok && value > 0 && value <= 2_000_000 {
		route.ContextTokens = int(value)
	}
	if value, ok := limits["output"].(float64); ok && value > 0 && value <= 2_000_000 {
		route.OutputTokens = int(value)
	}
	resolved, err := c.resolveNativeConnection(ctx, &route, "", false)
	if err != nil {
		return err
	}
	window, output := resolved.ContextTokens, resolved.OutputTokens
	if serving, source := c.nativeLimits.lookup(ctx, *resolved); !strings.Contains(source, "server window unknown") {
		if window <= 0 || serving < window {
			window = serving
		}
	}
	if output <= 0 {
		// Some gateways omit serving limits from /models. Set an output
		// reserve in that case and leave the context window unspecified.
		output = 4096
		if window > 0 {
			output = autoOutputTokens(window, 0)
		}
	}
	if window > 0 {
		output = min(output, max(1, window-max(512, window/20)))
	}
	if err := setOpenCodeModelBudget(cfg, config, provider, route.Model, window, output); err != nil {
		return err
	}
	if cfg.Local != nil {
		local := *cfg.Local
		local.ContextTokens, local.OutputTokens = window, output
		cfg.Local = &local
	}
	return nil
}

func setOpenCodeModelBudget(cfg *EffectiveExecutionConfig, config map[string]any, providerID, modelID string, window, output int) error {
	object := config
	for _, key := range []string{"provider", providerID, "models", modelID, "limit"} {
		child, err := openCodeConfigObject(object, key)
		if err != nil {
			return err
		}
		object[key] = child
		object = child
	}
	if window > 0 {
		object["context"] = window
	}
	object["output"] = output
	encoded, err := json.Marshal(config)
	if err != nil {
		return err
	}
	if cfg.Env == nil {
		cfg.Env = map[string]string{}
	}
	cfg.Env["OPENCODE_CONFIG_CONTENT"] = string(encoded)
	return nil
}
