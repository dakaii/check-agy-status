package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type ProcessEntry struct {
	PID     int    `json:"pid"`
	Elapsed string `json:"elapsed"`
	Command string `json:"command"`
	Kind    string `json:"kind,omitempty"`
}

type StatusReport struct {
	AgyDaemons    []ProcessEntry `json:"agy_daemons"`
	AgySessions   []ProcessEntry `json:"agy_sessions"`
	CursorWorkers []ProcessEntry `json:"cursor_workers"`
	Caffeinates   []ProcessEntry `json:"caffeinates"`
}

func newEmptyReport() StatusReport {
	return StatusReport{
		AgyDaemons:    []ProcessEntry{},
		AgySessions:   []ProcessEntry{},
		CursorWorkers: []ProcessEntry{},
		Caffeinates:   []ProcessEntry{},
	}
}

func (r StatusReport) HasAny() bool {
	return len(r.AgyDaemons) > 0 ||
		len(r.AgySessions) > 0 ||
		len(r.CursorWorkers) > 0 ||
		len(r.Caffeinates) > 0
}

func main() {
	noColor := flag.Bool("no-color", false, "Disable ANSI color output")
	asJSON := flag.Bool("json", false, "Print report as JSON")
	quiet := flag.Bool("quiet", false, "Exit 0 with no output (use --fail-if-active for scripts)")
	failIfActive := flag.Bool("fail-if-active", false, "Exit 1 when active processes are found")
	flag.Parse()

	report := newEmptyReport()
	if out, err := exec.Command("ps", "-axo", "pid=,etime=,args=").Output(); err == nil && len(out) > 0 {
		report = ParseProcessList(string(out), os.Getpid())
	}

	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else if !*quiet && report.HasAny() {
		useColor := !*noColor && os.Getenv("NO_COLOR") == "" && isStdoutTerminal()
		RenderReport(os.Stdout, report, useColor)
	}

	if *failIfActive && report.HasAny() {
		os.Exit(1)
	}
}

func isStdoutTerminal() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func ParseProcessList(psOutput string, selfPID int) StatusReport {
	report := newEmptyReport()

	for _, rawLine := range strings.Split(psOutput, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}

		pidStr, rest, ok := cutField(line)
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(pidStr)
		if err != nil || pid == selfPID {
			continue
		}

		etime, args, ok := cutField(rest)
		if !ok {
			continue
		}
		args = strings.TrimSpace(args)
		if args == "" || isHelperBinary(args) {
			continue
		}

		exe, exeArgs := splitExecutableAndArgs(args)
		base := filepath.Base(exe)

		if base == "caffeinate" {
			report.Caffeinates = append(report.Caffeinates, ProcessEntry{
				PID:     pid,
				Elapsed: etime,
				Command: args,
				Kind:    classifyCaffeinate(exeArgs),
			})
			continue
		}

		if displayCmd, ok := parseCursorWorker(base, exeArgs); ok {
			report.CursorWorkers = append(report.CursorWorkers, ProcessEntry{
				PID:     pid,
				Elapsed: etime,
				Command: displayCmd,
			})
			continue
		}

		if strings.Contains(exe, ".app/Contents/") {
			continue
		}

		if !isAgyCLI(exe, base) {
			continue
		}

		if hasSubcommand(exeArgs, "remote-control", "serve") {
			report.AgyDaemons = append(report.AgyDaemons, ProcessEntry{
				PID:     pid,
				Elapsed: etime,
				Command: "agy remote-control daemon",
			})
			continue
		}

		if isShortLivedAgyQuery(exeArgs) {
			continue
		}

		report.AgySessions = append(report.AgySessions, ProcessEntry{
			PID:     pid,
			Elapsed: etime,
			Command: shortenCommand(base, exeArgs),
			Kind:    classifyAgySession(exeArgs),
		})
	}

	return report
}

func isHelperBinary(args string) bool {
	exe, _ := splitExecutableAndArgs(args)
	base := filepath.Base(exe)
	return base == "check-agy-status" || base == "agy-remote-help" || base == "cursor-worker-help"
}

func classifyCaffeinate(exeArgs string) string {
	fields := strings.Fields(exeArgs)
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if f == "-t" || f == "-w" {
			i++
			continue
		}
		if strings.HasPrefix(f, "-") {
			continue
		}
		return "wrapping " + filepath.Base(f)
	}
	return "standalone"
}

func classifyAgySession(exeArgs string) string {
	fields := strings.Fields(exeArgs)
	if firstPositional(fields) == "acp" {
		return "acp server"
	}
	if firstPositional(fields) == "mic-serve" {
		return "mic-serve"
	}
	if hasFlag(fields, "--remote-control") {
		return "--remote-control session"
	}
	if hasFlag(fields, "--remote-agent") {
		return "--remote-agent (cloud) TUI"
	}
	if hasFlag(fields, "-p") || hasFlag(fields, "--print") || hasFlag(fields, "--prompt") {
		return "print mode"
	}
	return "local session"
}

func firstPositional(fields []string) string {
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if !strings.HasPrefix(f, "-") {
			return f
		}
		if strings.Contains(f, "=") {
			continue
		}
		switch f {
		case "--add-dir", "--agent", "--conversation", "-r", "--resume", "--effort",
			"--input-format", "--json-schema", "--log-file", "--mode", "--model",
			"--output-format", "-p", "--print", "--print-timeout", "--project",
			"--prompt", "-i", "--prompt-interactive", "--settings":
			i++
		}
	}
	return ""
}

func hasFlag(fields []string, target string) bool {
	prefix := target + "="
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if f == "--" {
			return false
		}
		if f == target || strings.HasPrefix(f, prefix) {
			return true
		}
		if !strings.HasPrefix(f, "-") {
			return false
		}
		if strings.Contains(f, "=") {
			continue
		}
		switch f {
		case "--add-dir", "--agent", "--conversation", "-r", "--resume", "--effort",
			"--input-format", "--json-schema", "--log-file", "--mode", "--model",
			"--output-format", "-p", "--print", "--print-timeout", "--project",
			"--prompt", "-i", "--prompt-interactive", "--settings":
			i++
		}
	}
	return false
}

func cutField(s string) (field, rest string, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", "", false
	}
	idx := strings.IndexAny(s, " \t")
	if idx == -1 {
		return s, "", true
	}
	return s[:idx], strings.TrimSpace(s[idx+1:]), true
}

func splitExecutableAndArgs(cmd string) (exe, rest string) {
	idx := strings.IndexAny(cmd, " \t")
	if idx == -1 {
		return cmd, ""
	}
	return cmd[:idx], strings.TrimSpace(cmd[idx+1:])
}

func shortenCommand(base, rest string) string {
	if rest == "" {
		return base
	}
	return base + " " + rest
}

// parseCursorWorker detects running Cursor/Grok self-hosted workers, including
// Homebrew's bash wrapper which execs node with argv[0]=cursor-agent and
// prepends node flags + .../index.js before "worker".
func parseCursorWorker(base, exeArgs string) (string, bool) {
	fields := strings.Fields(exeArgs)
	if len(fields) == 0 {
		return "", false
	}

	idx := 0
	displayBin := base
	switch base {
	case "cursor-agent", "agent":
		idx = skipWrapperAndGlobalArgs(fields)
	case "node":
		scriptIdx := findCursorIndexJS(fields)
		if scriptIdx == -1 {
			return "", false
		}
		displayBin = "cursor-agent"
		idx = skipCursorGlobalFlags(fields, scriptIdx+1)
	default:
		return "", false
	}

	if idx >= len(fields) || fields[idx] != "worker" {
		return "", false
	}

	workerArgs := fields[idx+1:]
	hasAction := false
	for _, f := range workerArgs {
		switch f {
		case "--help", "-h", "help", "debug":
			return "", false
		case "start", "controller":
			hasAction = true
		}
	}
	if !hasAction {
		return "", false
	}

	return displayBin + " " + strings.Join(fields[idx:], " "), true
}

func skipWrapperAndGlobalArgs(fields []string) int {
	if scriptIdx := findCursorIndexJS(fields); scriptIdx != -1 {
		return skipCursorGlobalFlags(fields, scriptIdx+1)
	}
	return skipCursorGlobalFlags(fields, 0)
}

func findCursorIndexJS(fields []string) int {
	for i, f := range fields {
		if strings.HasPrefix(f, "-") {
			continue
		}
		if strings.HasSuffix(f, "/index.js") && (strings.Contains(f, "cursor-cli") || strings.Contains(f, "cursor-agent")) {
			return i
		}
		break
	}
	return -1
}

func skipCursorGlobalFlags(fields []string, start int) int {
	i := start
	for i < len(fields) {
		f := fields[i]
		if !strings.HasPrefix(f, "-") {
			break
		}
		if strings.Contains(f, "=") {
			i++
			continue
		}
		switch f {
		case "--api-key", "-H", "--header", "-e", "--endpoint", "--workspace", "--add-dir", "--plugin-dir", "--model", "--mode", "--sandbox", "--output-format":
			i += 2
		default:
			i++
		}
	}
	return i
}

func isAgyCLI(exe, base string) bool {
	if base == "agy" {
		return true
	}
	if base == "antigravity" {
		return strings.Contains(exe, "antigravity-cli") ||
			exe == "antigravity" ||
			strings.HasPrefix(exe, "/opt/homebrew/") ||
			strings.HasPrefix(exe, "/usr/local/") ||
			strings.Contains(exe, "/.local/bin/")
	}
	return false
}

func hasSubcommand(exeArgs, sub1, sub2 string) bool {
	fields := strings.Fields(exeArgs)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == sub1 && fields[i+1] == sub2 {
			return true
		}
	}
	return false
}

func isShortLivedAgyQuery(exeArgs string) bool {
	fields := strings.Fields(exeArgs)
	if hasFlag(fields, "--help") || hasFlag(fields, "-h") || hasFlag(fields, "--version") || hasFlag(fields, "-v") {
		return true
	}
	sub := firstPositional(fields)
	switch sub {
	case "usage", "models", "help", "version", "changelog", "agent", "agents",
		"conversations", "plugin", "plugins", "mcp", "login", "logout", "update", "install":
		return true
	case "remote-control":
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "remote-control" {
				next := fields[i+1]
				return next == "start" || next == "status" || next == "stop" || next == "--help" || next == "-h"
			}
		}
		return true
	}
	return false
}

func joinPIDs(entries []ProcessEntry) string {
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		parts = append(parts, strconv.Itoa(e.PID))
	}
	return strings.Join(parts, " ")
}

func RenderReport(w io.Writer, report StatusReport, color bool) {
	if !report.HasAny() {
		return
	}

	var yellow, cyan, dim, reset string
	if color {
		yellow = "\033[1;33m"
		cyan = "\033[0;36m"
		dim = "\033[2m"
		reset = "\033[0m"
	}

	fmt.Fprintf(w, "%s⚠️  Active agent / sleep-prevention processes detected:%s\n", yellow, reset)

	if len(report.AgyDaemons) > 0 {
		for _, e := range report.AgyDaemons {
			fmt.Fprintf(w, "  • PID %d (up %s): %s\n", e.PID, e.Elapsed, e.Command)
		}
		fmt.Fprintf(w, "    %s→ Stop & unregister daemon:%s %sagy remote-control stop%s\n", dim, reset, cyan, reset)
	}

	if len(report.AgySessions) > 0 {
		for _, e := range report.AgySessions {
			fmt.Fprintf(w, "  • PID %d (up %s) [%s]: %s\n", e.PID, e.Elapsed, e.Kind, e.Command)
		}
		fmt.Fprintf(w, "    %s→ Close with /exit in its terminal, or kill:%s %skill %s%s\n", dim, reset, cyan, joinPIDs(report.AgySessions), reset)
	}

	if len(report.CursorWorkers) > 0 {
		for _, e := range report.CursorWorkers {
			fmt.Fprintf(w, "  • PID %d (up %s) [cursor-agent worker]: %s\n", e.PID, e.Elapsed, e.Command)
		}
		fmt.Fprintf(w, "    %s→ Stop worker (Ctrl+C in its tab, or kill):%s %skill %s%s\n", dim, reset, cyan, joinPIDs(report.CursorWorkers), reset)
	}

	if len(report.Caffeinates) > 0 {
		for _, e := range report.Caffeinates {
			if e.Kind != "" {
				fmt.Fprintf(w, "  • PID %d (up %s) [%s]: %s\n", e.PID, e.Elapsed, e.Kind, e.Command)
			} else {
				fmt.Fprintf(w, "  • PID %d (up %s): %s\n", e.PID, e.Elapsed, e.Command)
			}
		}
		fmt.Fprintf(w, "    %s→ Let Mac sleep normally again (Ctrl+C in tab, or):%s %skill %s%s\n", dim, reset, cyan, joinPIDs(report.Caffeinates), reset)
	}
}
