package sound

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
)

type Player struct {
	soundPath string
	cmdName   string
}

func New(soundPath string) (*Player, error) {
	path := soundPath
	if path == "" {
		var err error
		path, err = ensureDefaultSound()
		if err != nil {
			return nil, err
		}
	}

	cmdName, err := chooseCommand()
	if err != nil {
		return nil, err
	}

	return &Player{soundPath: path, cmdName: cmdName}, nil
}

func (p *Player) Play() error {
	if p == nil {
		return nil
	}

	cmd := exec.Command(p.cmdName, p.soundPath)
	return cmd.Start()
}

func chooseCommand() (string, error) {
	if path, err := exec.LookPath("paplay"); err == nil {
		return path, nil
	}
	if path, err := exec.LookPath("aplay"); err == nil {
		return path, nil
	}
	return "", errors.New("no audio command found (paplay/aplay)")
}

func ensureDefaultSound() (string, error) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cacheDir, "focus-timer")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	path := filepath.Join(dir, "chime.wav")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}

	data := generateToneWav(440.0, 0.18, 44100)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}

	return path, nil
}

func generateToneWav(freqHz, seconds float64, sampleRate int) []byte {
	sampleCount := int(float64(sampleRate) * seconds)
	buf := &bytes.Buffer{}

	// WAV header
	_ = binary.Write(buf, binary.LittleEndian, [4]byte{'R', 'I', 'F', 'F'})
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+sampleCount*2))
	_ = binary.Write(buf, binary.LittleEndian, [4]byte{'W', 'A', 'V', 'E'})
	_ = binary.Write(buf, binary.LittleEndian, [4]byte{'f', 'm', 't', ' '})
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))
	_ = binary.Write(buf, binary.LittleEndian, [4]byte{'d', 'a', 't', 'a'})
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleCount*2))

	amplitude := 0.35
	for i := 0; i < sampleCount; i++ {
		t := float64(i) / float64(sampleRate)
		decay := math.Exp(-3.0 * t / seconds)
		tone := math.Sin(2*math.Pi*freqHz*t) + 0.6*math.Sin(2*math.Pi*(freqHz*2)*t)
		sample := tone * decay * amplitude
		value := int16(sample * 32767)
		_ = binary.Write(buf, binary.LittleEndian, value)
	}

	return buf.Bytes()
}
