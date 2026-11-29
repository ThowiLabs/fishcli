package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
)

type voiceItem struct {
	ID    string
	Title string
}

type voiceRaw struct {
	UnderscoreID string `json:"_id"`
	ID           string `json:"id"`
	Title        string `json:"title"`
	Name         string `json:"name"`
}

type voicesResponse struct {
	Total int        `json:"total"`
	Items []voiceRaw `json:"items"`
}

// listVoices returns the workspace voices from GET /model. By default
// only the workspace's own voices are listed; the default voice is
// moved first by the caller, not by the API.
// deuda-tecnica: una sola pagina de 100 voces, paginar si el taller llega a tener mas.
func (c *fishClient) listVoices(ctx context.Context, search string, all bool) ([]voiceItem, int, error) {
	query := url.Values{}
	query.Set("page_size", "100")
	query.Set("page_number", "1")
	query.Set("self", "true")
	if all {
		query.Set("self", "false")
	}
	if strings.TrimSpace(search) != "" {
		query.Set("title", search)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/model?"+query.Encode(), nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		limited, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, 0, &httpError{status: resp.StatusCode, body: strings.TrimSpace(string(limited))}
	}
	var body voicesResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, 0, fmt.Errorf("parse voices list: %w", err)
	}
	voices := make([]voiceItem, 0, len(body.Items))
	for _, item := range body.Items {
		id := item.UnderscoreID
		if id == "" {
			id = item.ID
		}
		if id == "" {
			continue
		}
		title := item.Title
		if title == "" {
			title = item.Name
		}
		if title == "" {
			title = "(sin nombre)"
		}
		voices = append(voices, voiceItem{ID: id, Title: title})
	}
	return voices, body.Total, nil
}

type voiceJSON struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Default bool   `json:"default"`
}

type voicesJSON struct {
	DefaultVoice string      `json:"defaultVoice"`
	DefaultModel string      `json:"defaultModel"`
	Total        int         `json:"total"`
	Voices       []voiceJSON `json:"voices"`
}

// runVoices implements `fishcli voices`: list voices to pick an id.
// It never changes the defaults; with no id defined anywhere, generate
// and tts always use the default voice and the default model.
func runVoices(ctx context.Context, args []string, stdout *os.File) error {
	fs := flagSet("voices")
	search := fs.String("search", "", "filter voices by title")
	jsonOut := fs.Bool("json", false, "print a JSON list instead of one line per voice")
	all := fs.Bool("all", false, "list public voices too, not only the workspace's own")
	envFile := fs.String("env-file", "", "file holding FISH_AUDIO_API_KEY")
	if err := fs.Parse(args); err != nil {
		return err
	}
	key, _, err := resolveKey(*envFile)
	if err != nil {
		return err
	}
	voices, total, err := newFishClient(key).listVoices(ctx, *search, *all)
	if err != nil {
		return err
	}
	ordered := make([]voiceItem, 0, len(voices))
	seenDefault := false
	for _, v := range voices {
		if v.ID == defaultReferenceID {
			ordered = append([]voiceItem{v}, ordered...)
			seenDefault = true
		} else {
			ordered = append(ordered, v)
		}
	}
	if *jsonOut {
		out := voicesJSON{DefaultVoice: defaultReferenceID, DefaultModel: defaultModel, Total: total}
		for _, v := range ordered {
			out.Voices = append(out.Voices, voiceJSON{ID: v.ID, Title: v.Title, Default: v.ID == defaultReferenceID})
		}
		if out.Voices == nil {
			out.Voices = []voiceJSON{}
		}
		data, err := json.Marshal(out)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, string(data))
		return nil
	}
	if defaultReferenceID != "" && !seenDefault {
		fmt.Fprintf(stdout, "por defecto  %s  (voz por defecto, no aparece en esta lista)\n", defaultReferenceID)
	}
	for _, v := range ordered {
		mark := "            "
		if v.ID == defaultReferenceID {
			mark = "por defecto  "
		}
		fmt.Fprintf(stdout, "%s%s  %s\n", mark, v.ID, v.Title)
	}
	fmt.Fprintf(stdout, "total: %d\n", total)
	return nil
}
