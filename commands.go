package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type sceneResult struct {
	Key    string `json:"key"`
	File   string `json:"file"`
	Bytes  int64  `json:"bytes"`
	Status string `json:"status"` // generated, skipped
}

type generateSummary struct {
	Complete bool          `json:"complete"`
	Scenes   []sceneResult `json:"scenes"`
}

// runGenerate implements `fishcli generate`. It creates the audio
// folder when missing, generates one file per scene, skips scenes whose
// text and settings did not change, and leaves a FISH_COMPLETE marker
// only when every scene succeeded.
func runGenerate(ctx context.Context, args []string, stdout *os.File) error {
	fs := flagSet("generate")
	storyboardPath := fs.String("storyboard", "storyboard.json", "storyboard file")
	audioDir := fs.String("audio-dir", "audio", "folder for the generated audio")
	force := fs.Bool("force", false, "regenerate every scene")
	only := fs.String("only", "", "generate only this scene key")
	envFile := fs.String("env-file", "", "file holding FISH_AUDIO_API_KEY")
	jsonOut := fs.Bool("json", false, "print a JSON summary instead of one line per scene")
	mix := fs.Bool("mix", false, "mix the scenes into voiceover_mix.wav and timeline.json after generating")
	mixOut := fs.String("mix-out", filepath.Join("assets", "voiceover_mix.wav"), "mix output file")
	mixTimeline := fs.String("mix-timeline", "timeline.json", "timeline output file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	board, err := loadStoryboard(*storyboardPath)
	if err != nil {
		return err
	}
	key, _, err := resolveKey(*envFile)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*audioDir, 0o755); err != nil {
		return fmt.Errorf("create audio folder %s: %w", *audioDir, err)
	}

	format := board.Format
	if format == "" {
		format = "wav"
	}
	language := board.Language
	if language == "" {
		language = "es-MX"
	}

	man := loadManifest(manifestPath(*audioDir))
	client := newFishClient(key)
	// deuda-tecnica: generacion secuencial, paralelizar solo si el tiempo por lote lo exige y la cuenta lo permite.
	results := make([]sceneResult, 0, len(board.Scenes))
	for _, sc := range board.Scenes {
		if *only != "" && sc.Key != *only {
			continue
		}
		model := sc.Model
		if model == "" {
			model = defaultModel
		}
		ref := sc.ReferenceID
		if ref == "" {
			ref = defaultReferenceID
		}
		outPath := filepath.Join(*audioDir, sc.Key+"."+format)
		hash := sceneHash(sc.Voice, model, ref, format)
		if !*force {
			if info, err := os.Stat(outPath); err == nil && info.Size() > minReusableBytes {
				if entry, ok := man.Scenes[sc.Key]; ok && entry.Hash == hash && entry.Bytes == info.Size() {
					results = append(results, sceneResult{Key: sc.Key, File: outPath, Bytes: info.Size(), Status: "skipped"})
					continue
				}
				if _, ok := man.Scenes[sc.Key]; !ok {
					// Audio from the old scripts, with no manifest: adopt
					// it instead of regenerating a file that is fine.
					man.Scenes[sc.Key] = manifestEntry{Hash: hash, Bytes: info.Size(), File: outPath}
					results = append(results, sceneResult{Key: sc.Key, File: outPath, Bytes: info.Size(), Status: "skipped"})
					continue
				}
			}
		}
		n, err := client.synthesize(ctx, ttsOptions{
			Text: sc.Voice, ReferenceID: ref, Model: model,
			Language: language, Format: format,
		}, outPath)
		if err != nil {
			// Keep the manifest current for the scenes already done,
			// but do not write FISH_COMPLETE: the run did not finish.
			_ = man.save(manifestPath(*audioDir))
			return fmt.Errorf("scene %q: %w", sc.Key, err)
		}
		man.Scenes[sc.Key] = manifestEntry{Hash: hash, Bytes: n, File: outPath}
		results = append(results, sceneResult{Key: sc.Key, File: outPath, Bytes: n, Status: "generated"})
	}
	if err := man.save(manifestPath(*audioDir)); err != nil {
		return fmt.Errorf("save manifest: %w", err)
	}
	if *only != "" && len(results) == 0 {
		return fmt.Errorf("no scene with key %q in %s", *only, *storyboardPath)
	}

	summary := generateSummary{Complete: true, Scenes: results}
	if *jsonOut {
		data, err := json.Marshal(summary)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, string(data))
	} else {
		for _, r := range results {
			fmt.Fprintf(stdout, "%s %s %s (%d bytes)\n", r.Status, r.Key, r.File, r.Bytes)
		}
		fmt.Fprintln(stdout, "FISH_COMPLETE")
	}
	if *mix {
		if _, err := mixAudio(board, *audioDir, *mixOut, *mixTimeline); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "mixed %s\n", *mixOut)
	}
	marker := fmt.Sprintf("FISH_COMPLETE %s\nscenes: %d\n", time.Now().Format(time.RFC3339), len(results))
	if err := os.WriteFile(filepath.Join(*audioDir, "FISH_COMPLETE"), []byte(marker), 0o644); err != nil {
		return fmt.Errorf("write FISH_COMPLETE: %w", err)
	}
	return nil
}

// runTTS implements `fishcli tts` for a single text.
func runTTS(ctx context.Context, args []string, stdout *os.File) error {
	fs := flagSet("tts")
	text := fs.String("text", "", "text to speak, exactly as pronounced")
	textFile := fs.String("text-file", "", "file holding the text to speak")
	out := fs.String("out", "", "output audio file")
	referenceID := fs.String("reference-id", "", "voice id (required unless a default was built in)")
	model := fs.String("model", "", "model (default: built-in)")
	language := fs.String("language", "es-MX", "language tag for normalization")
	format := fs.String("format", "mp3", "audio format: mp3, wav, pcm, opus")
	envFile := fs.String("env-file", "", "file holding FISH_AUDIO_API_KEY")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *textFile != "" {
		data, err := os.ReadFile(*textFile)
		if err != nil {
			return fmt.Errorf("read text file: %w", err)
		}
		*text = string(data)
	}
	*text = strings.TrimSpace(*text)
	if *text == "" {
		return fmt.Errorf("--text or --text-file is required")
	}
	if *out == "" {
		return fmt.Errorf("--out is required")
	}
	key, _, err := resolveKey(*envFile)
	if err != nil {
		return err
	}
	client := newFishClient(key)
	n, err := client.synthesize(ctx, ttsOptions{
		Text: *text, ReferenceID: *referenceID, Model: *model,
		Language: *language, Format: *format,
	}, *out)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "generated %s (%d bytes)\n", *out, n)
	return nil
}

// runDoctor implements `fishcli doctor`: offline checks only, no audio
// is generated and no request is sent to Fish Audio.
func runDoctor(args []string, stdout *os.File) error {
	fs := flagSet("doctor")
	storyboardPath := fs.String("storyboard", "storyboard.json", "storyboard file to check, when present")
	envFile := fs.String("env-file", "", "file holding FISH_AUDIO_API_KEY")
	if err := fs.Parse(args); err != nil {
		return err
	}
	key, source, err := resolveKey(*envFile)
	ok := true
	if err != nil {
		fmt.Fprintf(stdout, "key: missing\n")
		ok = false
	} else {
		fmt.Fprintf(stdout, "key: present (%s) %s\n", source, maskKey(key))
	}
	fmt.Fprintf(stdout, "model: %s\n", defaultModel)
	voice := defaultReferenceID
	if voice == "" {
		voice = "(sin voz por defecto)"
	}
	fmt.Fprintf(stdout, "voice: %s\n", voice)
	if _, err := os.Stat(*storyboardPath); err == nil {
		if _, err := loadStoryboard(*storyboardPath); err != nil {
			fmt.Fprintf(stdout, "storyboard: invalid: %s\n", err)
			ok = false
		} else {
			fmt.Fprintf(stdout, "storyboard: ok (%s)\n", *storyboardPath)
		}
	} else {
		fmt.Fprintf(stdout, "storyboard: not found (%s)\n", *storyboardPath)
	}
	if !ok {
		return fmt.Errorf("doctor found problems")
	}
	return nil
}
