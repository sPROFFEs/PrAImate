package core

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

// InteractiveCLICommand is shared by Desktop and Studio's native terminals.
// These are interactive CLI arguments, not the headless chat adapter protocol.
// No tool-permission, persona, skills or MCP settings are implied by this helper.
func InteractiveCLICommand(cli, model string) (string, []string, error) {
	flag := "--model"
	switch cli {
	case "claude", "openclaude", "opencode", "praimate-code", "praimate-cli", "copilot", "antigravity":
	case "codex":
		flag = "-m"
	case "":
		return "", nil, fmt.Errorf("no CLI selected for the terminal")
	default:
		return "", nil, fmt.Errorf("unknown CLI %q", cli)
	}
	if strings.ContainsAny(model, "\x00\r\n") || strings.HasPrefix(model, "-") {
		return "", nil, fmt.Errorf("model must be a model identifier, not a flag or multiline command")
	}
	args := []string{}
	if model != "" {
		args = append(args, flag, model)
	}
	binary := cli
	if cli == "antigravity" {
		binary = "agy"
	}
	return binary, args, nil
}

var openCodeMiniCommand = regexp.MustCompile(`(?m)^[ \t]+mini[ \t]+\S`)

type openCodeHelpEntry struct {
	modified, expires time.Time
	size              int64
	text              string
}

var openCodeHelpCache = struct {
	sync.Mutex
	entries map[string]openCodeHelpEntry
}{entries: make(map[string]openCodeHelpEntry)}

func openCodeProcessCommand(ctx context.Context, binary string, args []string) (*exec.Cmd, error) {
	command, process, err := OpenCodeInteractiveProcess(binary, args)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.SysProcAttr = process
	hideConsole(cmd)
	return cmd, nil
}

func openCodeHelp(ctx context.Context, binary, cwd string) string {
	info, err := os.Stat(binary)
	if err != nil {
		return ""
	}
	openCodeHelpCache.Lock()
	entry := openCodeHelpCache.entries[binary]
	openCodeHelpCache.Unlock()
	if entry.size == info.Size() && entry.modified.Equal(info.ModTime()) && time.Now().Before(entry.expires) {
		return entry.text
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd, err := openCodeProcessCommand(ctx, binary, []string{"--help"})
	if err != nil {
		return ""
	}
	cmd.WaitDelay = 500 * time.Millisecond
	cmd.Dir = cwd
	help, err := cmd.Output()
	if err != nil || len(help) > 256<<10 {
		return ""
	}
	entry = openCodeHelpEntry{info.ModTime(), time.Now().Add(time.Minute), info.Size(), string(help)}
	openCodeHelpCache.Lock()
	if len(openCodeHelpCache.entries) >= 32 {
		clear(openCodeHelpCache.entries)
	}
	openCodeHelpCache.entries[binary] = entry
	openCodeHelpCache.Unlock()
	return entry.text
}

func openCodeHelpFlag(help, flag string) bool {
	for _, line := range strings.Split(help, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && strings.TrimSuffix(fields[0], ",") == flag {
			return true
		}
	}
	return false
}

// OpenCode 2.x accepts --model in run and mini. Its full TUI entry point
// removed that flag. Inspect the resolved executable, which may be an older
// bundled PrAImate Code or a user-managed OpenCode, before launching it.
func OpenCodeInteractiveArgs(ctx context.Context, binary, cwd string, args []string) []string {
	help := openCodeHelp(ctx, binary, cwd)
	if !openCodeMiniCommand.MatchString(help) {
		return args
	}
	modelFlag, standaloneFlag := openCodeHelpFlag(help, "--model"), openCodeHelpFlag(help, "--standalone")
	var prefix []string
	var selectedModel bool
	for _, arg := range args {
		option, _, _ := strings.Cut(arg, "=")
		switch option {
		case "--model", "-m":
			selectedModel = true
		case "--standalone", "--server":
			standaloneFlag = false
		}
	}
	if selectedModel && !modelFlag {
		prefix = append(prefix, "mini")
	}
	if standaloneFlag {
		prefix = append(prefix, "--standalone")
	}
	return append(prefix, args...)
}

// ResolveInteractiveCLIBinary locates the same executable as the production
// adapter, including managed PrAImate Code installations outside PATH. Unlike
// a headless --version probe this also accepts Windows npm/pnpm batch shims;
// the terminal frontend is responsible for their platform-specific execution.
func ResolveInteractiveCLIBinary(cli string) (string, error) {
	if _, _, err := InteractiveCLICommand(cli, ""); err != nil {
		return "", err
	}
	adapter, _ := GetCLIAdapter(cli)
	switch adapter := adapter.(type) {
	case *ClaudeAdapter:
		return adapter.resolve()
	case *execAdapter:
		return adapter.resolveBin()
	case *additionalCLIAdapter:
		return adapter.resolveBin()
	}
	if cli == "praimate-code" {
		return NewPraimateCodeAdapter().resolveBin()
	}
	if cli == "praimate-cli" {
		return resolvePraimateCLIBinary(nativeExecutableDir(), praimateManagedBinDir())
	}
	if cli == "antigravity" {
		return NewAntigravityAdapter().resolveBin()
	}
	return exec.LookPath(cli)
}

// The CLI shipped next to Desktop must win over a separately installed copy:
// Studio and Desktop share the core version packaged with that Desktop build.
func resolvePraimateCLIBinary(executableDir, managedDir string) (string, error) {
	return (&execAdapter{bin: "praimate-cli", extraDirs: []string{executableDir, managedDir}}).resolveBin()
}
