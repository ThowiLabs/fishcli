package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListVoicesJSONNoDefault(t *testing.T) {
	var gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		if r.URL.Path != "/model" {
			t.Errorf("path = %s, want /model", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"total": 3, "items": [{"_id": "otra-1", "title": "Otra voz"}, {"_id": "voz-1", "title": "Voz por defecto"}, {"_id": "otra-2", "title": "Tercera voz"}]}`))
	}))
	defer server.Close()
	t.Setenv("FISH_AUDIO_API_URL", server.URL)
	t.Setenv("FISH_AUDIO_API_KEY", testKey)

	outPath := filepath.Join(t.TempDir(), "out.json")
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := runVoices(context.Background(), []string{"--json"}, f); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if !strings.Contains(gotQuery, "self=true") || !strings.Contains(gotQuery, "page_size=100") {
		t.Fatalf("query = %q, want self=true and page_size=100", gotQuery)
	}
	data, _ := os.ReadFile(outPath)
	var out voicesJSON
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("json output: %v (%s)", err, data)
	}
	if out.Total != 3 || len(out.Voices) != 3 {
		t.Fatalf("output = %+v", out)
	}
	if out.Voices[1].ID != "voz-1" || out.Voices[1].Default {
		t.Fatalf("second voice = %+v, want no default marked", out.Voices[1])
	}
	if out.DefaultVoice != "" || out.DefaultModel != "s2.1-pro-free" {
		t.Fatalf("defaults = %+v", out)
	}
}

func TestListVoicesSearchAndUnauthorized(t *testing.T) {
	var gotQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"total": 0, "items": []}`))
	}))
	defer server.Close()
	t.Setenv("FISH_AUDIO_API_URL", server.URL)
	t.Setenv("FISH_AUDIO_API_KEY", testKey)
	if err := runVoices(context.Background(), []string{"--search", "defecto"}, os.Stdout); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gotQuery, "title=defecto") {
		t.Fatalf("query = %q, want title=defecto", gotQuery)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"bad key"}`))
	}))
	defer bad.Close()
	t.Setenv("FISH_AUDIO_API_URL", bad.URL)
	if err := runVoices(context.Background(), nil, os.Stdout); err == nil || strings.Contains(err.Error(), testKey) {
		t.Fatalf("unauthorized err = %v", err)
	}
}
