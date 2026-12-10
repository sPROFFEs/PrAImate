package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/sPROFFEs/PrAImate/internal/core"
)

func printDiagnostic(ctx context.Context, c *core.Core, o options, asJSON bool) error {
	requested := &core.ChatLocalEndpoint{Endpoint: o.endpoint, Model: o.model, ContextTokens: o.contextTokens}
	if o.chat != "" {
		chat, err := c.GetChat(ctx, o.chat)
		if err != nil {
			return err
		}
		if chat.Settings.Local != nil {
			*requested = *chat.Settings.Local
		}
		o.model = chat.Settings.Model
	}
	result := c.DiagnoseNative(ctx, requested, o.model)
	if asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
			return err
		}
	} else {
		out := safeTerminalWriter{os.Stdout}
		fmt.Fprintf(out, "Endpoint  %s\nModel     %s\nCatalogue %s\n", result.Origin, result.Model, result.Catalogue)
		fmt.Fprintf(out, "API key   configured=%t\nContext   %s", result.KeyConfigured, result.ContextSource)
		if result.ContextTokens > 0 {
			fmt.Fprintf(out, " · %d tokens", result.ContextTokens)
		}
		fmt.Fprintln(out)
		if result.OK && result.Model != "" && !result.ModelListed {
			fmt.Fprintln(out, "The selected model was not listed by the endpoint.")
		}
	}
	if !result.OK {
		return fmt.Errorf("local model diagnostic: %s", result.Catalogue)
	}
	return nil
}
