package core

import (
	"context"
	"strings"

	"github.com/sPROFFEs/PrAImate/internal/ollama"
)

// Set model limits on the launch, including existing provider registrations.
// Leave other providers alone and keep the API key out of the config document.
func (c *Core) prepareOpenCodeLocalBudget(ctx context.Context, cfg *EffectiveExecutionConfig) error {
	route := ChatLocalEndpoint{}
	provider := ollama.OpenCodeRoute{Provider: "praimate-local"}
	if cfg.Local != nil {
		route = *cfg.Local
		routes, _, err := ollama.OpenCodeProviderRoutes(cfg.Cwd, openCodeLaunchContent(cfg))
		if err != nil {
			return err
		}
		provider.V2 = routes[provider.Provider].V2
	} else {
		selected, err := ollama.SelectedOpenCodeRoute(cfg.Model, cfg.Cwd, openCodeLaunchContent(cfg))
		if err != nil || selected == nil {
			return err
		}
		provider = *selected
		if provider.Provider != "praimate-local" && !strings.HasPrefix(provider.Provider, "praimate_") {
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

	config, err := openCodeLaunchConfig(cfg)
	if err != nil {
		return err
	}
	providerConfig, options, err := openCodeLaunchProvider(config, provider)
	if err != nil {
		return err
	}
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
	models, err = openCodeConfigChild(providerConfig, "models")
	if err != nil {
		return err
	}
	model, err = openCodeConfigChild(models, route.Model)
	if err != nil {
		return err
	}
	limits, err = openCodeConfigChild(model, "limit")
	if err != nil {
		return err
	}
	if window > 0 {
		limits["context"] = window
	}
	limits["output"] = output
	if err := saveOpenCodeLaunchConfig(cfg, config); err != nil {
		return err
	}
	if cfg.Local != nil {
		local := *cfg.Local
		local.ContextTokens, local.OutputTokens = window, output
		cfg.Local = &local
	}
	return nil
}
