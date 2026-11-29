package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func fixtureWav(t *testing.T, path string, rate, seconds int) {
	t.Helper()
	samples := make([]float64, rate*seconds)
	for i := range samples {
		samples[i] = 0.5 * math.Sin(float64(i))
	}
	if err := writeWav(path, &wavAudio{sampleRate: rate, channels: 1, samples: samples}); err != nil {
		t.Fatal(err)
	}
}

func TestWavRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.wav")
	fixtureWav(t, path, 8000, 2)
	audio, err := readWav(path)
	if err != nil {
		t.Fatal(err)
	}
	if audio.sampleRate != 8000 || audio.channels != 1 {
		t.Fatalf("header = %d Hz %d ch", audio.sampleRate, audio.channels)
	}
	if audio.durationSeconds() != 2 {
		t.Fatalf("duration = %v, want 2", audio.durationSeconds())
	}
	if math.Abs(audio.samples[100]-0.5*math.Sin(100)) > 0.001 {
		t.Fatalf("sample drift: %v", audio.samples[100])
	}
}

func TestReadWavRejectsGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.wav")
	if err := os.WriteFile(path, []byte("not a wav file at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readWav(path); err == nil {
		t.Fatal("garbage must fail")
	}
}

func TestMixAudioDurations(t *testing.T) {
	dir := t.TempDir()
	audioDir := filepath.Join(dir, "audio")
	if err := os.MkdirAll(audioDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fixtureWav(t, filepath.Join(audioDir, "escena-01.wav"), 8000, 1)
	fixtureWav(t, filepath.Join(audioDir, "escena-02.wav"), 8000, 2)
	sbPath := filepath.Join(dir, "storyboard.json")
	if err := os.WriteFile(sbPath, []byte(`{"scenes":[{"key":"escena-01","voice":"uno"},{"key":"escena-02","voice":"dos"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	board, err := loadStoryboard(sbPath)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "assets", "voiceover_mix.wav")
	timelinePath := filepath.Join(dir, "timeline.json")
	timeline, err := mixAudio(board, audioDir, out, timelinePath)
	if err != nil {
		t.Fatal(err)
	}
	// 1s + 0.4, 2s + 1.0 = 4.4 total.
	if timeline.TotalDuration != 4.4 {
		t.Fatalf("total = %v, want 4.4", timeline.TotalDuration)
	}
	if len(timeline.Scenes) != 2 || timeline.Scenes[0].Duration != 1.4 || timeline.Scenes[1].Duration != 3.0 {
		t.Fatalf("scenes = %+v", timeline.Scenes)
	}
	if timeline.Scenes[1].Start != 1.4 || timeline.Durations["escena-02"] != 3.0 {
		t.Fatalf("starts/durations = %+v %+v", timeline.Scenes, timeline.Durations)
	}
	mixed, err := readWav(out)
	if err != nil {
		t.Fatal(err)
	}
	if mixed.durationSeconds() != 4.4 {
		t.Fatalf("mix duration = %v, want 4.4", mixed.durationSeconds())
	}
	if _, err := os.Stat(timelinePath); err != nil {
		t.Fatalf("timeline missing: %v", err)
	}
}

func TestMixAudioRejectsMP3AndMismatchedRate(t *testing.T) {
	dir := t.TempDir()
	audioDir := filepath.Join(dir, "audio")
	if err := os.MkdirAll(audioDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fixtureWav(t, filepath.Join(audioDir, "a.wav"), 8000, 1)
	fixtureWav(t, filepath.Join(audioDir, "b.wav"), 16000, 1)
	sbPath := filepath.Join(dir, "storyboard.json")
	if err := os.WriteFile(sbPath, []byte(`{"scenes":[{"key":"a","voice":"uno"},{"key":"b","voice":"dos"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	board, err := loadStoryboard(sbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mixAudio(board, audioDir, filepath.Join(dir, "mix.wav"), filepath.Join(dir, "timeline.json")); err == nil {
		t.Fatal("mismatched sample rates must fail")
	}
	board.Format = "mp3"
	if _, err := mixAudio(board, audioDir, filepath.Join(dir, "mix.wav"), filepath.Join(dir, "timeline.json")); err == nil {
		t.Fatal("mp3 scenes must fail")
	}
}
