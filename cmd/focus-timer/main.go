package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"focus-timer/internal/config"
	"focus-timer/internal/daemon"
	"focus-timer/internal/ipc"
	"focus-timer/internal/status"
	"focus-timer/internal/tui"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "status":
			if err := status.PrintWaybar(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "daemon":
			cfg, err := config.Load()
			if err != nil {
				fmt.Fprintln(os.Stderr, "failed to load config:", err)
				os.Exit(1)
			}
			if err := daemon.Run(cfg); err != nil {
				fmt.Fprintln(os.Stderr, "daemon error:", err)
				os.Exit(1)
			}
			return
		case "config":
			cfg, err := config.Load()
			if err != nil {
				fmt.Fprintln(os.Stderr, "failed to load config:", err)
				os.Exit(1)
			}
			p := tea.NewProgram(tui.NewModel(cfg, true, nil), tea.WithAltScreen())
			if _, err := p.Run(); err != nil {
				fmt.Fprintln(os.Stderr, "failed to run:", err)
				os.Exit(1)
			}
			return
		case "client":
			startInConfig := false
			if len(os.Args) > 2 && os.Args[2] == "--config" {
				startInConfig = true
			}
			client, err := ipc.NewClient()
			if err != nil {
				fmt.Fprintln(os.Stderr, "failed to start client:", err)
				os.Exit(1)
			}
			cfg := config.Default()
			p := tea.NewProgram(tui.NewModel(cfg, startInConfig, client), tea.WithAltScreen())
			if _, err := p.Run(); err != nil {
				fmt.Fprintln(os.Stderr, "failed to run:", err)
				os.Exit(1)
			}
			return
		}
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "failed to load config:", err)
		os.Exit(1)
	}

	p := tea.NewProgram(tui.NewModel(cfg, false, nil), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "failed to run:", err)
		os.Exit(1)
	}
}
