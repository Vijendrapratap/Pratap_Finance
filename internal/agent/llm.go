package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// LLMClient abstracts multimodal extraction and grounded financial reasoning (Gemini primary, fallback deterministic).
type LLMClient interface {
	ProviderName() string
	GenerateText(ctx context.Context, systemPrompt, userPrompt string, attachment []byte, mimeType string, jsonMode bool) (string, error)
}

// GeminiClient calls Google's Gemini REST API with optional multimodal PDF/image attachment.
type GeminiClient struct {
	apiKey     string
	model      string
	httpClient *http.Client
}

// NewLLMClientFromEnv returns a GeminiClient when GEMINI_API_KEY is configured, or nil if offline fallback should be used.
func NewLLMClientFromEnv() LLMClient {
	key := strings.TrimSpace(os.Getenv("GEMINI_API_KEY"))
	if key == "" {
		return nil
	}
	model := strings.TrimSpace(os.Getenv("GEMINI_MODEL"))
	if model == "" {
		model = "gemini-2.5-flash"
	}
	return &GeminiClient{
		apiKey:     key,
		model:      model,
		httpClient: &http.Client{Timeout: 45 * time.Second},
	}
}

func (g *GeminiClient) ProviderName() string {
	return "gemini:" + g.model
}

func (g *GeminiClient) GenerateText(ctx context.Context, systemPrompt, userPrompt string, attachment []byte, mimeType string, jsonMode bool) (string, error) {
	parts := []map[string]any{
		{"text": userPrompt},
	}
	if len(attachment) > 0 && mimeType != "" {
		parts = append(parts, map[string]any{
			"inline_data": map[string]any{
				"mime_type": mimeType,
				"data":      base64.StdEncoding.EncodeToString(attachment),
			},
		})
	}

	reqBody := map[string]any{
		"system_instruction": map[string]any{
			"parts": []map[string]any{{"text": systemPrompt}},
		},
		"contents": []map[string]any{
			{"role": "user", "parts": parts},
		},
		"generationConfig": map[string]any{
			"temperature": 0.1,
		},
	}
	if jsonMode {
		reqBody["generationConfig"].(map[string]any)["responseMimeType"] = "application/json"
	}

	raw, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}
	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s", g.model, g.apiKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("gemini API error (%d): %s", resp.StatusCode, string(body))
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("gemini returned empty response")
	}
	return parsed.Candidates[0].Content.Parts[0].Text, nil
}
