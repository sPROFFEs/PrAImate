package main

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

func reviewDiff(ctx context.Context, editor *terminalEditor, cwd string, staged bool, out io.Writer) error {
	args := []string{"--no-pager", "--literal-pathspecs", "-c", "core.fsmonitor=false", "-C", cwd, "diff", "--no-ext-diff", "--no-textconv"}
	if staged {
		args = append(args, "--cached")
	}
	listing, err := exec.CommandContext(ctx, "git", append(args, "--name-only", "-z")...).Output()
	if err != nil {
		return fmt.Errorf("list changed files: %w", err)
	}
	files := strings.Split(strings.TrimSuffix(string(listing), "\x00"), "\x00")
	if len(listing) == 0 {
		fmt.Fprintln(out, "No changed files in this diff.")
		return nil
	}
	selected, err := editor.choose(ctx, "Changed files", files, -1)
	if err != nil || selected < 0 {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", append(args, "--", files[selected])...)
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}
