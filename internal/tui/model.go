package tui

import (
	"fmt"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"focus-timer/internal/ai"
	"focus-timer/internal/config"
	"focus-timer/internal/exercises"
	"focus-timer/internal/ipc"
	"focus-timer/internal/notify"
	"focus-timer/internal/sound"
	"focus-timer/internal/status"
	"focus-timer/internal/tasks"
	"focus-timer/internal/timer"
)

type viewMode int

const (
	viewMain viewMode = iota
	viewConfig
	viewExercises
	viewTasks
)

type tickMsg time.Time

type statusMsg struct {
	resp ipc.Response
	err  error
}

var ansiEscapePattern = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\))`)
var oscFragmentPattern = regexp.MustCompile(`(?:^|\s)\]?\\?1[01];rgb:[0-9a-fA-F/]+`)
var controlCharsPattern = regexp.MustCompile(`[\x00-\x08\x0b-\x1f\x7f]`)

type aiPlanMsg struct {
	plan []tasks.MainTaskPlan
	raw  string
	err  error
}

type model struct {
	cfg           config.Config
	state         timer.State
	view          viewMode
	exercise      exercises.Exercise
	exerciseIdx   int
	notify        *notify.Notifier
	soundPlayer   *sound.Player
	statusMsg     string
	width         int
	height        int
	configInputs  map[int]textinput.Model
	selected      int
	editing       bool
	listOffset    int
	listIndex     int
	rand          *rand.Rand
	client        *ipc.Client
	clientMode    bool
	draftCfg      config.Config
	draftDirty    bool
	tasks         []tasks.Task
	tasksIndex    int
	tasksOffset   int
	addingTask    bool
	addMode       string
	aiPending     bool
	aiProvider    string
	aiDebug       bool
	aiRawResponse string
	taskInput     textarea.Model
	planner       *ai.Planner
	testInput     textarea.Model
}

func NewModel(cfg config.Config, startInConfig bool, client *ipc.Client) tea.Model {
	m := model{
		cfg: cfg,
		state: timer.State{
			Phase:     timer.PhaseFocus,
			Remaining: time.Duration(cfg.FocusMinutes) * time.Minute,
			IsRunning: false,
		},
		view:        viewMain,
		exerciseIdx: -1,
		notify:      notify.New("focus-timer"),
		rand:        rand.New(rand.NewSource(time.Now().UnixNano())),
		client:      client,
		clientMode:  client != nil,
		draftCfg:    cfg,
		aiProvider:  strings.TrimSpace(cfg.AIProvider),
		planner:     ai.NewPlanner(cfg),
	}
	if m.aiProvider == "" {
		m.aiProvider = "ollama"
	}

	taskInput := textarea.New()
	taskInput.Prompt = ""
	taskInput.CharLimit = 0
	taskInput.Placeholder = "Type here..."
	taskInput.SetWidth(56)
	taskInput.SetHeight(4)
	taskInput.ShowLineNumbers = false
	fs, bs := textarea.DefaultStyles()
	taskInput.FocusedStyle = fs
	taskInput.BlurredStyle = bs
	taskInput.Blur()
	m.taskInput = taskInput

	list, err := tasks.LoadToday()
	if err == nil {
		m.tasks = list
	} else {
		m.tasks = []tasks.Task{}
		m.statusMsg = "Failed to load tasks"
	}

	if startInConfig {
		m.view = viewConfig
	}

	m.initConfigInputsFrom(m.draftCfg)
	m.updateSoundPlayer()
	m.syncStatus()
	return m
}

func (m model) Init() tea.Cmd {
	if m.clientMode {
		return m.fetchStatusCmd()
	}
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		inputWidth := msg.Width - 8
		inputWidth = max(inputWidth, 30)
		m.taskInput.SetWidth(inputWidth)
		m.taskInput.SetHeight(4)
		return m, nil
	case tickMsg:
		if m.clientMode {
			return m, m.fetchStatusCmd()
		}
		if !m.state.IsRunning {
			return m, nil
		}
		remaining := time.Until(m.state.ActiveEndAt)
		if remaining <= 0 {
			m.transition()
			return m, m.tickCmd()
		}
		m.state.Remaining = remaining
		m.syncStatus()
		return m, m.tickCmd()
	case statusMsg:
		if msg.err != nil {
			m.statusMsg = msg.err.Error()
			return m, m.clientTickCmd()
		}
		m.applyRemoteStatus(msg.resp)
		if m.statusMsg == "Saving config..." {
			m.statusMsg = "Config saved"
		}
		return m, m.clientTickCmd()
	case aiPlanMsg:
		m.aiPending = false
		m.aiRawResponse = msg.raw
		if msg.err != nil {
			m.statusMsg = msg.err.Error()
			m.addingTask = true
			m.addMode = "ai"
			m.taskInput.Focus()
			return m, nil
		}
		m.tasks = tasks.ExpandPlan(m.tasks, msg.plan)
		if err := tasks.SaveToday(m.tasks); err != nil {
			m.statusMsg = "Failed to save AI tasks"
		} else {
			m.statusMsg = "AI tasks added"
		}
		m.clearTaskInput()
		return m, nil
	case tea.KeyMsg:
		if m.view == viewConfig {
			return m.updateConfig(msg)
		}
		if m.view == viewExercises {
			return m.updateExercises(msg)
		}
		if m.view == viewTasks {
			return m.updateTasks(msg)
		}

		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case " ", "space":
			if m.clientMode {
				if m.state.IsRunning {
					return m, m.clientActionCmd("pause")
				}
				return m, m.clientActionCmd("resume")
			}
			if m.state.IsRunning {
				m.pause()
				return m, nil
			}
			m.start()
			return m, m.tickCmd()
		case "s":
			if m.clientMode {
				return m, m.clientActionCmd("skip")
			}
			if m.state.IsRunning {
				m.transition()
				return m, m.tickCmd()
			}
			return m, nil
		case "r":
			if m.clientMode {
				return m, m.clientActionCmd("reset")
			}
			m.reset()
			return m, nil
		case "c":
			m.view = viewConfig
			m.selected = 0
			m.editing = false
			m.draftCfg = m.cfg
			m.draftDirty = false
			m.initConfigInputsFrom(m.draftCfg)
			return m, nil
		case "e":
			m.view = viewExercises
			m.listOffset = 0
			m.listIndex = 0
			return m, nil
		case "t":
			m.view = viewTasks
			m.tasksOffset = 0
			rows := tasks.BuildRows(m.tasks)
			if m.tasksIndex >= len(rows) {
				m.tasksIndex = max(len(rows)-1, 0)
			}
			m.addingTask = false
			m.addMode = ""
			m.aiPending = false
			m.taskInput.Blur()
			return m, nil
		case "z":
			if m.clientMode {
				return m, m.clientActionCmd("snooze")
			}
			m.snooze()
			return m, m.tickCmd()
		}
	}

	if m.view == viewTasks && m.addingTask {
		var cmd tea.Cmd
		m.taskInput, cmd = m.taskInput.Update(msg)
		m.sanitizeTaskInput()
		return m, cmd
	}

	return m, nil
}

func (m model) View() string {
	switch m.view {
	case viewConfig:
		return m.viewConfig()
	case viewExercises:
		return m.viewExercises()
	case viewTasks:
		return m.viewTasks()
	default:
		return m.viewMain()
	}
}

func (m *model) start() {
	if m.state.IsRunning {
		return
	}

	if m.state.Phase == timer.PhasePaused {
		m.state.Phase = m.state.LastPhase
	}

	m.state.IsRunning = true
	m.state.ActiveEndAt = time.Now().Add(m.state.Remaining)
	m.statusMsg = "Running"
	m.syncStatus()
}

func (m *model) pause() {
	if !m.state.IsRunning {
		return
	}
	m.state.IsRunning = false
	m.state.Remaining = time.Until(m.state.ActiveEndAt)
	if m.state.Phase != timer.PhasePaused {
		m.state.LastPhase = m.state.Phase
		m.state.Phase = timer.PhasePaused
	}
	m.statusMsg = "Paused"
	m.syncStatus()
}

func (m *model) reset() {
	m.state.IsRunning = false
	m.state.Phase = timer.PhaseFocus
	m.state.Remaining = time.Duration(m.cfg.FocusMinutes) * time.Minute
	m.statusMsg = "Reset"
	m.syncStatus()
}

func (m *model) snooze() {
	if !m.state.IsRunning {
		return
	}
	extra := time.Duration(m.cfg.SnoozeMinutes) * time.Minute
	m.state.Remaining += extra
	m.state.ActiveEndAt = time.Now().Add(m.state.Remaining)
	m.statusMsg = fmt.Sprintf("Snoozed +%d min", m.cfg.SnoozeMinutes)
	m.syncStatus()
}

func (m *model) transition() {
	if m.state.Phase == timer.PhaseFocus {
		m.enterBreak()
		return
	}
	m.enterFocus()
}

func (m *model) enterFocus() {
	m.state.Phase = timer.PhaseFocus
	m.state.Remaining = time.Duration(m.cfg.FocusMinutes) * time.Minute
	m.state.ActiveEndAt = time.Now().Add(m.state.Remaining)
	m.state.IsRunning = true
	m.statusMsg = "Focus time"
	m.sendNotify("Focus", "Back to focus")
	m.playSound()
	m.syncStatus()
}

func (m *model) enterBreak() {
	m.state.Phase = timer.PhaseBreak
	m.state.Remaining = time.Duration(m.cfg.BreakMinutes) * time.Minute
	m.state.ActiveEndAt = time.Now().Add(m.state.Remaining)
	m.state.IsRunning = true
	m.exercise = m.nextExercise()
	m.statusMsg = "Break time"
	m.sendNotify("Break", m.exerciseMessage())
	m.playSound()
	m.syncStatus()
}

func (m *model) nextExercise() exercises.Exercise {
	if len(exercises.List) == 0 {
		return exercises.Exercise{Name: "Take a gentle walk", Steps: []string{"Move slowly and breathe"}}
	}

	if m.cfg.ExerciseMode == "random" {
		idx := m.rand.Intn(len(exercises.List))
		m.exerciseIdx = idx
		return exercises.List[idx]
	}

	m.exerciseIdx = (m.exerciseIdx + 1) % len(exercises.List)
	return exercises.List[m.exerciseIdx]
}

func (m *model) exerciseMessage() string {
	if m.exercise.Name == "" {
		return "Time to stretch"
	}
	if len(m.exercise.Steps) == 0 {
		return m.exercise.Name
	}
	return fmt.Sprintf("%s\n%s", m.exercise.Name, strings.Join(m.exercise.Steps, "\n"))
}

func (m model) tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m model) clientTickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m model) fetchStatusCmd() tea.Cmd {
	return func() tea.Msg {
		if m.client == nil {
			return statusMsg{err: fmt.Errorf("daemon not running")}
		}
		resp, err := m.client.Request(ipc.Command{Action: "status"})
		return statusMsg{resp: resp, err: err}
	}
}

func (m model) clientActionCmd(action string) tea.Cmd {
	return func() tea.Msg {
		if m.client == nil {
			return statusMsg{err: fmt.Errorf("daemon not running")}
		}
		resp, err := m.client.Request(ipc.Command{Action: action})
		return statusMsg{resp: resp, err: err}
	}
}

func (m model) clientSetConfigCmd(cfg config.Config) tea.Cmd {
	return func() tea.Msg {
		if m.client == nil {
			return statusMsg{err: fmt.Errorf("daemon not running")}
		}
		resp, err := m.client.Request(ipc.Command{Action: "set_config", Config: &cfg})
		return statusMsg{resp: resp, err: err}
	}
}

func (m *model) applyRemoteStatus(resp ipc.Response) {
	if resp.Config != nil {
		m.cfg = *resp.Config
		m.planner = ai.NewPlanner(m.cfg)
		if m.aiProvider == "" {
			m.aiProvider = strings.TrimSpace(m.cfg.AIProvider)
			if m.aiProvider == "" {
				m.aiProvider = "gemini"
			}
		}
		if m.view != viewConfig {
			m.draftCfg = m.cfg
			m.draftDirty = false
			m.initConfigInputsFrom(m.draftCfg)
		} else if !m.editing && !m.draftDirty {
			m.draftCfg = m.cfg
			m.initConfigInputsFrom(m.draftCfg)
		}
	}

	phase := resp.Status.Phase
	if !resp.Status.Running {
		m.state.Phase = timer.PhasePaused
		m.state.LastPhase = phaseToTimerPhase(phase)
	} else {
		m.state.Phase = phaseToTimerPhase(phase)
	}
	m.state.IsRunning = resp.Status.Running
	m.state.Remaining = time.Duration(resp.Status.RemainingSeconds) * time.Second

	if resp.Status.Exercise != "" {
		m.exercise = findExercise(resp.Status.Exercise)
	}
}

func phaseToTimerPhase(phase string) timer.Phase {
	switch phase {
	case "Break":
		return timer.PhaseBreak
	case "Focus":
		return timer.PhaseFocus
	default:
		return timer.PhasePaused
	}
}

func findExercise(name string) exercises.Exercise {
	for _, ex := range exercises.List {
		if ex.Name == name {
			return ex
		}
	}
	return exercises.Exercise{Name: name}
}

func (m *model) sendNotify(title, body string) {
	if !m.cfg.NotificationsEnabled || m.notify == nil {
		return
	}
	go func() {
		if err := m.notify.Send(title, body); err != nil {
			m.statusMsg = "Notification failed"
		}
	}()
}

func (m *model) playSound() {
	if !m.cfg.SoundEnabled || m.soundPlayer == nil {
		return
	}
	go func() {
		_ = m.soundPlayer.Play()
	}()
}

func (m *model) updateSoundPlayer() {
	if !m.cfg.SoundEnabled {
		m.soundPlayer = nil
		return
	}
	player, err := sound.New(m.cfg.SoundPath)
	if err != nil {
		m.soundPlayer = nil
		m.statusMsg = err.Error()
		return
	}
	m.soundPlayer = player
}

func (m *model) syncStatus() {
	if m.clientMode {
		return
	}
	exercise := ""
	if m.state.Phase == timer.PhaseBreak {
		exercise = m.exercise.Name
	}
	_ = status.Write(status.Status{
		Phase:            m.state.Phase.String(),
		RemainingSeconds: int(m.state.Remaining.Seconds()),
		Running:          m.state.IsRunning,
		Exercise:         exercise,
		UpdatedAt:        time.Now().Format(time.RFC3339),
	})
}

func (m *model) initConfigInputsFrom(cfg config.Config) {
	inputs := map[int]textinput.Model{}

	focusInput := textinput.New()
	focusInput.Prompt = ""
	focusInput.CharLimit = 3
	focusInput.Width = 4
	focusInput.SetValue(strconv.Itoa(cfg.FocusMinutes))
	focusInput.Blur()
	inputs[0] = focusInput

	breakInput := textinput.New()
	breakInput.Prompt = ""
	breakInput.CharLimit = 3
	breakInput.Width = 4
	breakInput.SetValue(strconv.Itoa(cfg.BreakMinutes))
	breakInput.Blur()
	inputs[1] = breakInput

	snoozeInput := textinput.New()
	snoozeInput.Prompt = ""
	snoozeInput.CharLimit = 3
	snoozeInput.Width = 4
	snoozeInput.SetValue(strconv.Itoa(cfg.SnoozeMinutes))
	snoozeInput.Blur()
	inputs[2] = snoozeInput

	soundPathInput := textinput.New()
	soundPathInput.Prompt = ""
	soundPathInput.CharLimit = 200
	soundPathInput.Width = 36
	soundPathInput.SetValue(cfg.SoundPath)
	soundPathInput.Blur()
	inputs[5] = soundPathInput

	m.configInputs = inputs
}

func (m model) updateConfig(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.editing {
		input := m.configInputs[m.selected]
		var cmd tea.Cmd
		input, cmd = input.Update(msg)
		m.configInputs[m.selected] = input

		switch msg.String() {
		case "enter":
			m.applyConfigInput()
			m.editing = false
			return m, nil
		case "esc":
			m.resetConfigInput()
			m.editing = false
			return m, nil
		}
		return m, cmd
	}

	switch msg.String() {
	case "esc", "q":
		m.view = viewMain
		m.editing = false
		return m, nil
	case "up", "k":
		if m.selected > 0 {
			m.selected--
		}
		return m, nil
	case "down", "j":
		if m.selected < 7 {
			m.selected++
		}
		return m, nil
	case "enter":
		switch m.selected {
		case 0, 1, 2, 5:
			input := m.configInputs[m.selected]
			input.Focus()
			m.configInputs[m.selected] = input
			m.editing = true
			return m, nil
		case 6:
			if m.draftCfg.ExerciseMode == "random" {
				m.draftCfg.ExerciseMode = "sequential"
			} else {
				m.draftCfg.ExerciseMode = "random"
			}
			m.draftDirty = true
			return m, nil
		case 7:
			if m.clientMode {
				m.statusMsg = "Saving config..."
				m.view = viewMain
				return m, m.clientSetConfigCmd(m.draftCfg)
			}
			if err := config.Save(m.draftCfg); err != nil {
				m.statusMsg = err.Error()
			} else {
				m.cfg = m.draftCfg
				m.statusMsg = "Config saved"
				m.updateSoundPlayer()
			}
			m.view = viewMain
			m.draftDirty = false
			return m, nil
		}
	case " ":
		switch m.selected {
		case 3:
			m.draftCfg.NotificationsEnabled = !m.draftCfg.NotificationsEnabled
			m.draftDirty = true
		case 4:
			m.draftCfg.SoundEnabled = !m.draftCfg.SoundEnabled
			m.draftDirty = true
		}
		return m, nil
	}

	return m, nil
}

func (m *model) applyConfigInput() {
	input := m.configInputs[m.selected]
	value := strings.TrimSpace(input.Value())
	input.Blur()
	m.configInputs[m.selected] = input
	switch m.selected {
	case 0:
		if minutes, err := strconv.Atoi(value); err == nil && minutes > 0 {
			m.draftCfg.FocusMinutes = minutes
			if m.state.Phase == timer.PhaseFocus && !m.state.IsRunning && !m.clientMode {
				m.state.Remaining = time.Duration(minutes) * time.Minute
			}
			m.draftDirty = true
		} else {
			m.statusMsg = "Invalid focus minutes"
		}
	case 1:
		if minutes, err := strconv.Atoi(value); err == nil && minutes > 0 {
			m.draftCfg.BreakMinutes = minutes
			if m.state.Phase == timer.PhaseBreak && !m.state.IsRunning && !m.clientMode {
				m.state.Remaining = time.Duration(minutes) * time.Minute
			}
			m.draftDirty = true
		} else {
			m.statusMsg = "Invalid break minutes"
		}
	case 2:
		if minutes, err := strconv.Atoi(value); err == nil && minutes > 0 {
			m.draftCfg.SnoozeMinutes = minutes
			m.draftDirty = true
		} else {
			m.statusMsg = "Invalid snooze minutes"
		}
	case 5:
		m.draftCfg.SoundPath = value
		m.draftDirty = true
	}
}

func (m *model) resetConfigInput() {
	switch m.selected {
	case 0:
		input := m.configInputs[m.selected]
		input.SetValue(strconv.Itoa(m.draftCfg.FocusMinutes))
		input.Blur()
		m.configInputs[m.selected] = input
	case 1:
		input := m.configInputs[m.selected]
		input.SetValue(strconv.Itoa(m.draftCfg.BreakMinutes))
		input.Blur()
		m.configInputs[m.selected] = input
	case 2:
		input := m.configInputs[m.selected]
		input.SetValue(strconv.Itoa(m.draftCfg.SnoozeMinutes))
		input.Blur()
		m.configInputs[m.selected] = input
	case 5:
		input := m.configInputs[m.selected]
		input.SetValue(m.draftCfg.SoundPath)
		input.Blur()
		m.configInputs[m.selected] = input
	}
}

func (m model) updateExercises(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if len(exercises.List) == 0 {
		if msg.String() == "esc" || msg.String() == "q" {
			m.view = viewMain
		}
		return m, nil
	}
	switch msg.String() {
	case "esc", "q":
		m.view = viewMain
		return m, nil
	case "up", "k":
		if m.listIndex > 0 {
			m.listIndex--
		}
	case "down", "j":
		if m.listIndex < len(exercises.List)-1 {
			m.listIndex++
		}
	}

	if m.listIndex < m.listOffset {
		m.listOffset = m.listIndex
	}
	visible := m.height - 6
	if visible < 1 {
		visible = 1
	}
	if m.listIndex >= m.listOffset+visible {
		m.listOffset = m.listIndex - visible + 1
	}

	return m, nil
}

func (m model) updateTasks(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	rows := tasks.BuildRows(m.tasks)

	if m.addingTask {
		if m.aiPending {
			if msg.String() == "esc" {
				m.statusMsg = "AI request cancelled"
				m.clearTaskInput()
				return m, nil
			}
			return m, nil
		}
		var cmd tea.Cmd
		m.taskInput, cmd = m.taskInput.Update(msg)
		m.sanitizeTaskInput()
		switch msg.String() {
		case "ctrl+s", "ctrl+enter":
			raw := strings.TrimSpace(m.taskInput.Value())
			input := raw
			if m.addMode != "ai" {
				input = strings.Join(strings.Fields(raw), " ")
			}
			if input == "" {
				m.clearTaskInput()
				return m, nil
			}

			switch m.addMode {
			case "sub":
				if len(rows) == 0 {
					m.statusMsg = "Select a main task first"
					m.clearTaskInput()
					return m, nil
				}
				selectedRow := rows[m.clampTaskSelection(rows)]
				mainIndex := tasks.MainTaskIndexForRow(m.tasks, selectedRow)
				if mainIndex < 0 {
					m.statusMsg = "Select a main task first"
					m.clearTaskInput()
					return m, nil
				}
				parentID := m.tasks[mainIndex].ID
				m.tasks = append(m.tasks, tasks.NewTask(input, parentID))
				m.statusMsg = "Subtask added"
			case "ai":
				m.aiPending = true
				m.aiRawResponse = ""
				m.statusMsg = "Generating AI task plan..."
				return m, m.generateAIPlanCmd(input)
			default:
				m.tasks = append(m.tasks, tasks.NewTask(input, 0))
				m.statusMsg = "Main task added"
			}

			if err := tasks.SaveToday(m.tasks); err != nil {
				m.statusMsg = "Failed to save task"
			}
			m.clearTaskInput()
			return m, nil
		case "esc":
			m.clearTaskInput()
			return m, nil
		}
		return m, cmd
	}

	switch msg.String() {
	case "esc", "q":
		m.view = viewMain
		return m, nil
	case "a":
		cmd := m.openTaskInput("main")
		return m, cmd
	case "A":
		cmd := m.openTaskInput("sub")
		return m, cmd
	case "g":
		cmd := m.openTaskInput("ai")
		return m, cmd
	case "p":
		if m.aiProvider == "gemini" {
			m.aiProvider = "ollama"
		} else {
			m.aiProvider = "gemini"
		}
		m.statusMsg = "AI provider: " + m.aiProvider
		return m, nil
	case "v":
		m.aiDebug = !m.aiDebug
		if m.aiDebug {
			m.statusMsg = "AI debug enabled"
		} else {
			m.statusMsg = "AI debug disabled"
		}
		return m, nil
	case "up", "k":
		if m.tasksIndex > 0 {
			m.tasksIndex--
		}
	case "down", "j":
		if m.tasksIndex < len(rows)-1 {
			m.tasksIndex++
		}
	case "enter", " ":
		if len(rows) == 0 {
			return m, nil
		}
		selected := rows[m.clampTaskSelection(rows)]
		idx := selected.Index
		m.tasks[idx].Done = !m.tasks[idx].Done
		if selected.Depth == 0 {
			for i := range m.tasks {
				if m.tasks[i].ParentID == m.tasks[idx].ID {
					m.tasks[i].Done = m.tasks[idx].Done
				}
			}
		}
		if err := tasks.SaveToday(m.tasks); err != nil {
			m.statusMsg = "Failed to save task"
		} else {
			m.statusMsg = "Task updated"
		}
		return m, nil
	case "d":
		if len(rows) == 0 {
			return m, nil
		}
		selected := rows[m.clampTaskSelection(rows)]
		id := selected.Task.ID
		filtered := make([]tasks.Task, 0, len(m.tasks))
		for _, item := range m.tasks {
			if item.ID == id {
				continue
			}
			if selected.Depth == 0 && item.ParentID == id {
				continue
			}
			filtered = append(filtered, item)
		}
		m.tasks = filtered
		rows = tasks.BuildRows(m.tasks)
		if m.tasksIndex >= len(rows) {
			m.tasksIndex = max(len(rows)-1, 0)
		}
		if err := tasks.SaveToday(m.tasks); err != nil {
			m.statusMsg = "Failed to save task"
		} else {
			m.statusMsg = "Task deleted"
		}
		return m, nil
	}

	if m.tasksIndex < m.tasksOffset {
		m.tasksOffset = m.tasksIndex
	}
	visible := m.height - 10
	if visible < 4 {
		visible = 4
	}
	if m.tasksIndex >= m.tasksOffset+visible {
		m.tasksOffset = m.tasksIndex - visible + 1
	}

	return m, nil
}

func (m model) viewMain() string {
	header := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("210")).Render("Focus Timer")
	phase := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212")).Render(m.state.Phase.String())
	timeLeft := formatDuration(m.state.Remaining)
	body := lipgloss.NewStyle().Foreground(lipgloss.Color("252")).Render(timeLeft)

	detail := fmt.Sprintf("Focus %d min  Break %d min  Snooze %d min", m.cfg.FocusMinutes, m.cfg.BreakMinutes, m.cfg.SnoozeMinutes)
	detail = lipgloss.NewStyle().Foreground(lipgloss.Color("245")).Render(detail)

	exerciseBlock := ""
	if m.state.Phase == timer.PhaseBreak {
		exerciseBlock = formatExercise(m.exercise)
	} else {
		next := "Random"
		if m.cfg.ExerciseMode != "random" && len(exercises.List) > 0 {
			nextIdx := (m.exerciseIdx + 1) % len(exercises.List)
			next = exercises.List[nextIdx].Name
		}
		exerciseBlock = lipgloss.NewStyle().Foreground(lipgloss.Color("246")).Render("Next break: " + next)
	}

	status := ""
	if m.statusMsg != "" {
		status = lipgloss.NewStyle().Foreground(lipgloss.Color("178")).Render(m.statusMsg)
	}

	doneCount, pendingCount := tasks.Counts(m.tasks)
	tasksTitle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("223")).Render("Tasks")
	tasksLine := lipgloss.NewStyle().Foreground(lipgloss.Color("250")).Render(
		fmt.Sprintf("Today: %d pending, %d done", pendingCount, doneCount),
	)
	pendingTitles := tasks.PendingTitles(m.tasks, 3)
	tasksPreview := lipgloss.NewStyle().Foreground(lipgloss.Color("246")).Render("No pending tasks")
	if len(pendingTitles) > 0 {
		tasksPreview = lipgloss.NewStyle().Foreground(lipgloss.Color("248")).Render(
			"Next: " + strings.Join(pendingTitles, " | "),
		)
	}

	tasksPanel := lipgloss.NewStyle().
		Foreground(lipgloss.Color("252")).
		Padding(0, 0).
		Render(strings.Join([]string{
			tasksTitle,
			tasksLine,
			tasksPreview,
		}, "\n"))

	controls := "space start/pause  s skip  r reset  z snooze  c config  e exercises  t tasks  q quit"
	controls = lipgloss.NewStyle().Foreground(lipgloss.Color("244")).Render(controls)

	return strings.Join([]string{
		header,
		"",
		"Phase: " + phase,
		"Time:  " + body,
		detail,
		"",
		exerciseBlock,
		"",
		tasksPanel,
		"",
		status,
		controls,
	}, "\n")
}

func (m model) viewConfig() string {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("210")).Render("Config")
	rows := []string{title, ""}

	rows = append(rows, m.renderConfigRow(0, "Focus minutes", m.configInputs[0].View()))
	rows = append(rows, m.renderConfigRow(1, "Break minutes", m.configInputs[1].View()))
	rows = append(rows, m.renderConfigRow(2, "Snooze minutes", m.configInputs[2].View()))
	rows = append(rows, m.renderConfigRow(3, "Notifications", boolLabel(m.draftCfg.NotificationsEnabled)))
	rows = append(rows, m.renderConfigRow(4, "Sound", boolLabel(m.draftCfg.SoundEnabled)))
	rows = append(rows, m.renderConfigRow(5, "Sound path", m.configInputs[5].View()))
	rows = append(rows, m.renderConfigRow(6, "Exercise mode", m.draftCfg.ExerciseMode))
	rows = append(rows, m.renderConfigRow(7, "Save and back", ""))

	help := "up/down select  enter edit/toggle  space toggle  esc back"
	help = lipgloss.NewStyle().Foreground(lipgloss.Color("244")).Render(help)
	rows = append(rows, "", help)

	if m.editing {
		rows = append(rows, lipgloss.NewStyle().Foreground(lipgloss.Color("178")).Render("Editing... enter to save, esc to cancel"))
	}

	return strings.Join(rows, "\n")
}

func (m model) viewExercises() string {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("210")).Render("Exercises")
	rows := []string{title, ""}

	if len(exercises.List) == 0 {
		rows = append(rows, "No exercises configured.", "", "esc to back")
		return strings.Join(rows, "\n")
	}

	visible := m.height - 6
	if visible < 1 {
		visible = 1
	}
	end := m.listOffset + visible
	if end > len(exercises.List) {
		end = len(exercises.List)
	}

	for i := m.listOffset; i < end; i++ {
		prefix := "  "
		if i == m.listIndex {
			prefix = "> "
		}
		rows = append(rows, fmt.Sprintf("%s%s", prefix, exercises.List[i].Name))
	}

	rows = append(rows, "", "esc to back")

	if len(exercises.List) > 0 {
		selected := exercises.List[m.listIndex]
		rows = append(rows, "", lipgloss.NewStyle().Bold(true).Render(selected.Name))
		for _, step := range selected.Steps {
			rows = append(rows, "- "+step)
		}
	}

	return strings.Join(rows, "\n")
}

func (m model) viewTasks() string {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("210")).Render("Today's Tasks")
	rows := []string{title, ""}
	flatRows := tasks.BuildRows(m.tasks)

	doneCount, pendingCount := tasks.Counts(m.tasks)
	rows = append(rows, fmt.Sprintf("Pending: %d  Done: %d", pendingCount, doneCount), "")

	if m.addingTask {
		label := "New main task"
		if m.addMode == "sub" {
			label = "New subtask"
		}
		if m.addMode == "ai" {
			label = "AI prompt"
		}
		inputBlock := lipgloss.NewStyle().
			Background(lipgloss.Color("236")).
			Foreground(lipgloss.Color("252")).
			Padding(0, 1).
			Render(m.taskInput.View())
		rows = append(rows, label+":", inputBlock, "")
	}
	if m.aiPending {
		rows = append(rows, lipgloss.NewStyle().Foreground(lipgloss.Color("178")).Render("Generating AI task plan..."), "")
	}

	if len(flatRows) == 0 {
		rows = append(rows, "No tasks yet. Press a to add your first main task.")
	} else {
		visible := m.height - 10
		if visible < 4 {
			visible = 4
		}
		end := m.tasksOffset + visible
		if end > len(flatRows) {
			end = len(flatRows)
		}

		for i := m.tasksOffset; i < end; i++ {
			row := flatRows[i]
			cursor := "  "
			if i == m.tasksIndex && !m.addingTask {
				cursor = "> "
			}
			checkbox := "[ ]"
			if row.Task.Done {
				checkbox = "[x]"
			}
			indent := ""
			if row.Depth == 1 {
				indent = "  - "
			}
			rows = append(rows, fmt.Sprintf("%s%s %s%s", cursor, checkbox, indent, row.Task.Title))
		}
	}

	help := "a main  A sub  g ai  p provider  v debug  enter/space toggle  d delete  up/down  esc back"
	rows = append(rows, "", lipgloss.NewStyle().Foreground(lipgloss.Color("244")).Render(help))

	if m.addingTask {
		hint := "Multiline enabled. ctrl+s save, enter newline, esc cancel"
		if m.addMode == "ai" {
			hint = "Describe your day goal. Multiline enabled. ctrl+s send to AI (" + m.aiProvider + "), esc cancel"
		}
		rows = append(rows, lipgloss.NewStyle().Foreground(lipgloss.Color("178")).Render(hint))
	}
	debugState := "off"
	if m.aiDebug {
		debugState = "on"
	}
	rows = append(rows, lipgloss.NewStyle().Foreground(lipgloss.Color("246")).Render("AI provider: "+m.aiProvider+"  debug: "+debugState))
	if m.statusMsg != "" {
		rows = append(rows, lipgloss.NewStyle().Foreground(lipgloss.Color("178")).Render(m.statusMsg))
	}
	if m.aiDebug && strings.TrimSpace(m.aiRawResponse) != "" {
		rawView := lipgloss.NewStyle().
			Background(lipgloss.Color("235")).
			Foreground(lipgloss.Color("252")).
			Padding(0, 1).
			Render(trimRawDebug(m.aiRawResponse, 1200))
		rows = append(rows, "", lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212")).Render("AI raw response"), rawView)
	}

	return strings.Join(rows, "\n")
}

func (m *model) clearTaskInput() {
	m.taskInput.SetValue("")
	m.taskInput.Placeholder = "Type here..."
	m.taskInput.Blur()
	m.addingTask = false
	m.addMode = ""
	m.aiPending = false
}
func (m *model) openTaskInput(mode string) tea.Cmd {
	m.addingTask = true
	m.addMode = mode
	m.aiPending = false
	m.aiRawResponse = ""
	m.taskInput.Reset()
	if mode == "ai" {
		m.taskInput.Placeholder = "Describe your day and constraints..."
	} else if mode == "sub" {
		m.taskInput.Placeholder = "Write subtask..."
	} else {
		m.taskInput.Placeholder = "Write main task..."
	}
	focusCmd := m.taskInput.Focus()
	return focusCmd
}

func (m *model) sanitizeTaskInput() {
	current := m.taskInput.Value()
	cleaned := ansiEscapePattern.ReplaceAllString(current, "")
	cleaned = oscFragmentPattern.ReplaceAllString(cleaned, "")
	cleaned = controlCharsPattern.ReplaceAllString(cleaned, "")
	cleaned = strings.TrimPrefix(cleaned, "]\\")
	if cleaned != current {
		m.taskInput.SetValue(cleaned)
	}
}

func (m model) clampTaskSelection(rows []tasks.Row) int {
	if len(rows) == 0 {
		return 0
	}
	if m.tasksIndex < 0 {
		return 0
	}
	if m.tasksIndex >= len(rows) {
		return len(rows) - 1
	}
	return m.tasksIndex
}

func (m model) generateAIPlanCmd(prompt string) tea.Cmd {
	return func() tea.Msg {
		if m.planner == nil || !m.planner.Enabled(m.aiProvider) {
			if m.aiProvider == "ollama" {
				return aiPlanMsg{err: fmt.Errorf("Ollama not configured or not running")}
			}
			return aiPlanMsg{err: fmt.Errorf("Gemini not configured: set gemini_api_key")}
		}
		plan, raw, err := m.planner.Plan(prompt, m.tasks, m.aiProvider)
		return aiPlanMsg{plan: plan, raw: raw, err: err}
	}
}

func (m model) renderConfigRow(idx int, label, value string) string {
	cursor := "  "
	if m.selected == idx {
		cursor = "> "
	}
	label = fmt.Sprintf("%-16s", label)
	return cursor + label + " " + value
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	minutes := int(d.Minutes())
	seconds := int(d.Seconds()) % 60
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}

func formatExercise(ex exercises.Exercise) string {
	if ex.Name == "" {
		return "Break: move gently and breathe"
	}
	lines := []string{lipgloss.NewStyle().Bold(true).Render(ex.Name)}
	for _, step := range ex.Steps {
		lines = append(lines, "- "+step)
	}
	return strings.Join(lines, "\n")
}

func boolLabel(value bool) string {
	if value {
		return "on"
	}
	return "off"
}

func trimRawDebug(value string, maxChars int) string {
	v := strings.TrimSpace(value)
	if maxChars < 1 || len(v) <= maxChars {
		return v
	}
	if maxChars < 16 {
		return v[:maxChars]
	}
	return v[:maxChars] + "\n... [truncated]"
}
