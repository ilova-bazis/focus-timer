package daemon

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"focus-timer/internal/config"
	"focus-timer/internal/exercises"
	"focus-timer/internal/ipc"
	"focus-timer/internal/notify"
	"focus-timer/internal/sound"
	"focus-timer/internal/status"
)

type runner struct {
	mu          sync.Mutex
	cfg         config.Config
	phase       string
	remaining   time.Duration
	activeEndAt time.Time
	running     bool
	exerciseIdx int
	notify      *notify.Notifier
	soundPlayer *sound.Player
}

func Run(cfg config.Config) error {
	r := runner{
		cfg:         cfg,
		phase:       "Focus",
		remaining:   time.Duration(cfg.FocusMinutes) * time.Minute,
		running:     true,
		exerciseIdx: -1,
		notify:      notify.New("focus-timer"),
	}

	if cfg.SoundEnabled {
		player, err := sound.New(cfg.SoundPath)
		if err == nil {
			r.soundPlayer = player
		}
	}

	r.activeEndAt = time.Now().Add(r.remaining)
	r.writeStatus(r.snapshotStatus(""))

	if err := r.startServer(); err != nil {
		return err
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for range ticker.C {
		r.mu.Lock()
		if !r.running {
			r.mu.Unlock()
			continue
		}
		remaining := time.Until(r.activeEndAt)
		if remaining <= 0 {
			r.mu.Unlock()
			r.transition()
			continue
		}
		r.remaining = remaining
		r.mu.Unlock()
		r.writeStatus(r.snapshotStatus(""))
	}

	return nil
}

func (r *runner) transition() {
	if r.phase == "Focus" {
		r.enterBreak()
		return
	}
	r.enterFocus()
}

func (r *runner) enterFocus() {
	r.mu.Lock()
	r.phase = "Focus"
	r.remaining = time.Duration(r.cfg.FocusMinutes) * time.Minute
	r.activeEndAt = time.Now().Add(r.remaining)
	notifyEnabled := r.cfg.NotificationsEnabled
	soundEnabled := r.cfg.SoundEnabled
	player := r.soundPlayer
	r.mu.Unlock()

	if notifyEnabled {
		_ = r.notify.Send("Focus", "Back to focus")
	}
	if player != nil && soundEnabled {
		_ = player.Play()
	}
	r.writeStatus(r.snapshotStatus(""))
}

func (r *runner) enterBreak() {
	r.mu.Lock()
	r.phase = "Break"
	r.remaining = time.Duration(r.cfg.BreakMinutes) * time.Minute
	r.activeEndAt = time.Now().Add(r.remaining)
	ex := r.nextExercise()
	notifyEnabled := r.cfg.NotificationsEnabled
	soundEnabled := r.cfg.SoundEnabled
	player := r.soundPlayer
	r.mu.Unlock()

	if notifyEnabled {
		_ = r.notify.Send("Break", formatExercise(ex))
	}
	if player != nil && soundEnabled {
		_ = player.Play()
	}
	r.writeStatus(r.snapshotStatus(ex.Name))
}

func (r *runner) nextExercise() exercises.Exercise {
	if len(exercises.List) == 0 {
		return exercises.Exercise{Name: "Take a gentle walk", Steps: []string{"Move slowly and breathe"}}
	}

	if r.cfg.ExerciseMode == "random" {
		idx := time.Now().UnixNano() % int64(len(exercises.List))
		r.exerciseIdx = int(idx)
		return exercises.List[r.exerciseIdx]
	}

	r.exerciseIdx = (r.exerciseIdx + 1) % len(exercises.List)
	return exercises.List[r.exerciseIdx]
}

func (r *runner) writeStatus(s status.Status) {
	_ = status.Write(s)
}

func (r *runner) startServer() error {
	path, err := ipc.SocketPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	_ = os.Remove(path)
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}

	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				continue
			}
			go r.handleConn(conn)
		}
	}()

	return nil
}

func (r *runner) handleConn(conn net.Conn) {
	defer conn.Close()
	decoder := json.NewDecoder(conn)
	var cmd ipc.Command
	if err := decoder.Decode(&cmd); err != nil {
		_ = json.NewEncoder(conn).Encode(ipc.Response{Error: err.Error()})
		return
	}

	resp := r.handleCommand(cmd)
	_ = json.NewEncoder(conn).Encode(resp)
}

func (r *runner) handleCommand(cmd ipc.Command) ipc.Response {
	switch cmd.Action {
	case "status":
		return r.currentResponse()
	case "pause":
		r.pause()
	case "resume":
		r.resume()
	case "reset":
		r.reset()
	case "skip":
		r.transition()
	case "snooze":
		r.snooze()
	case "get_config":
		resp := r.currentResponse()
		resp.Config = &r.cfg
		return resp
	case "set_config":
		if cmd.Config == nil {
			return ipc.Response{Error: "missing config"}
		}
		if err := r.applyConfig(*cmd.Config); err != nil {
			return ipc.Response{Error: err.Error()}
		}
		resp := r.currentResponse()
		resp.Config = &r.cfg
		return resp
	default:
		return ipc.Response{Error: "unknown command"}
	}

	return r.currentResponse()
}

func (r *runner) currentResponse() ipc.Response {
	r.mu.Lock()
	cfg := r.cfg
	r.mu.Unlock()
	return ipc.Response{Status: r.snapshotStatus(""), Config: &cfg}
}

func (r *runner) pause() {
	r.mu.Lock()
	if !r.running {
		r.mu.Unlock()
		return
	}
	r.running = false
	r.remaining = time.Until(r.activeEndAt)
	r.mu.Unlock()
	r.writeStatus(r.snapshotStatus(""))
}

func (r *runner) resume() {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return
	}
	r.running = true
	r.activeEndAt = time.Now().Add(r.remaining)
	r.mu.Unlock()
	r.writeStatus(r.snapshotStatus(""))
}

func (r *runner) reset() {
	r.mu.Lock()
	r.running = false
	r.phase = "Focus"
	r.remaining = time.Duration(r.cfg.FocusMinutes) * time.Minute
	r.activeEndAt = time.Now().Add(r.remaining)
	r.mu.Unlock()
	r.writeStatus(r.snapshotStatus(""))
}

func (r *runner) snooze() {
	r.mu.Lock()
	if !r.running {
		r.mu.Unlock()
		return
	}
	extra := time.Duration(r.cfg.SnoozeMinutes) * time.Minute
	r.remaining += extra
	r.activeEndAt = time.Now().Add(r.remaining)
	r.mu.Unlock()
	r.writeStatus(r.snapshotStatus(""))
}

func (r *runner) snapshotStatus(exerciseOverride string) status.Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	exercise := exerciseOverride
	if exercise == "" && r.phase == "Break" && r.exerciseIdx >= 0 && r.exerciseIdx < len(exercises.List) {
		exercise = exercises.List[r.exerciseIdx].Name
	}
	return status.Status{
		Phase:            r.phase,
		RemainingSeconds: int(r.remaining.Seconds()),
		Running:          r.running,
		Exercise:         exercise,
		UpdatedAt:        time.Now().Format(time.RFC3339),
	}
}

func (r *runner) applyConfig(cfg config.Config) error {
	if cfg.FocusMinutes <= 0 || cfg.BreakMinutes <= 0 || cfg.SnoozeMinutes <= 0 {
		return os.ErrInvalid
	}
	r.mu.Lock()
	r.cfg = cfg
	if !r.running {
		if r.phase == "Focus" {
			r.remaining = time.Duration(r.cfg.FocusMinutes) * time.Minute
			r.activeEndAt = time.Now().Add(r.remaining)
		} else if r.phase == "Break" {
			r.remaining = time.Duration(r.cfg.BreakMinutes) * time.Minute
			r.activeEndAt = time.Now().Add(r.remaining)
		}
	}
	r.mu.Unlock()

	if err := config.Save(cfg); err != nil {
		return err
	}
	if r.cfg.SoundEnabled {
		player, err := sound.New(r.cfg.SoundPath)
		if err == nil {
			r.soundPlayer = player
		}
	} else {
		r.soundPlayer = nil
	}
	return nil
}

func formatExercise(ex exercises.Exercise) string {
	if ex.Name == "" {
		return "Time to stretch"
	}
	if len(ex.Steps) == 0 {
		return ex.Name
	}
	msg := ex.Name
	for _, step := range ex.Steps {
		msg += "\n" + step
	}
	return msg
}
