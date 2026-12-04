package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Volume holds raw PulseAudio volume values, one per channel, in channel-map order.
type Volume []uint32

func (v Volume) isZero() bool {
	for _, c := range v {
		if c != 0 {
			return false
		}
	}
	return true
}

func (v Volume) String() string {
	parts := make([]string, len(v))
	for i, c := range v {
		parts[i] = fmt.Sprintf("%d%%", (uint64(c)*100+32768)/65536)
	}
	return strings.Join(parts, "/")
}

// Mic is a capture source (monitor sources of outputs are excluded).
type Mic struct {
	Name        string
	Description string
	Volume      Volume
}

type pactlSource struct {
	Name          string `json:"name"`
	Description   string `json:"description"`
	ChannelMap    string `json:"channel_map"`
	MonitorSource string `json:"monitor_source"`
	Volume        map[string]struct {
		Value uint32 `json:"value"`
	} `json:"volume"`
}

// listMics returns every non-monitor source with its current volume.
func listMics() ([]Mic, error) {
	out, err := exec.Command("pactl", "-f", "json", "list", "sources").Output()
	if err != nil {
		return nil, fmt.Errorf("pactl list sources: %w", err)
	}
	var sources []pactlSource
	if err := json.Unmarshal(out, &sources); err != nil {
		return nil, fmt.Errorf("parsing pactl output: %w", err)
	}
	var mics []Mic
	for _, s := range sources {
		if s.MonitorSource != "" || strings.HasSuffix(s.Name, ".monitor") {
			continue
		}
		var vol Volume
		for _, ch := range strings.Split(s.ChannelMap, ",") {
			c, ok := s.Volume[ch]
			if !ok {
				vol = nil
				break
			}
			vol = append(vol, c.Value)
		}
		if vol == nil { // unexpected format: fall back to a single value for all channels
			for _, c := range s.Volume {
				vol = Volume{c.Value}
				break
			}
		}
		if vol == nil {
			continue
		}
		mics = append(mics, Mic{Name: s.Name, Description: s.Description, Volume: vol})
	}
	return mics, nil
}

// setVolume applies vol to the named source. A zero volume is applied to all channels.
func setVolume(name string, vol Volume) error {
	args := []string{"set-source-volume", name}
	for _, c := range vol {
		args = append(args, strconv.FormatUint(uint64(c), 10))
	}
	if out, err := exec.Command("pactl", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("pactl set-source-volume %s: %v: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func zeroVolume(n int) Volume { return make(Volume, n) }

// ---- persisted state (so volumes can be recovered after a crash) ----

func stateDir() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "ptt")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "ptt")
}

func statePath() string { return filepath.Join(stateDir(), "volumes.json") }

func loadState() (map[string]Volume, error) {
	data, err := os.ReadFile(statePath())
	if err != nil {
		return nil, err
	}
	saved := map[string]Volume{}
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, err
	}
	return saved, nil
}

func saveState(saved map[string]Volume) error {
	if err := os.MkdirAll(stateDir(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(saved, "", "  ")
	if err != nil {
		return err
	}
	tmp := statePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, statePath())
}

func removeState() { os.Remove(statePath()) }
