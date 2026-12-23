package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestParseProcessListAndRender(t *testing.T) {
	psSample := `
  28403 01-07:10:50 /opt/homebrew/Caskroom/antigravity-cli/1.5.27,6126849739325440/antigravity remote-control serve
  93586    01:55:59 /opt/homebrew/Caskroom/antigravity-cli/1.5.27/antigravity --remote-agent
  12690 02-08:30:15 /opt/homebrew/Caskroom/antigravity-cli/1.5.27/antigravity --conversation=abc-123
  12691    00:05:00 /opt/homebrew/Caskroom/antigravity-cli/1.5.27/antigravity -p check why --remote-control failed
  44110    00:42:11 /opt/homebrew/bin/cursor-agent --disable-sigusr1 --use-system-ca /opt/homebrew/Caskroom/cursor-cli/2026.12.10-878bda3/dist-package/index.js worker --name my-mac --worker-dir /Users/example/Workspace --idle-release-timeout 0 start
  44109    00:42:11 caffeinate -is cursor-agent worker --name my-mac start
  44112    00:10:00 caffeinate -is
  55100    10:00:00 /Applications/Antigravity.app/Contents/MacOS/Antigravity
  55101    00:00:01 /opt/homebrew/bin/agy remote-control status
  55102    00:00:01 /opt/homebrew/bin/agy conversations list
  55103    00:00:01 /opt/homebrew/bin/cursor-agent --disable-sigusr1 --use-system-ca /opt/homebrew/Caskroom/cursor-cli/2026.12.10/dist-package/index.js worker debug
  99999    00:00:01 /Users/example/.local/bin/check-agy-status
  99998    00:00:01 /Users/example/.local/bin/agy-remote-help --brief
`

	report := ParseProcessList(psSample, 99999)

	if len(report.AgyDaemons) != 1 || report.AgyDaemons[0].PID != 28403 {
		t.Fatalf("expected 1 agy daemon (28403), got %+v", report.AgyDaemons)
	}
	if len(report.AgySessions) != 3 {
		t.Fatalf("expected 3 agy sessions, got %+v", report.AgySessions)
	}
	if report.AgySessions[0].Kind != "--remote-agent (cloud) TUI" {
		t.Errorf("unexpected kind for 93586: %s", report.AgySessions[0].Kind)
	}
	if report.AgySessions[1].Kind != "local session" {
		t.Errorf("unexpected kind for 12690: %s", report.AgySessions[1].Kind)
	}
	if report.AgySessions[2].Kind != "print mode" {
		t.Errorf("expected print mode (not --remote-control) for 12691, got: %s", report.AgySessions[2].Kind)
	}
	if len(report.CursorWorkers) != 1 || report.CursorWorkers[0].PID != 44110 {
		t.Fatalf("expected 1 cursor worker (44110), got %+v", report.CursorWorkers)
	}
	if strings.Contains(report.CursorWorkers[0].Command, "--disable-sigusr1") || strings.Contains(report.CursorWorkers[0].Command, "index.js") {
		t.Errorf("expected cleaned worker command, got %q", report.CursorWorkers[0].Command)
	}
	if len(report.Caffeinates) != 2 {
		t.Fatalf("expected 2 caffeinates (44109, 44112), got %+v", report.Caffeinates)
	}
	if report.Caffeinates[0].Kind != "wrapping cursor-agent" {
		t.Errorf("unexpected kind for wrapped caffeinate: %q", report.Caffeinates[0].Kind)
	}
	if report.Caffeinates[1].Kind != "standalone" {
		t.Errorf("unexpected kind for standalone caffeinate: %q", report.Caffeinates[1].Kind)
	}

	var buf bytes.Buffer
	RenderReport(&buf, report, false)
	out := buf.String()

	for _, want := range []string{
		"agy remote-control stop",
		"kill 93586 12690 12691",
		"kill 44110",
		"kill 44109 44112",
		"[wrapping cursor-agent]",
		"[standalone]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected rendered output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestParseProcessListEmptyWhenNothingActiveAndJSONArraysNonNull(t *testing.T) {
	psSample := `
  100 05:00:00 /sbin/launchd
  200 01:00:00 /Applications/Antigravity.app/Contents/MacOS/Antigravity
  300 00:00:01 /opt/homebrew/bin/cursor-agent worker --help
  301 00:00:01 /opt/homebrew/bin/cursor-agent "fix worker start"
  302 00:00:01 /opt/homebrew/bin/agy remote-control start
`
	report := ParseProcessList(psSample, 400)
	if report.HasAny() {
		t.Fatalf("expected empty report, got %+v", report)
	}

	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if strings.Contains(string(raw), "null") {
		t.Errorf("expected non-null empty arrays in JSON, got: %s", string(raw))
	}
}
