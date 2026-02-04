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
- `q` quit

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
