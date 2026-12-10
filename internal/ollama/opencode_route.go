package ollama

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Provider-specific names prevent one local host's key being used by another
// provider or subagent in the same OpenCode process. No key enters JSON files.
func OpenCodeAPIKeyEnv(provider string) string {
	hash := sha256.Sum256([]byte(provider))
	return "PRAIMATE_LLM_" + strings.ToUpper(fmt.Sprintf("%x", hash[:8]))
}

// ConfiguredOpenCodeRoute locates the selected provider's endpoint without
// returning its credentials. Project routes override global provider options.
func ConfiguredOpenCodeRoutes(cwd string) (map[string]Settings, string, error) {
	providers, model, err := OpenCodeProviderRoutes(cwd, os.Getenv("OPENCODE_CONFIG_CONTENT"))
	routes := make(map[string]Settings, len(providers))
	for name, provider := range providers {
		routes[name] = provider.Settings
	}
	return routes, model, err
}

type openCodeLimit struct {
	Context int `json:"context"`
	Output  int `json:"output"`
}

type OpenCodeRoute struct {
	Settings
	Provider string
	V2       bool
	// CustomKey indicates an explicit credential from the user's configuration.
	CustomKey bool
	limits    map[string]openCodeLimit
}

// OpenCodeProviderRoutes reads supported provider declarations without exposing
// credentials. Launch content takes precedence over project and global defaults.
func OpenCodeProviderRoutes(cwd, launch string) (map[string]OpenCodeRoute, string, error) {
	path, err := OpenCodeConfigPath()
	if err != nil {
		return nil, "", err
	}
	paths := []string{path, path + "c"}
	if directory := os.Getenv("OPENCODE_CONFIG_DIR"); directory != "" {
		paths = append(paths, filepath.Join(directory, "opencode.json"), filepath.Join(directory, "opencode.jsonc"))
	}
	if override := os.Getenv("OPENCODE_CONFIG"); override != "" {
		paths = append(paths, override)
	}
	if cwd != "" && os.Getenv("OPENCODE_DISABLE_PROJECT_CONFIG") != "true" {
		paths = append(paths, filepath.Join(cwd, "opencode.json"), filepath.Join(cwd, "opencode.jsonc"))
	}
	type configProvider struct {
		API      json.RawMessage            `json:"api"`
		Options  map[string]json.RawMessage `json:"options"`
		Settings map[string]json.RawMessage `json:"settings"`
		Models   json.RawMessage            `json:"models"`
	}
	routes := map[string]OpenCodeRoute{}
	defaultModel := ""
	read := func(raw []byte) {
		var cfg struct {
			Model json.RawMessage           `json:"model"`
			V1    map[string]configProvider `json:"provider"`
			V2    map[string]configProvider `json:"providers"`
		}
		if UnmarshalOpenCodeConfig(raw, &cfg) != nil {
			return
		}
		var model string
		if json.Unmarshal(cfg.Model, &model) != nil {
			var ref struct {
				Provider string `json:"providerID"`
				Model    string `json:"model"`
			}
			if json.Unmarshal(cfg.Model, &ref) == nil && ref.Provider != "" && ref.Model != "" {
				model = ref.Provider + "/" + ref.Model
			}
		}
		if model != "" {
			defaultModel = model
		}
		for _, v2 := range []bool{false, true} {
			providers := cfg.V1
			if v2 {
				providers = cfg.V2
			}
			for name, provider := range providers {
				route := routes[name]
				route.Provider = name
				route.V2 = route.V2 || v2
				settings := provider.Options
				if v2 {
					settings = provider.Settings
				}
				base := settings["baseURL"]
				if base == nil && !v2 {
					base = provider.API
				}
				if base != nil {
					var endpoint string
					_ = json.Unmarshal(base, &endpoint)
					route.Endpoint = NormalizeEndpoint(endpoint)
				}
				if raw, ok := settings["apiKey"]; ok {
					var ref string
					_ = json.Unmarshal(raw, &ref)
					route.CustomKey = ref != "" && ref != "{env:"+OpenCodeAPIKeyEnv(name)+"}" && ref != "{env:OPENAI_API_KEY}"
				}
				var models map[string]json.RawMessage
				_ = json.Unmarshal(provider.Models, &models)
				if len(models) > 0 && route.limits == nil {
					route.limits = make(map[string]openCodeLimit)
				}
				for name, raw := range models {
					var model struct{ Limit openCodeLimit }
					if json.Unmarshal(raw, &model) != nil {
						continue
					}
					limit := route.limits[name]
					if model.Limit.Context > 0 {
						limit.Context = model.Limit.Context
					}
					if model.Limit.Output > 0 {
						limit.Output = model.Limit.Output
					}
					route.limits[name] = limit
				}
				routes[name] = route
			}
		}
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		read(raw)
	}
	if launch != "" {
		read([]byte(launch))
	}
	for name, route := range routes {
		if route.Endpoint == "" || strings.ContainsAny(route.Endpoint, "{}") {
			delete(routes, name)
		}
	}
	return routes, defaultModel, nil
}

func UnmarshalOpenCodeConfig(raw []byte, target any) error {
	if !json.Valid(raw) {
		raw = openCodeJSONC(raw)
	}
	return json.Unmarshal(raw, target)
}

// openCodeJSONC strips comments and trailing commas outside strings. The
// standard decoder still validates the resulting syntax.
func openCodeJSONC(raw []byte) []byte {
	out := make([]byte, 0, len(raw))
	quoted := false
	comma := -1
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if quoted {
			out = append(out, ch)
			if ch == '\\' && i+1 < len(raw) {
				i++
				out = append(out, raw[i])
			} else if ch == '"' {
				quoted = false
			}
			continue
		}
		if ch == '/' && i+1 < len(raw) {
			switch raw[i+1] {
			case '/':
				for i+1 < len(raw) && raw[i+1] != '\n' && raw[i+1] != '\r' {
					i++
				}
				continue
			case '*':
				end := bytes.Index(raw[i+2:], []byte("*/"))
				if end < 0 {
					return raw
				}
				i += end + 3
				out = append(out, ' ')
				continue
			}
		}
		switch ch {
		case ' ', '\r', '\n', '\t':
		case ',':
			comma = len(out)
		case '}', ']':
			if comma >= 0 {
				out[comma] = ' '
			}
			comma = -1
		default:
			comma = -1
			quoted = ch == '"'
		}
		out = append(out, ch)
	}
	return out
}

func ConfiguredOpenCodeRoute(model, cwd string) (*OpenCodeRoute, error) {
	return SelectedOpenCodeRoute(model, cwd, os.Getenv("OPENCODE_CONFIG_CONTENT"))
}

func SelectedOpenCodeRoute(model, cwd, launch string) (*OpenCodeRoute, error) {
	routes, defaultModel, err := OpenCodeProviderRoutes(cwd, launch)
	if err != nil {
		return nil, err
	}
	if model = strings.TrimSpace(model); model == "" {
		model = defaultModel
	}
	provider, id, qualified := strings.Cut(model, "/")
	if !qualified {
		return nil, nil
	}
	route, ok := routes[provider]
	if !ok {
		return nil, nil
	}
	id, _, _ = strings.Cut(id, "#")
	limit := route.limits[id]
	route.Model = id
	route.ContextTokens, route.OutputTokens = limit.Context, limit.Output
	return &route, nil
}
