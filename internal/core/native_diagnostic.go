package core

import (
	"context"
	"crypto/tls"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
)

// NativeDiagnostic reports only launch metadata and categorical errors. Server
// response bodies, certificate material and credentials never leave the core.
type NativeDiagnostic struct {
	OK            bool   `json:"ok"`
	Origin        string `json:"origin,omitempty"`
	Model         string `json:"model,omitempty"`
	KeyConfigured bool   `json:"keyConfigured"`
	Catalogue     string `json:"catalogue"`
	HTTPStatus    int    `json:"httpStatus,omitempty"`
	ModelListed   bool   `json:"modelListed"`
	ContextTokens int    `json:"contextTokens,omitempty"`
	ContextSource string `json:"contextSource,omitempty"`
}

func (c *Core) DiagnoseNative(ctx context.Context, requested *ChatLocalEndpoint, model string) NativeDiagnostic {
	result := NativeDiagnostic{Catalogue: "invalid_configuration"}
	route, err := c.resolveNativeConnection(ctx, requested, model, true)
	if err != nil {
		return result
	}
	u, _ := url.Parse(route.Endpoint)
	result.Origin, result.Model = u.Scheme+"://"+u.Host, route.Model
	result.KeyConfigured = route.APIKey != ""
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	models, err := (nativeProvider{route: *route}).models(ctx)
	if err != nil {
		var status *nativeHTTPError
		var certificate *tls.CertificateVerificationError
		switch {
		case errors.As(err, &status):
			result.Catalogue, result.HTTPStatus = "http_error", status.status
			if status.status == 401 || status.status == 403 {
				result.Catalogue = "authentication_failed"
			}
		case errors.Is(err, context.DeadlineExceeded):
			result.Catalogue = "timeout"
		case errors.As(err, &certificate):
			result.Catalogue = "certificate_verification_failed"
		case errors.Is(err, context.Canceled):
			result.Catalogue = "cancelled"
		default:
			result.Catalogue = "unavailable"
		}
		return result
	}
	result.OK, result.Catalogue = true, "reachable"
	result.ModelListed = slices.Contains(models, route.Model)
	if window, source := c.nativeLimits.lookup(ctx, *route); !strings.Contains(source, "server window unknown") {
		result.ContextTokens, result.ContextSource = window, source
	} else if route.ContextTokens > 0 {
		result.ContextTokens, result.ContextSource = route.ContextTokens, "configured hint"
	} else {
		result.ContextSource = "server window unknown"
	}
	return result
}
