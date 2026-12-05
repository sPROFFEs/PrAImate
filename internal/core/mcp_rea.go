package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/sPROFFEs/PrAImate/internal/installer"
)

const managedREAMCPID = "praimate-rea"
const managedScraplingMCPID = "praimate-scrapling"

func managedMCPIdentity(id installer.ToolID) (string, string, error) {
	switch id {
	case installer.ToolREA:
		return managedREAMCPID, "REA (local artifact analysis)", nil
	case installer.ToolScrapling:
		return managedScraplingMCPID, "Scrapling (local web browser)", nil
	default:
		return "", "", fmt.Errorf("%s has no managed MCP", id)
	}
}

func (c *Core) RegisterManagedREA(ctx context.Context) error {
	node, launcher, err := installer.REAMCPCommand()
	if err != nil {
		return err
	}
	return c.registerManagedMCP(ctx, installer.ToolREA, node, []string{launcher})
}

func (c *Core) RegisterManagedScrapling(ctx context.Context) error {
	python, args, err := installer.ScraplingMCPCommand()
	if err != nil {
		return err
	}
	return c.registerManagedMCP(ctx, installer.ToolScrapling, python, args)
}

// CheckManagedMCPCandidate validates the connection before publishing a package generation.
func (c *Core) CheckManagedMCPCandidate(ctx context.Context, id installer.ToolID, dir string) error {
	command, args, err := installer.PackagedMCPCommand(id, dir)
	if err != nil {
		return err
	}
	_, err = c.probeManagedMCP(ctx, id, command, args)
	return err
}

func (c *Core) registerManagedMCP(ctx context.Context, id installer.ToolID, command string, args []string) error {
	req, err := c.probeManagedMCP(ctx, id, command, args)
	if err != nil {
		return err
	}
	_, err = c.ConnectMCP(ctx, req)
	return err
}

func (c *Core) probeManagedMCP(ctx context.Context, id installer.ToolID, command string, args []string) (ConnectMCPRequest, error) {
	mcpID, name, err := managedMCPIdentity(id)
	req := ConnectMCPRequest{
		ID: mcpID, Name: name, Transport: MCPTransportStdio,
		Command: command, Args: args,
	}
	if err != nil {
		return req, err
	}
	current, err := c.GetMCPServer(ctx, req.ID)
	switch {
	case err == nil:
		if current.Transport != req.Transport || !installer.IsManagedMCPCommand(id, current.Args) {
			return req, fmt.Errorf("MCP ID %q is already used by another server", req.ID)
		}
		req.Enabled = &current.Enabled
		req.Name, req.Env = current.Name, current.Env
	case !errors.Is(err, ErrMCPServerNotFound):
		return req, err
	}
	probe := probeMCPDefinition(ctx, MCPServer{Transport: req.Transport, Command: req.Command, Args: req.Args, Env: req.Env})
	if !probe.OK || len(probe.Tools) == 0 {
		return req, fmt.Errorf("%s MCP did not advertise tools: %s", name, probe.Error)
	}
	if id == installer.ToolScrapling {
		found := map[string]bool{}
		for _, tool := range probe.Tools {
			found[tool.Name] = true
		}
		if !found["make_request"] || !found["browser_fetch_once"] {
			return req, errors.New("Scrapling MCP is missing the reader tools")
		}
	}
	return req, nil
}
