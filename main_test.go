package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseProcessListAndRender(t *testing.T) {
	psSample := `
  28403 01-07:10:50 /opt/homebrew/Caskroom/antigravity-cli/1.5.27/antigravity remote-control serve
  93586    01:55:59 /opt/homebrew/Caskroom/antigravity-cli/1.5.27/antigravity --remote-agent
  12690 02-08:30:15 /opt/homebrew/Caskroom/antigravity-cli/1.5.27/antigravity --conversation=abc-123
  44110    00:42:11 /opt/homebrew/bin/cursor-agent worker start --name my-mac
  44109    00:42:11 caffeinate -s cursor-agent worker start --name my-mac
  55100    10:00:00 /Applications/Antigravity.app/Contents/MacOS/Antigravity
  55101    00:00:01 /opt/homebrew/bin/agy remote-control status
  99999    00:00:01 /Users/example/.local/bin/check-agy-status
`

	report := ParseProcessList(psSample, 99999)

	if len(report.AgyDaemons) != 1 || report.AgyDaemons[0].PID != 28403 {
		t.Fatalf("expected 1 agy daemon (28403), got %+v", report.AgyDaemons)
	}
	if len(report.AgySessions) != 2 {
		t.Fatalf("expected 2 agy sessions, got %+v", report.AgySessions)
	}
	if report.AgySessions[0].Kind != "--remote-agent (cloud) TUI" {
		t.Errorf("unexpected kind for 93586: %s", report.AgySessions[0].Kind)
	}
	if report.AgySessions[1].Kind != "local session" {
		t.Errorf("unexpected kind for 12690: %s", report.AgySessions[1].Kind)
	}
	if len(report.CursorWorkers) != 1 || report.CursorWorkers[0].PID != 44110 {
		t.Fatalf("expected 1 cursor worker (44110), got %+v", report.CursorWorkers)
	}
	if len(report.Caffeinates) != 1 || report.Caffeinates[0].PID != 44109 {
		t.Fatalf("expected 1 caffeinate (44109), got %+v", report.Caffeinates)
	}

	var buf bytes.Buffer
	RenderReport(&buf, report, false)
	out := buf.String()

	for _, want := range []string{
		"agy remote-control stop",
		"kill 93586 12690",
		"kill 44110",
		"kill 44109",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected rendered output to contain %q, got:\n%s", want, out)
		}
	}
}

func TestParseProcessListEmptyWhenNothingActive(t *testing.T) {
	psSample := `
  100 05:00:00 /sbin/launchd
  200 01:00:00 /Applications/Antigravity.app/Contents/MacOS/Antigravity
  300 00:00:01 /opt/homebrew/bin/cursor-agent worker --help
`
	report := ParseProcessList(psSample, 400)
	if report.HasAny() {
		t.Fatalf("expected empty report, got %+v", report)
	}
}
