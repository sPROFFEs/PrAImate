package core

// Local HTTPS providers use the same issuer recovery and explicit trust as
// discovery and praimate-cli, regardless of the child runtime's TLS library.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	pathpkg "path"
	"strings"
	"sync"
	"time"

	"github.com/sPROFFEs/PrAImate/internal/hosttls"
	"github.com/sPROFFEs/PrAImate/internal/launcher"
	"github.com/sPROFFEs/PrAImate/internal/ollama"
)

const cliTLSHeader = "X-Praimate-Host-TLS"

type cliHostTLSBridge struct {
	core            *Core
	server          *http.Server
	endpoint, token string
	mu              sync.RWMutex
	routes          map[string]cliTLSRoute
}

type cliTLSRoute struct {
	origin                string
	requiresTrust         bool
	basePath              string
	bearer                string
	upstreamAuthorization string
}

func (c *Core) localTLSBridge() (*cliHostTLSBridge, error) {
	c.cliTLSMu.Lock()
	defer c.cliTLSMu.Unlock()
	if c.cliTLSClosed {
		return nil, errors.New("local TLS transport is closed")
	}
	if c.cliTLSBridge != nil {
		return c.cliTLSBridge, nil
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	b := &cliHostTLSBridge{core: c, endpoint: "http://" + listener.Addr().String(), token: hex.EncodeToString(secret[:]), routes: map[string]cliTLSRoute{}}
	b.server = &http.Server{Handler: b, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 64 << 10}
	c.cliTLSBridge = b
	go func() { _ = b.server.Serve(listener) }()
	return b, nil
}

func (c *Core) closeCLIHostTLS() error {
	c.cliTLSMu.Lock()
	c.cliTLSClosed = true
	b := c.cliTLSBridge
	c.cliTLSBridge = nil
	c.cliTLSMu.Unlock()
	if b != nil {
		return b.server.Close()
	}
	return nil
}

func (b *cliHostTLSBridge) route(endpoint string, requiresTrust bool) string {
	origin, _ := hosttls.Origin(endpoint)
	// Keep existing sessions tied to the consent policy they launched with.
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s/%t", origin, requiresTrust))))
	return b.registerRoute(id, endpoint, cliTLSRoute{origin: origin, requiresTrust: requiresTrust})
}

// OpenClaude can use an ordinary OpenAI bearer credential for the bridge.
// The credential is scoped to this route and is never sent upstream.
func (b *cliHostTLSBridge) bearerRoute(endpoint, key string, requiresTrust bool) (base, credential string) {
	origin, _ := hosttls.Origin(endpoint)
	u, _ := url.Parse(endpoint)
	mac := hmac.New(sha256.New, []byte(b.token))
	_, _ = fmt.Fprintf(mac, "%q/%q/%t", endpoint, key, requiresTrust)
	digest := mac.Sum(nil)
	id, credential := hex.EncodeToString(digest[:16]), hex.EncodeToString(digest[16:])
	base = b.registerRoute(id, endpoint, cliTLSRoute{
		origin: origin, requiresTrust: requiresTrust, basePath: u.Path,
		bearer: "Bearer " + credential, upstreamAuthorization: "Bearer " + key,
	})
	return base, credential
}

func (b *cliHostTLSBridge) registerRoute(id, endpoint string, route cliTLSRoute) string {
	b.mu.Lock()
	b.routes[id] = route
	b.mu.Unlock()
	u, _ := url.Parse(endpoint) // Origin already validated this HTTPS URL.
	u.Scheme, u.Host = "http", strings.TrimPrefix(b.endpoint, "http://")
	u.Path = "/" + id + u.Path
	if u.RawPath != "" {
		u.RawPath = "/" + id + u.RawPath
	}
	u.Fragment = ""
	return u.String()
}

func (c *Core) prepareOpenClaudeHostTLS(ctx context.Context, cfg *EffectiveExecutionConfig, settings ollama.Settings) error {
	endpoint := ollama.OpenAIEndpoint(settings.Endpoint)
	if _, err := hosttls.Origin(endpoint); err != nil {
		return nil // Only HTTPS endpoints need the bridge.
	}
	material, err := c.LocalHostTLSCertificate(ctx, endpoint)
	if err != nil {
		return err
	}
	if material != "" {
		if _, _, err := hosttls.ParseTrust(endpoint, material); err != nil {
			return err
		}
	}
	bridge, err := c.localTLSBridge()
	if err != nil {
		return err
	}
	key := ollama.OpenAIEnv(settings)["OPENAI_API_KEY"]
	settings.Endpoint, settings.APIKey = bridge.bearerRoute(endpoint, key, material != "")
	cfg.Env = mergeStringMaps(cfg.Env, ollama.OpenClaudeEnv(settings))
	// Inherited custom OpenAI credentials must not override the loopback token.
	cfg.Env["OPENAI_API_KEYS"] = ""
	cfg.Env["OPENAI_AUTH_HEADER_NAME"] = ""
	cfg.Env["OPENAI_AUTH_HEADER_VALUE"] = ""
	excludeLocalTLSBridgeFromProxy(cfg.Env)
	return nil
}

func (c *Core) prepareOpenClaudeProfileTLS(ctx context.Context, cfg *EffectiveExecutionConfig, profile launcher.OpenClaudeProfileInfo) error {
	if profile.Model == "" {
		return nil
	}
	if _, err := hosttls.Origin(profile.BaseURL); err != nil {
		return nil
	}
	key, managed, err := c.localEndpointCredentialForRoute(ctx, profile.BaseURL)
	if err != nil || !managed {
		return err
	}
	return c.prepareOpenClaudeHostTLS(ctx, cfg, ollama.Settings{
		Endpoint: profile.BaseURL, Model: profile.Model, APIKey: key,
		ContextTokens: profile.ContextTokens, OutputTokens: profile.OutputTokens,
	})
}

func (b *cliHostTLSBridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, path, _ := strings.Cut(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/")
	b.mu.RLock()
	route := b.routes[id]
	b.mu.RUnlock()
	provided, expected := r.Header.Get(cliTLSHeader), b.token
	if route.bearer != "" {
		provided, expected = r.Header.Get("Authorization"), route.bearer
	}
	if r.Header.Get("Origin") != "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
		http.Error(w, "unauthorized local TLS request", http.StatusUnauthorized)
		return
	}
	origin := route.origin
	if origin == "" {
		http.NotFound(w, r)
		return
	}
	// Re-read consent for every request: removing trust also stops existing CLIs.
	material, err := b.core.LocalHostTLSCertificate(r.Context(), origin)
	if err != nil || (route.requiresTrust && material == "") {
		if route.bearer != "" {
			writeOpenClaudeTLSFailure(w, "Local LLM certificate trust is unavailable or was revoked. Review this host in Local LLM settings.")
			return
		}
		http.Error(w, "Local LLM certificate trust is unavailable or was revoked; review Local LLM settings", http.StatusForbidden)
		return
	}
	client, err := hosttls.Client(origin, material, 0)
	if err != nil {
		if route.bearer != "" {
			writeOpenClaudeTLSFailure(w, "Local LLM certificate trust is invalid or expired. Review this host in Local LLM settings.")
			return
		}
		http.Error(w, "Local LLM certificate trust is invalid or expired; review Local LLM settings", http.StatusBadGateway)
		return
	}
	defer client.CloseIdleConnections()
	target, _ := url.Parse(origin)
	decodedPath, err := url.PathUnescape("/" + path)
	if err != nil {
		http.Error(w, "invalid local provider path", http.StatusBadRequest)
		return
	}
	if route.bearer != "" && (strings.Contains(decodedPath, "\\") ||
		pathpkg.Clean(decodedPath) != strings.TrimSuffix(decodedPath, "/") ||
		(decodedPath != route.basePath && !strings.HasPrefix(decodedPath, route.basePath+"/"))) {
		http.NotFound(w, r)
		return
	}
	proxy := &httputil.ReverseProxy{
		Transport: client.Transport, FlushInterval: -1,
		Rewrite: func(req *httputil.ProxyRequest) {
			req.Out.URL.Scheme, req.Out.URL.Host = target.Scheme, target.Host
			req.Out.URL.Path, req.Out.URL.RawPath = decodedPath, "/"+path
			req.Out.Host = target.Host
			req.Out.Header.Del(cliTLSHeader)
			if route.bearer != "" {
				req.Out.Header.Set("Authorization", route.upstreamAuthorization)
			}
		},
		ModifyResponse: func(res *http.Response) error {
			if res.StatusCode >= 300 && res.StatusCode < 400 && res.Header.Get("Location") != "" {
				return errors.New("local LLM redirects are blocked; configure and trust the final endpoint")
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			var verificationError *tls.CertificateVerificationError
			if route.bearer != "" && errors.As(err, &verificationError) {
				writeOpenClaudeTLSFailure(w, "Local LLM certificate verification failed. Review this host in Local LLM settings: "+verificationError.Err.Error())
				return
			}
			http.Error(w, "Local LLM TLS connection failed: "+err.Error(), http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}

// OpenClaude normalizes 401/403 as key errors and retries 5xx responses.
func writeOpenClaudeTLSFailure(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{
		"message": message,
		"type":    "invalid_request_error",
	}})
}

func openCodeConfigObject(parent map[string]any, key string) (map[string]any, error) {
	if parent[key] == nil {
		return map[string]any{}, nil
	}
	object, ok := parent[key].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("OpenCode launch configuration %q must be an object", key)
	}
	return object, nil
}

func (c *Core) prepareCLIHostTLSRoutes(ctx context.Context, cfg *EffectiveExecutionConfig, trusted map[string]string, local map[string]bool) error {
	config, err := openCodeLaunchConfig(cfg)
	if err != nil {
		return err
	}
	routes, _, err := ollama.OpenCodeProviderRoutes(cfg.Cwd, openCodeLaunchContent(cfg))
	if err != nil {
		return err
	}
	if cfg.Local != nil {
		route := routes["praimate-local"]
		route.Provider = "praimate-local"
		route.Endpoint = ollama.OpenAIEndpoint(cfg.Local.Endpoint)
		routes[route.Provider] = route
	}
	changed := false
	for name, route := range routes {
		origin, err := hosttls.Origin(route.Endpoint)
		if err != nil {
			continue
		}
		material := trusted[origin]
		if material == "" {
			material, err = c.LocalHostTLSCertificate(ctx, origin)
			if err != nil {
				return err
			}
			if material == "" && !local[origin] {
				continue
			}
			if material != "" {
				if _, _, err := hosttls.ParseTrust(origin, material); err != nil {
					selected, _, _ := strings.Cut(cfg.Model, "/")
					if name == selected || (cfg.Local != nil && name == "praimate-local") {
						return err
					}
					continue
				}
			}
		}
		provider, settings, err := openCodeLaunchProvider(config, route)
		if err != nil {
			return err
		}
		headerParent := settings
		if route.V2 {
			headerParent = provider
		}
		headers, err := openCodeConfigChild(headerParent, "headers")
		if err != nil {
			return err
		}
		bridge, err := c.localTLSBridge()
		if err != nil {
			return err
		}
		headers[cliTLSHeader] = bridge.token
		settings["baseURL"] = bridge.route(route.Endpoint, material != "")
		changed = true
	}
	if changed {
		if err := saveOpenCodeLaunchConfig(cfg, config); err != nil {
			return err
		}
		excludeLocalTLSBridgeFromProxy(cfg.Env)
	}
	return nil
}

// Keep authenticated loopback traffic local while preserving proxy exclusions.
func excludeLocalTLSBridgeFromProxy(env map[string]string) {
	for _, key := range []string{"NO_PROXY", "no_proxy"} {
		value, exists := env[key]
		if !exists {
			value = os.Getenv(key)
		}
		excluded := false
		for _, host := range strings.Split(value, ",") {
			if host = strings.TrimSpace(host); host == "127.0.0.1" || host == "*" {
				excluded = true
			}
		}
		if !excluded {
			if strings.TrimSpace(value) != "" {
				value += ","
			}
			value += "127.0.0.1"
		}
		env[key] = value
	}
}
