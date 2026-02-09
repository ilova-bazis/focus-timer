# Focus Timer (TUI)

Offline, keyboard-first focus/break timer with guided stretch reminders.

## Quick start

```bash
go run ./cmd/focus-timer
```

## Daemon mode (for Waybar)

```bash
focus-timer daemon
```

Waybar module config is in `docs/waybar-focus-timer.jsonc`.

The provided Waybar config uses `omarchy-launch-tui` and opens the client mode.

Waybar styles are in `docs/waybar-focus-timer.css`.

## Waybar status

```bash
focus-timer status
```

## Client mode (attach to daemon)

```bash
focus-timer client
```

Open config view directly:

```bash
focus-timer client --config
```

## Config mode (standalone)

```bash
focus-timer config
```

## Controls

- `space` start/pause
- `s` skip phase
- `r` reset
- `z` snooze
- `c` config
- `e` exercises
- `t` tasks
- `q` quit

### Tasks screen

- `a` add main task
- `A` add subtask under selected main task
- `g` AI organize from prompt
- `p` toggle AI provider (Gemini/Ollama)
- `v` toggle AI debug view (shows raw response)
- `enter` or `space` toggle task done
- `d` delete task
- `up/down` move selection
- `esc` back

When adding a task or AI prompt, the input is multiline. Use `ctrl+s` to submit and `esc` to cancel.

Tasks are stored per day under `~/.config/focus-timer/tasks/YYYY-MM-DD.json`.

### AI task planning (Gemini)

Set these in `~/.config/focus-timer/config.toml`:

```toml
ai_provider = "gemini"
gemini_api_key = "YOUR_KEY"
gemini_model = "gemini-2.5-flash-lite"
ollama_url = "http://127.0.0.1:11434"
ollama_model = "gpt-oss:20b"
```

AI planning keeps task hierarchy to two levels only: main tasks + subtasks.

In Tasks screen, press `p` to toggle AI provider between Gemini and Ollama before pressing `g`.

## Config

Config file:

`~/.config/focus-timer/config.toml`

Defaults:

- Focus 30 min
- Break 5 min
- Snooze 3 min
- Notifications on
- Sound on
- Exercise mode: sequential

## Notifications

Uses D-Bus notifications (freedesktop.org spec).

## Sound

Plays a bundled gentle chime by default. You can set a custom sound file path in config.

Sound playback uses `paplay` when available (PipeWire/PulseAudio), with `aplay` fallback.

## Build

```bash
go build -o focus-timer ./cmd/focus-timer
```
