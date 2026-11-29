package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const testKey = "test-key-1234abcd"

// fakeAudio returns more than 3000 bytes, like a real mp3 would.
func fakeAudio() []byte {
	buf := make([]byte, 4000)
	for i := range buf {
		buf[i] = byte('a' + i%26)
	}
	return buf
}

type mockServer struct {
	server  *httptest.Server
	calls   atomic.Int32
	lastReq map[string]any
	lastKey string
	lastMod string
}

func newMockServer(t *testing.T) *mockServer {
	m := &mockServer{lastReq: map[string]any{}}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.calls.Add(1)
		m.lastKey = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		m.lastMod = r.Header.Get("model")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		m.lastReq = body
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(fakeAudio())
	}))
	t.Cleanup(m.server.Close)
	return m
}

func writeStoryboard(t *testing.T, dir string, content string) string {
	t.Helper()
	path := filepath.Join(dir, "storyboard.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func runInDir(t *testing.T, dir string, fn func() error) error {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()
	return fn()
}

func TestGenerateSkipsUnchangedAndForces(t *testing.T) {
	mock := newMockServer(t)
	t.Setenv("FISH_AUDIO_API_URL", mock.server.URL)
	t.Setenv("FISH_AUDIO_API_KEY", testKey)

	dir := t.TempDir()
	sb := writeStoryboard(t, dir, `{"tts_engine":"s2.1-pro-free","reference_id":"voice-1","scenes":[{"key":"escena-01","voice":"Hola gueinte"},{"key":"escena-02","voice":"Segunda escena"}]}`)

	out := os.Stdout
	err := runInDir(t, dir, func() error {
		return runGenerate(context.Background(), []string{"--storyboard", sb, "--audio-dir", "audio"}, out)
	})
	if err != nil {
		t.Fatal(err)
	}
	if mock.calls.Load() != 2 {
		t.Fatalf("first run: got %d calls, want 2", mock.calls.Load())
	}
	if mock.lastReq["text"] != "Segunda escena" {
		t.Fatalf("text sent = %v, want the phonetic text verbatim", mock.lastReq["text"])
	}
	if mock.lastReq["normalize"] != false {
		t.Fatalf("normalize = %v, want false", mock.lastReq["normalize"])
	}
	if mock.lastKey != testKey {
		t.Fatalf("key sent does not match the test key")
	}
	if mock.lastMod != "s2.1-pro-free" {
		t.Fatalf("model header = %q, want s2.1-pro-free", mock.lastMod)
	}
	if _, err := os.Stat(filepath.Join(dir, "audio", "FISH_COMPLETE")); err != nil {
		t.Fatalf("FISH_COMPLETE missing: %v", err)
	}

	// Second run: nothing changed, no new calls.
	before := mock.calls.Load()
	if err := runInDir(t, dir, func() error {
		return runGenerate(context.Background(), []string{"--storyboard", sb, "--audio-dir", "audio"}, os.Stdout)
	}); err != nil {
		t.Fatal(err)
	}
	if mock.calls.Load() != before {
		t.Fatalf("second run made %d new calls, want 0", mock.calls.Load()-before)
	}

	// Force: both scenes regenerate.
	if err := runInDir(t, dir, func() error {
		return runGenerate(context.Background(), []string{"--storyboard", sb, "--audio-dir", "audio", "--force"}, os.Stdout)
	}); err != nil {
		t.Fatal(err)
	}
	if mock.calls.Load() != before+2 {
		t.Fatalf("forced run: got %d calls, want 2", mock.calls.Load()-before)
	}
}

func TestGenerateOnlyAndChangedScene(t *testing.T) {
	mock := newMockServer(t)
	t.Setenv("FISH_AUDIO_API_URL", mock.server.URL)
	t.Setenv("FISH_AUDIO_API_KEY", testKey)

	dir := t.TempDir()
	sb := writeStoryboard(t, dir, `{"reference_id":"voice-1","scenes":[{"key":"a","voice":"uno"},{"key":"b","voice":"dos"}]}`)
	run := func(args ...string) error {
		return runInDir(t, dir, func() error {
			return runGenerate(context.Background(), append([]string{"--storyboard", sb, "--audio-dir", "audio"}, args...), os.Stdout)
		})
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if mock.calls.Load() != 2 {
		t.Fatalf("got %d calls, want 2", mock.calls.Load())
	}
	// Only one scene, and it did not change: no call.
	if err := run("--only", "a"); err != nil {
		t.Fatal(err)
	}
	if mock.calls.Load() != 2 {
		t.Fatalf("only-unchanged made calls, got %d want 2", mock.calls.Load())
	}
	// Change scene b's text: only b regenerates.
	sb = writeStoryboard(t, dir, `{"reference_id":"voice-1","scenes":[{"key":"a","voice":"uno"},{"key":"b","voice":"dos cambiado"}]}`)
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if mock.calls.Load() != 3 {
		t.Fatalf("changed scene: got %d calls, want 3", mock.calls.Load())
	}
	if mock.lastReq["text"] != "dos cambiado" {
		t.Fatalf("regenerated text = %v", mock.lastReq["text"])
	}
}

func TestGenerateRejectsDuplicateKeysAndEmptyVoice(t *testing.T) {
	t.Setenv("FISH_AUDIO_API_KEY", testKey)
	dir := t.TempDir()
	dup := writeStoryboard(t, dir, `{"reference_id":"voice-1","scenes":[{"key":"a","voice":"uno"},{"key":"a","voice":"dos"}]}`)
	if _, err := loadStoryboard(dup); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate keys: err = %v", err)
	}
	empty := writeStoryboard(t, dir, `{"reference_id":"voice-1","scenes":[{"key":"a","voice":"  "}]}`)
	if _, err := loadStoryboard(empty); err == nil || !strings.Contains(err.Error(), "no voice text") {
		t.Fatalf("empty voice: err = %v", err)
	}
}

func TestDoctorMasksKeyAndNeverPrintsIt(t *testing.T) {
	t.Setenv("FISH_AUDIO_API_KEY", testKey)
	dir := t.TempDir()
	sb := writeStoryboard(t, dir, `{"reference_id":"voice-1","scenes":[{"key":"a","voice":"uno"}]}`)

	outPath := filepath.Join(dir, "out.txt")
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	err = runInDir(t, dir, func() error {
		defer f.Close()
		return runDoctor([]string{"--storyboard", sb}, f)
	})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(outPath)
	out := string(data)
	if strings.Contains(out, testKey) {
		t.Fatalf("doctor printed the full key: %q", out)
	}
	if !strings.Contains(out, "••••abcd") {
		t.Fatalf("doctor did not mask the key: %q", out)
	}
	if !strings.Contains(out, "storyboard: ok") {
		t.Fatalf("doctor output = %q", out)
	}
}

func TestResolveKeyPrecedence(t *testing.T) {
	oldEmbedded := embeddedAPIKey
	defer func() { embeddedAPIKey = oldEmbedded }()

	t.Setenv("FISH_AUDIO_API_KEY", "env-key-9999")
	embeddedAPIKey = "embedded-key-1111"
	key, source, err := resolveKey("")
	if err != nil || key != "env-key-9999" || source != keySourceEnv {
		t.Fatalf("env precedence: key=%q source=%q err=%v", key, source, err)
	}

	if err := os.Unsetenv("FISH_AUDIO_API_KEY"); err != nil {
		t.Fatal(err)
	}
	key, source, err = resolveKey("")
	if err != nil || key != "embedded-key-1111" || source != keySourceEmbedded {
		t.Fatalf("embedded fallback: key=%q source=%q err=%v", key, source, err)
	}

	embeddedAPIKey = ""
	_, _, err = resolveKey("")
	if err == nil {
		t.Fatal("missing key must fail")
	}
}

func TestTTSUsesEnvFileAndRejectsUnauthorized(t *testing.T) {
	mock := newMockServer(t)
	t.Setenv("FISH_AUDIO_API_URL", mock.server.URL)
	envFile := filepath.Join(t.TempDir(), ".fish.env")
	if err := os.WriteFile(envFile, []byte("# comment\nFISH_AUDIO_API_KEY="+testKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "voz.mp3")
	if err := runTTS(context.Background(), []string{"--text", "Hola gueinte", "--reference-id", "voice-1", "--out", out, "--env-file", envFile}, os.Stdout); err != nil {
		t.Fatal(err)
	}
	if mock.lastKey != testKey {
		t.Fatalf("env-file key not used")
	}
	info, err := os.Stat(out)
	if err != nil || info.Size() != int64(len(fakeAudio())) {
		t.Fatalf("output = %v size %d", err, info.Size())
	}

	// Unauthorized server: fail fast, no partial file.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad key"}`))
	}))
	defer bad.Close()
	t.Setenv("FISH_AUDIO_API_URL", bad.URL)
	t.Setenv("FISH_AUDIO_API_KEY", "wrong-key")
	badOut := filepath.Join(dir, "mala.mp3")
	if err := runTTS(context.Background(), []string{"--text", "Hola", "--reference-id", "voice-1", "--out", badOut}, os.Stdout); err == nil {
		t.Fatal("unauthorized must fail")
	}
	if _, err := os.Stat(badOut); !os.IsNotExist(err) {
		t.Fatalf("failed request left a file behind")
	}
}

func TestInvalidSceneKeys(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"../escape", "a/b", "a\\b", ".hidden", "a..b", "a b"} {
		sb := writeStoryboard(t, dir, `{"reference_id":"voice-1","scenes":[{"key":"`+key+`","voice":"uno"}]}`)
		if _, err := loadStoryboard(sb); err == nil {
			t.Fatalf("key %q must be rejected", key)
		}
	}
}
