package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"focus-timer/internal/config"
	"focus-timer/internal/tasks"
)

type Planner struct {
	cfg    config.Config
	client *http.Client
}

func NewPlanner(cfg config.Config) *Planner {
	return &Planner{
		cfg:    cfg,
		client: &http.Client{Timeout: 20 * time.Second},
	}
}

func (p *Planner) Enabled(provider string) bool {
	if provider == "ollama" {
		return strings.TrimSpace(p.cfg.OllamaURL) != "" && strings.TrimSpace(p.cfg.OllamaModel) != ""
	}
	return strings.TrimSpace(p.cfg.GeminiAPIKey) != "" && strings.TrimSpace(p.cfg.GeminiModel) != ""
}

func (p *Planner) Plan(prompt string, existing []tasks.Task, provider string) ([]tasks.MainTaskPlan, string, error) {
	if provider == "ollama" {
		if !p.Enabled("ollama") {
			return nil, "", fmt.Errorf("Ollama not configured")
		}
		return p.planWithOllama(prompt, existing)
	}
	if !p.Enabled("gemini") {
		return nil, "", fmt.Errorf("Gemini not configured: set gemini_api_key")
	}
	return p.planWithGemini(prompt, existing)
}

func (p *Planner) planWithGemini(prompt string, existing []tasks.Task) ([]tasks.MainTaskPlan, string, error) {
	context := collectTaskContext(existing)

	userPrompt := strings.Join([]string{
		"You are a task planning assistant.",
		"Create only TWO levels: main tasks and subtasks.",
		"If something needs more breakdown, make it a main task instead of nested subtasks.",
		"Use concise actionable wording.",
		"Return strict JSON with this schema: [{\"title\":\"...\",\"subtasks\":[\"...\"]}] and nothing else.",
		"User prompt:",
		prompt,
		"Current task context:",
		context,
	}, "\n")

	body := map[string]any{
		"contents": []map[string]any{{
			"parts": []map[string]any{{"text": userPrompt}},
		}},
		"generationConfig": map[string]any{
			"temperature":      0.3,
			"maxOutputTokens":  2000,
			"responseMimeType": "application/json",
		},
	}

	data, err := json.Marshal(body)
	if err != nil {
		return nil, "", err
	}

	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent?key=%s", strings.TrimSpace(p.cfg.GeminiModel), strings.TrimSpace(p.cfg.GeminiAPIKey))
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode >= 300 {
		return nil, string(raw), fmt.Errorf("gemini request failed: %s", resp.Status)
	}

	text, err := extractResponseText(raw)
	if err != nil {
		return nil, string(raw), err
	}
	plan, err := parsePlanText(text)
	if err != nil {
		return nil, text, err
	}
	return plan, text, nil
}

func (p *Planner) planWithOllama(prompt string, existing []tasks.Task) ([]tasks.MainTaskPlan, string, error) {
	context := collectTaskContext(existing)
	systemPrompt := strings.Join([]string{
		"You create task plans.",
		"Return ONLY valid JSON.",
		"Do not return markdown.",
		"Do not explain.",
		"Required schema: [{\"title\":\"...\",\"subtasks\":[\"...\"]}]",
		"Only two levels are allowed: main tasks and subtasks.",
		"If a task needs deeper breakdown, make it a separate main task.",
	}, "\n")

	userPrompt := strings.Join([]string{
		"Goal:",
		prompt,
		"",
		"Current active tasks:",
		context,
		"",
		"Generate 3-7 main tasks with concise actionable subtasks.",
	}, "\n")

	body := map[string]any{
		"model": strings.TrimSpace(p.cfg.OllamaModel),
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
		"stream": false,
		"format": "json",
		"options": map[string]any{
			"temperature": 0.1,
		},
	}

	data, err := json.Marshal(body)
	if err != nil {
		return nil, "", err
	}

	url := strings.TrimRight(strings.TrimSpace(p.cfg.OllamaURL), "/") + "/api/chat"
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode >= 300 {
		return nil, string(raw), fmt.Errorf("ollama request failed: %s", resp.Status)
	}

	var payload struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Response string `json:"response"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, string(raw), err
	}
	text := strings.TrimSpace(payload.Message.Content)
	if text == "" {
		text = strings.TrimSpace(payload.Response)
	}
	if text == "" {
		return nil, string(raw), fmt.Errorf("ollama returned empty response")
	}

	plan, err := parsePlanText(text)
	if err != nil {
		return nil, text, err
	}
	return plan, text, nil
}

func parsePlanText(value string) ([]tasks.MainTaskPlan, error) {
	clean := cleanJSON(value)

	var direct []tasks.MainTaskPlan
	if err := json.Unmarshal([]byte(clean), &direct); err == nil {
		return validatePlan(direct)
	}

	var single tasks.MainTaskPlan
	if err := json.Unmarshal([]byte(clean), &single); err == nil && strings.TrimSpace(single.Title) != "" {
		return validatePlan([]tasks.MainTaskPlan{single})
	}

	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal([]byte(clean), &wrapper); err == nil {
		for _, key := range []string{"tasks", "plan", "items", "result"} {
			if raw, ok := wrapper[key]; ok {
				var nested []tasks.MainTaskPlan
				if err := json.Unmarshal(raw, &nested); err == nil {
					return validatePlan(nested)
				}
				var one tasks.MainTaskPlan
				if err := json.Unmarshal(raw, &one); err == nil && strings.TrimSpace(one.Title) != "" {
					return validatePlan([]tasks.MainTaskPlan{one})
				}
			}
		}
	}

	arrayText := extractJSONArray(clean)
	if arrayText != "" {
		var recovered []tasks.MainTaskPlan
		if err := json.Unmarshal([]byte(arrayText), &recovered); err == nil {
			return validatePlan(recovered)
		}
	}

	return nil, fmt.Errorf("failed to parse AI plan")
}

func validatePlan(plan []tasks.MainTaskPlan) ([]tasks.MainTaskPlan, error) {
	clean := make([]tasks.MainTaskPlan, 0, len(plan))
	for _, item := range plan {
		title := strings.TrimSpace(item.Title)
		if title == "" {
			continue
		}
		subs := make([]string, 0, len(item.Subtasks))
		for _, sub := range item.Subtasks {
			sub = strings.TrimSpace(sub)
			if sub == "" {
				continue
			}
			subs = append(subs, sub)
		}
		clean = append(clean, tasks.MainTaskPlan{Title: title, Subtasks: subs})
	}
	if len(clean) == 0 {
		return nil, fmt.Errorf("AI returned empty plan")
	}
	return clean, nil
}

func collectTaskContext(existing []tasks.Task) string {
	context := make([]string, 0, len(existing))
	for _, t := range existing {
		if t.Done {
			continue
		}
		if t.ParentID == 0 {
			context = append(context, "- "+t.Title)
		} else {
			context = append(context, "  - "+t.Title)
		}
	}
	if len(context) == 0 {
		return "- (none)"
	}
	return strings.Join(context, "\n")
}

func extractJSONArray(value string) string {
	start := strings.Index(value, "[")
	end := strings.LastIndex(value, "]")
	if start < 0 || end <= start {
		return ""
	}
	return strings.TrimSpace(value[start : end+1])
}

func extractResponseText(raw []byte) (string, error) {
	var payload struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", err
	}
	if len(payload.Candidates) == 0 || len(payload.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("no AI response")
	}
	return payload.Candidates[0].Content.Parts[0].Text, nil
}

func cleanJSON(value string) string {
	v := strings.TrimSpace(value)
	v = strings.TrimPrefix(v, "```json")
	v = strings.TrimPrefix(v, "```")
	v = strings.TrimSuffix(v, "```")
	if unquoted, err := strconv.Unquote(v); err == nil {
		v = unquoted
	}
	return strings.TrimSpace(v)
}
