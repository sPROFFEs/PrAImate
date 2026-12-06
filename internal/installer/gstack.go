package installer

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
)

var gstackVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$`)

func legacyManagedGstack(prefix string) bool {
	return fileExists(filepath.Join(prefix, "repo", "setup")) &&
		(fileExists(filepath.Join(prefix, "bin", "gstack")) || fileExists(filepath.Join(prefix, "bin", "gstack.cmd")))
}

func configureGstack(ctx context.Context, generation string, update bool, output io.Writer) error {
	for _, tool := range []string{"bash", "bun"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("gstack setup requires %s on PATH", tool)
		}
	}
	args := []string{"./setup", "--host", "auto", "--no-team", "--no-browser", "--no-harness-auto"}
	if update {
		args = append(args, "--global")
	}
	env := []string{"GSTACK_SKIP_COREUTILS=1", "GSTACK_INSTALL_BUN=0"}
	source := filepath.Join(generation, "gstack")
	if err := runToolCommand(ctx, output, output, source, env, "bash", args...); err != nil {
		return err
	}
	if _, err := exec.LookPath("opencode"); err != nil {
		_, pathErr := exec.LookPath("praimate-code")
		if pathErr == nil || ActivePraimateCodePackage() != "" || BundledPraimateCodePackage() != "" {
			// The rebranded CLI reads OpenCode's skills but has its own binary name.
			args[2] = "opencode"
			return runToolCommand(ctx, output, output, source, env, "bash", args...)
		}
	}
	return nil
}
