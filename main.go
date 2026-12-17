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

	out, err := exec.Command("ps", "-axo", "pid=,etime=,args=").Output()
	if err != nil || len(out) == 0 {
		return
	}

	report := ParseProcessList(string(out), os.Getpid())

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
	var report StatusReport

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
		if args == "" || strings.Contains(args, "check-agy-status") {
			continue
		}

		exe, exeArgs := splitExecutableAndArgs(args)
		base := filepath.Base(exe)

		if base == "caffeinate" {
			report.Caffeinates = append(report.Caffeinates, ProcessEntry{
				PID:     pid,
				Elapsed: etime,
				Command: args,
			})
			continue
		}

		if isCursorWorker(base, exeArgs) {
			report.CursorWorkers = append(report.CursorWorkers, ProcessEntry{
				PID:     pid,
				Elapsed: etime,
				Command: shortenCommand(base, exeArgs),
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

		kind := "local session"
		if strings.Contains(exeArgs, "--remote-control") {
			kind = "--remote-control session"
		} else if strings.Contains(exeArgs, "--remote-agent") {
			kind = "--remote-agent (cloud) TUI"
		}

		report.AgySessions = append(report.AgySessions, ProcessEntry{
			PID:     pid,
			Elapsed: etime,
			Command: shortenCommand(base, exeArgs),
			Kind:    kind,
		})
	}

	return report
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

func isCursorWorker(base, exeArgs string) bool {
	if base != "cursor-agent" && base != "agent" {
		return false
	}
	fields := strings.Fields(exeArgs)
	if len(fields) == 0 || fields[0] != "worker" {
		return false
	}
	for _, f := range fields[1:] {
		if f == "--help" || f == "-h" || f == "debug" {
			return false
		}
	}
	return true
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
	for i, f := range fields {
		switch f {
		case "--help", "-h", "--version", "-v", "usage", "models", "help":
			return true
		case "remote-control":
			if i+1 < len(fields) && (fields[i+1] == "status" || fields[i+1] == "stop") {
				return true
			}
		}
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
			fmt.Fprintf(w, "  • PID %d (up %s): %s\n", e.PID, e.Elapsed, e.Command)
		}
		fmt.Fprintf(w, "    %s→ Let Mac sleep normally again (Ctrl+C in tab, or):%s %skill %s%s\n", dim, reset, cyan, joinPIDs(report.Caffeinates), reset)
	}
}
