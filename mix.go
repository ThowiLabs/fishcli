package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

// Pauses from the board: each scene lasts its voice plus a pause, the
// last voice plus a longer one. The mix wav and the timeline use the
// same numbers, so the picture and the voice stay in sync.
const (
	pauseBetween = 0.4
	pauseLast    = 1.0
)

type timelineEntry struct {
	Key           string  `json:"key"`
	File          string  `json:"file"`
	Start         float64 `json:"start"`
	Duration      float64 `json:"duration"`
	VoiceDuration float64 `json:"voiceDuration"`
}

type timelineFile struct {
	TotalDuration float64            `json:"totalDuration"`
	Scenes        []timelineEntry    `json:"scenes"`
	Durations     map[string]float64 `json:"durations"`
}

func roundMillis(v float64) float64 {
	return math.Round(v*1000) / 1000
}

// mixAudio joins the scene wavs in storyboard order with the board
// pauses, writes the mix wav and the timeline json, and returns the
// timeline. Scenes must all share sample rate and channels; mp3
// scenes cannot be mixed in pure Go, regenerate them as wav.
func mixAudio(board *storyboard, audioDir, outPath, timelinePath string) (*timelineFile, error) {
	var mixed []float64
	var rate, channels int
	entries := make([]timelineEntry, 0, len(board.Scenes))
	durations := make(map[string]float64, len(board.Scenes))
	start := 0.0
	for i, sc := range board.Scenes {
		format := board.Format
		if format == "" {
			format = "wav"
		}
		if format != "wav" {
			return nil, fmt.Errorf("scene %q: mix needs wav scenes, regenerate with format wav (got %s)", sc.Key, format)
		}
		scenePath := filepath.Join(audioDir, sc.Key+".wav")
		audio, err := readWav(scenePath)
		if err != nil {
			return nil, err
		}
		if rate == 0 {
			rate, channels = audio.sampleRate, audio.channels
		} else if audio.sampleRate != rate || audio.channels != channels {
			return nil, fmt.Errorf("scene %q: sample rate %d/channels %d do not match %d/%d of the first scene", sc.Key, audio.sampleRate, audio.channels, rate, channels)
		}
		pause := pauseBetween
		if i == len(board.Scenes)-1 {
			pause = pauseLast
		}
		voice := audio.durationSeconds()
		duration := voice + pause
		entries = append(entries, timelineEntry{
			Key: sc.Key, File: scenePath,
			Start: roundMillis(start), Duration: roundMillis(duration),
			VoiceDuration: roundMillis(voice),
		})
		durations[sc.Key] = roundMillis(duration)
		mixed = append(mixed, audio.samples...)
		mixed = append(mixed, make([]float64, int(math.Round(pause*float64(rate)))*channels)...)
		start += duration
	}
	if err := writeWav(outPath, &wavAudio{sampleRate: rate, channels: channels, samples: mixed}); err != nil {
		return nil, err
	}
	timeline := &timelineFile{TotalDuration: roundMillis(start), Scenes: entries, Durations: durations}
	data, err := json.MarshalIndent(timeline, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(timelinePath, append(data, '\n'), 0o644); err != nil {
		return nil, fmt.Errorf("write timeline %s: %w", timelinePath, err)
	}
	return timeline, nil
}

// runMix implements `fishcli mix`: mix existing scene wavs without
// calling Fish Audio, so no API key is needed.
func runMix(args []string, stdout *os.File) error {
	fs := flagSet("mix")
	storyboardPath := fs.String("storyboard", "storyboard.json", "storyboard file")
	audioDir := fs.String("audio-dir", "audio", "folder with the scene audio")
	out := fs.String("out", filepath.Join("assets", "voiceover_mix.wav"), "mix output file")
	timelinePath := fs.String("timeline", "timeline.json", "timeline output file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	board, err := loadStoryboard(*storyboardPath)
	if err != nil {
		return err
	}
	timeline, err := mixAudio(board, *audioDir, *out, *timelinePath)
	if err != nil {
		return err
	}
	for _, e := range timeline.Scenes {
		fmt.Fprintf(stdout, "%s start %.3f duration %.3f (voice %.3f) %s\n", e.Key, e.Start, e.Duration, e.VoiceDuration, e.File)
	}
	fmt.Fprintf(stdout, "mixed %s total %.3f seconds\n", *out, timeline.TotalDuration)
	return nil
}
