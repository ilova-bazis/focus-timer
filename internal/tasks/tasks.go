package tasks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Task struct {
	ID        int64  `json:"id"`
	ParentID  int64  `json:"parent_id,omitempty"`
	Title     string `json:"title"`
	Done      bool   `json:"done"`
	CreatedAt string `json:"created_at"`
}

type MainTaskPlan struct {
	Title    string   `json:"title"`
	Subtasks []string `json:"subtasks"`
}

type Row struct {
	Index int
	Task  Task
	Depth int
}

type dayFile struct {
	Date  string `json:"date"`
	Tasks []Task `json:"tasks"`
}

func todayPath() (string, error) {
	dataDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	date := time.Now().Format("2006-01-02")
	return filepath.Join(dataDir, "focus-timer", "tasks", date+".json"), nil
}

func LoadToday() ([]Task, error) {
	path, err := todayPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []Task{}, nil
		}
		return nil, err
	}

	var file dayFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}

	return file.Tasks, nil
}

func SaveToday(list []Task) error {
	path, err := todayPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	file := dayFile{
		Date:  time.Now().Format("2006-01-02"),
		Tasks: list,
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func NewTask(title string, parentID int64) Task {
	return Task{
		ID:        time.Now().UnixNano(),
		ParentID:  parentID,
		Title:     strings.TrimSpace(title),
		Done:      false,
		CreatedAt: time.Now().Format(time.RFC3339),
	}
}

func BuildRows(list []Task) []Row {
	rows := []Row{}
	for i, item := range list {
		if item.ParentID != 0 {
			continue
		}
		rows = append(rows, Row{Index: i, Task: item, Depth: 0})
		for j, child := range list {
			if child.ParentID == item.ID {
				rows = append(rows, Row{Index: j, Task: child, Depth: 1})
			}
		}
	}
	return rows
}

func MainTaskIndexForRow(list []Task, row Row) int {
	if row.Depth == 0 {
		return row.Index
	}
	parentID := row.Task.ParentID
	for i, item := range list {
		if item.ID == parentID {
			return i
		}
	}
	return -1
}

func ExpandPlan(list []Task, plan []MainTaskPlan) []Task {
	updated := append([]Task{}, list...)
	for _, main := range plan {
		title := strings.TrimSpace(main.Title)
		if title == "" {
			continue
		}
		mainTask := NewTask(title, 0)
		updated = append(updated, mainTask)
		for _, sub := range main.Subtasks {
			subTitle := strings.TrimSpace(sub)
			if subTitle == "" {
				continue
			}
			updated = append(updated, NewTask(subTitle, mainTask.ID))
		}
	}
	return updated
}

func PendingTitles(list []Task, limit int) []string {
	if limit < 1 {
		limit = 1
	}
	result := make([]string, 0, limit)
	for _, item := range list {
		if item.ParentID != 0 {
			continue
		}
		if item.Done {
			continue
		}
		result = append(result, item.Title)
		if len(result) >= limit {
			break
		}
	}
	return result
}

func Counts(list []Task) (done int, pending int) {
	for _, item := range list {
		if item.Done {
			done++
			continue
		}
		pending++
	}
	return done, pending
}
