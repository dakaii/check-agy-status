# check-agy-status

Fast, zero-dependency Go CLI for macOS/Linux shell startup (`.zshrc`) that warns when background agent tunnels or sleep-prevention processes are still running—and prints the exact command to stop each one.

## What it detects

- **Antigravity Remote Control daemon** (`agy remote-control serve`) → prints `agy remote-control stop`
- **Interactive Antigravity CLI sessions** (`agy`, `--remote-control`, `--remote-agent`) → prints `kill <PID...>` (ignores the `Antigravity.app` desktop GUI)
- **Cursor self-hosted machine workers** (`cursor-agent worker start`) → prints `kill <PID...>`
- **macOS `caffeinate` processes** → prints `kill <PID...>`

Produces **zero output** when nothing is running.

## Install

```sh
go install github.com/dakaii/check-agy-status@latest
# or build directly into ~/.local/bin:
go build -o ~/.local/bin/check-agy-status .
```

## Shell startup hook (`~/.zshrc`)

```zsh
if [[ -o interactive && -t 1 && -z "${CI:-}" && -x "$HOME/.local/bin/check-agy-status" ]]; then
  "$HOME/.local/bin/check-agy-status"
fi
```

## Flags

- `--no-color` — disable ANSI colors (also respects `NO_COLOR`)
- `--json` — output detected processes as JSON
- `--quiet` — suppress text output
- `--fail-if-active` — exit with status `1` when any tracked process is running
