package status

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"focus-timer/internal/tasks"
)

type Status struct {
	Phase            string `json:"phase"`
	RemainingSeconds int    `json:"remaining_seconds"`
	Running          bool   `json:"running"`
	Exercise         string `json:"exercise"`
	UpdatedAt        string `json:"updated_at"`
}

type waybarPayload struct {
	Text    string `json:"text"`
	Tooltip string `json:"tooltip,omitempty"`
	Class   string `json:"class,omitempty"`
}

func Path() (string, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cacheDir, "focus-timer", "status.json"), nil
}

func Write(s Status) error {
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func Read() (Status, error) {
	path, err := Path()
	if err != nil {
		return Status{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Status{}, err
	}
	var s Status
	if err := json.Unmarshal(data, &s); err != nil {
		return Status{}, err
	}
	return s, nil
}

func PrintWaybar() error {
	status, err := Read()
	if err != nil {
		payload := waybarPayload{
			Text:    "--:--",
			Tooltip: "focus-timer not running",
			Class:   "idle",
		}
		return writePayload(payload)
	}

	remaining := time.Duration(status.RemainingSeconds) * time.Second
	minutes := int(remaining.Minutes())
	seconds := int(remaining.Seconds()) % 60
	text := fmt.Sprintf("%s %02d:%02d", status.Phase, minutes, seconds)
	tooltipLines := []string{fmt.Sprintf("%s %02d:%02d", status.Phase, minutes, seconds)}
	if status.Exercise != "" {
		tooltipLines = append(tooltipLines, "Exercise: "+status.Exercise)
	}
	if list, err := tasks.LoadToday(); err == nil {
		titles := tasks.PendingTitles(list, 3)
		if len(titles) > 0 {
			tooltipLines = append(tooltipLines, "Tasks:")
			for _, title := range titles {
				tooltipLines = append(tooltipLines, "- "+trimTooltip(title, 42))
			}
		}
	}
	tooltip := strings.Join(tooltipLines, "\n")
	class := "focus"
	if status.Phase == "Break" {
		class = "break"
	}
	if !status.Running {
		class = "paused"
	}

	return writePayload(waybarPayload{Text: text, Tooltip: tooltip, Class: class})
}

func trimTooltip(value string, max int) string {
	if len(value) <= max {
		return value
	}
	if max <= 3 {
		return value[:max]
	}
	return value[:max-1] + "…"
}

func writePayload(payload waybarPayload) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(data)
	return err
}
