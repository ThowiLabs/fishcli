package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A storyboard is the per-video script editors already use. The voice
// text ("voice") is phonetic Spanish, exactly as pronounced, and is
// different from the text shown on screen. Fields accept the spellings
// already in use: tts_engine/model, scenes/escenas, voice/text.
type storyboard struct {
	Model       string  `json:"-"`
	ReferenceID string  `json:"-"`
	Language    string  `json:"-"`
	Format      string  `json:"-"`
	Scenes      []scene `json:"-"`
}

type scene struct {
	Key         string
	Voice       string
	ReferenceID string
	Model       string
}

func (s *scene) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	str := func(names ...string) string {
		for _, name := range names {
			if v, ok := raw[name]; ok {
				var out string
				if err := json.Unmarshal(v, &out); err == nil {
					return out
				}
			}
		}
		return ""
	}
	s.Key = str("key", "id", "name")
	s.Voice = str("voice", "text", "narration", "texto")
	s.ReferenceID = str("reference_id", "referenceId")
	s.Model = str("model", "tts_engine")
	return nil
}

func (b *storyboard) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	str := func(names ...string) string {
		for _, name := range names {
			if v, ok := raw[name]; ok {
				var out string
				if err := json.Unmarshal(v, &out); err == nil {
					return out
				}
			}
		}
		return ""
	}
	b.Model = str("tts_engine", "model")
	b.ReferenceID = str("reference_id", "referenceId")
	b.Language = str("language")
	b.Format = str("format")
	for _, name := range []string{"scenes", "escenas"} {
		if v, ok := raw[name]; ok {
			var scenes []scene
			if err := json.Unmarshal(v, &scenes); err != nil {
				return fmt.Errorf("scenes: %w", err)
			}
			b.Scenes = scenes
			break
		}
	}
	return nil
}

func loadStoryboard(path string) (*storyboard, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read storyboard %s: %w", path, err)
	}
	var board storyboard
	if err := json.Unmarshal(data, &board); err != nil {
		return nil, fmt.Errorf("parse storyboard %s: %w", path, err)
	}
	if len(board.Scenes) == 0 {
		return nil, fmt.Errorf("storyboard %s has no scenes", path)
	}
	seen := make(map[string]bool, len(board.Scenes))
	for i := range board.Scenes {
		sc := &board.Scenes[i]
		if sc.Key == "" {
			sc.Key = fmt.Sprintf("escena-%02d", i+1)
		}
		if !validSceneKey(sc.Key) {
			return nil, fmt.Errorf("storyboard %s: scene key %q is invalid (use letters, digits, dot, hyphen, underscore)", path, sc.Key)
		}
		if seen[sc.Key] {
			return nil, fmt.Errorf("storyboard %s has duplicate scene key %q", path, sc.Key)
		}
		seen[sc.Key] = true
		if strings.TrimSpace(sc.Voice) == "" {
			return nil, fmt.Errorf("storyboard %s: scene %q has no voice text", path, sc.Key)
		}
		if sc.ReferenceID == "" {
			sc.ReferenceID = board.ReferenceID
		}
		if sc.Model == "" {
			sc.Model = board.Model
		}
	}
	return &board, nil
}

// sceneHash identifies the exact synthesis for a scene. A scene is
// skipped only when its hash, file and size all still match.
func sceneHash(text, model, referenceID, format string) string {
	sum := sha256.Sum256([]byte(text + "\n" + model + "\n" + referenceID + "\n" + format))
	return hex.EncodeToString(sum[:])
}

// A manifest records the hash of the audio already on disk, so a scene
// is not regenerated when nothing changed. It lives next to the audio
// and holds no key and no voice text.
type manifest struct {
	Scenes map[string]manifestEntry `json:"scenes"`
}

type manifestEntry struct {
	Hash  string `json:"hash"`
	Bytes int64  `json:"bytes"`
	File  string `json:"file"`
}

const minReusableBytes = 3000 // the old scripts reused mp3s over 3000 bytes

func loadManifest(path string) *manifest {
	data, err := os.ReadFile(path)
	if err != nil {
		return &manifest{Scenes: map[string]manifestEntry{}}
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil || m.Scenes == nil {
		return &manifest{Scenes: map[string]manifestEntry{}}
	}
	return &m
}

func (m *manifest) save(path string) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func manifestPath(audioDir string) string {
	return filepath.Join(audioDir, ".fishcli-manifest.json")
}

// validSceneKey rejects keys that could escape the audio folder when
// used as a file name: no separators, no leading dot, no "..".
func validSceneKey(key string) bool {
	if key == "" || strings.HasPrefix(key, ".") || strings.Contains(key, "..") {
		return false
	}
	for _, r := range key {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}
