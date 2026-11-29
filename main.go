// fishcli generates speech with the Fish Audio API from a storyboard.json
// or from a single text, replacing the per-project fish_generate.py scripts.
//
// The API key is never written in this source code. It is either read from
// the FISH_AUDIO_API_KEY environment variable (or an --env-file), or baked
// into the binary at compile time by whoever builds it, with:
//
//	go build -ldflags "-X main.embeddedAPIKey=<key>"
//
// A binary that carries a baked-in key gives that key to anyone who can
// read the binary. Distribute such binaries only privately, use a key
// created only for this, and revoke it when it must stop working.
//
// The voice text is used exactly as written: it is phonetic Spanish, as
// pronounced, and must not be "corrected". The API is told not to
// normalize it, so numbers and words stay as the editor wrote them.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

// Build-time variables. Set with -ldflags at build time; the defaults for
// built-in defaults. Override them at build time. embeddedAPIKey
// stays empty in source control on purpose.
var (
	version            = "0.1.0"
	embeddedAPIKey     = ""
	defaultModel       = "s2.1-pro-free"
	defaultReferenceID = ""
)

const defaultAPIBase = "https://api.fish.audio"

// apiKeySource describes where the key came from, without its value.
type apiKeySource string

const (
	keySourceEnv      apiKeySource = "environment"
	keySourceEnvFile  apiKeySource = "env-file"
	keySourceEmbedded apiKeySource = "embedded"
	keySourceMissing  apiKeySource = "none"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "fishcli:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr *os.File) error {
	if len(args) == 0 {
		usage(stderr)
		return fmt.Errorf("missing command")
	}
	switch args[0] {
	case "generate":
		return runGenerate(ctx, args[1:], stdout)
	case "mix":
		return runMix(args[1:], stdout)
	case "voices":
		return runVoices(ctx, args[1:], stdout)
	case "tts":
		return runTTS(ctx, args[1:], stdout)
	case "doctor":
		return runDoctor(args[1:], stdout)
	case "version", "--version", "-version":
		voice := defaultReferenceID
		if voice == "" {
			voice = "(sin voz por defecto)"
		}
		fmt.Fprintf(stdout, "fishcli %s (model %s, voice %s)\n", version, defaultModel, voice)
		return nil
	case "help", "--help", "-h":
		usage(stdout)
		return nil
	default:
		usage(stderr)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func usage(w *os.File) {
	fmt.Fprintln(w, "fishcli - generate speech with Fish Audio from a storyboard or a single text")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  fishcli generate [--storyboard storyboard.json] [--audio-dir audio] [--force] [--only key] [--json] [--mix]")
	fmt.Fprintln(w, "  fishcli mix [--storyboard storyboard.json] [--audio-dir audio]")
	fmt.Fprintln(w, "  fishcli voices [--search texto] [--json] [--all]")
	fmt.Fprintln(w, "  fishcli tts --text \"...\" --out voice.mp3")
	fmt.Fprintln(w, "  fishcli doctor [--storyboard storyboard.json]")
	fmt.Fprintln(w, "  fishcli version")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "The API key comes from FISH_AUDIO_API_KEY or FISH_AUDIO_TOKEN, from --env-file, or baked")
	fmt.Fprintln(w, "into the binary at build time. It is never printed.")
}

// resolveKey returns the API key and where it came from. envFile, when
// non-empty, is read only for the FISH_AUDIO_API_KEY line. The returned
// key must never be printed or logged.
func resolveKey(envFile string) (string, apiKeySource, error) {
	if key := strings.TrimSpace(os.Getenv("FISH_AUDIO_API_KEY")); key != "" {
		return key, keySourceEnv, nil
	}
	if key := strings.TrimSpace(os.Getenv("FISH_AUDIO_TOKEN")); key != "" {
		return key, keySourceEnv, nil
	}
	if envFile != "" {
		key, err := readKeyFromEnvFile(envFile)
		if err != nil {
			return "", keySourceMissing, err
		}
		if key != "" {
			return key, keySourceEnvFile, nil
		}
	}
	if strings.TrimSpace(embeddedAPIKey) != "" {
		return embeddedAPIKey, keySourceEmbedded, nil
	}
	return "", keySourceMissing, fmt.Errorf("no Fish Audio API key: set FISH_AUDIO_API_KEY or FISH_AUDIO_TOKEN, use --env-file, or build with a baked-in key")
}

func readKeyFromEnvFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read env file %s: %w", path, err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(name) != "FISH_AUDIO_API_KEY" && strings.TrimSpace(name) != "FISH_AUDIO_TOKEN" {
			continue
		}
		value = strings.TrimSpace(value)
		value = strings.Trim(value, `"'`)
		return value, nil
	}
	return "", nil
}

// maskKey shows only the last 4 characters of a key, for diagnostics.
func maskKey(key string) string {
	if len(key) <= 4 {
		return "••••"
	}
	return "••••" + key[len(key)-4:]
}

// apiBase returns the API base URL, overridable for tests only.
func apiBase() string {
	if base := strings.TrimSpace(os.Getenv("FISH_AUDIO_API_URL")); base != "" {
		return strings.TrimRight(base, "/")
	}
	return defaultAPIBase
}

// flagSet builds a flag set that writes its errors to stderr and stops
// the command on a parse error.
func flagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}
