package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

type Provider struct {
	Key   string
	Label string
	Base  string
	Model string
	Auth  string // bearer | anthropic | azure | none
	Env   []string
}

var providerList = []Provider{
	{Key: "tokenrouter", Label: "TokenRouter", Base: "https://api.tokenrouter.com/v1", Model: "z-ai/glm-5.3-flash-free", Auth: "bearer", Env: []string{"TOKENROUTER_API_KEY"}},
	{Key: "freellm", Label: "FreeLLMAPI (local gateway)", Base: "http://localhost:3001/v1", Model: "auto", Auth: "bearer", Env: []string{"FREELLMAPI_API_KEY", "FREELLM_KEY"}},
	{Key: "omnirouter", Label: "OmniRouter", Base: "https://omnirouter.app/api/v1", Model: "auto", Auth: "bearer", Env: []string{"OMNIROUTER_API_KEY"}},
	{Key: "9router", Label: "9Router (local gateway)", Base: "http://localhost:20128/v1", Model: "kr/claude-sonnet-4.5", Auth: "bearer", Env: []string{"NINEROUTER_API_KEY", "NINE_ROUTER_API_KEY", "ROUTER9_API_KEY"}},
	{Key: "omniroute", Label: "OmniRoute (local gateway)", Base: "http://localhost:20128/v1", Model: "kr/claude-sonnet-4.5", Auth: "bearer", Env: []string{"OMNIROUTE_API_KEY"}},
	{Key: "openai", Label: "OpenAI", Base: "https://api.openai.com/v1", Model: "gpt-4o-mini", Auth: "bearer", Env: []string{"OPENAI_API_KEY"}},
	{Key: "anthropic", Label: "Anthropic (Claude)", Base: "https://api.anthropic.com/v1", Model: "claude-3-5-haiku-latest", Auth: "anthropic", Env: []string{"ANTHROPIC_API_KEY"}},
	{Key: "gemini", Label: "Google Gemini", Base: "https://generativelanguage.googleapis.com/v1beta/openai", Model: "gemini-2.0-flash", Auth: "bearer", Env: []string{"GEMINI_API_KEY", "GOOGLE_API_KEY"}},
	{Key: "openrouter", Label: "OpenRouter", Base: "https://openrouter.ai/api/v1", Model: "openai/gpt-4o-mini", Auth: "bearer", Env: []string{"OPENROUTER_API_KEY"}},
	{Key: "groq", Label: "Groq", Base: "https://api.groq.com/openai/v1", Model: "llama-3.3-70b-versatile", Auth: "bearer", Env: []string{"GROQ_API_KEY"}},
	{Key: "mistral", Label: "Mistral", Base: "https://api.mistral.ai/v1", Model: "mistral-small-latest", Auth: "bearer", Env: []string{"MISTRAL_API_KEY"}},
	{Key: "deepseek", Label: "DeepSeek", Base: "https://api.deepseek.com/v1", Model: "deepseek-chat", Auth: "bearer", Env: []string{"DEEPSEEK_API_KEY"}},
	{Key: "xai", Label: "xAI (Grok)", Base: "https://api.x.ai/v1", Model: "grok-3-mini", Auth: "bearer", Env: []string{"XAI_API_KEY", "GROK_API_KEY"}},
	{Key: "together", Label: "Together AI", Base: "https://api.together.xyz/v1", Model: "meta-llama/Llama-3.3-70B-Instruct-Turbo", Auth: "bearer", Env: []string{"TOGETHER_API_KEY", "TOGETHERAI_API_KEY"}},
	{Key: "fireworks", Label: "Fireworks AI", Base: "https://api.fireworks.ai/inference/v1", Model: "accounts/fireworks/models/llama-v3p3-70b-instruct", Auth: "bearer", Env: []string{"FIREWORKS_API_KEY"}},
	{Key: "perplexity", Label: "Perplexity", Base: "https://api.perplexity.ai", Model: "sonar", Auth: "bearer", Env: []string{"PERPLEXITY_API_KEY"}},
	{Key: "cerebras", Label: "Cerebras", Base: "https://api.cerebras.ai/v1", Model: "llama-3.3-70b", Auth: "bearer", Env: []string{"CEREBRAS_API_KEY"}},
	{Key: "sambanova", Label: "SambaNova", Base: "https://api.sambanova.ai/v1", Model: "Meta-Llama-3.3-70B-Instruct", Auth: "bearer", Env: []string{"SAMBANOVA_API_KEY"}},
	{Key: "nvidia", Label: "NVIDIA NIM", Base: "https://integrate.api.nvidia.com/v1", Model: "meta/llama-3.3-70b-instruct", Auth: "bearer", Env: []string{"NVIDIA_API_KEY"}},
	{Key: "huggingface", Label: "Hugging Face", Base: "https://router.huggingface.co/v1", Model: "meta-llama/Llama-3.3-70B-Instruct", Auth: "bearer", Env: []string{"HF_TOKEN", "HUGGINGFACE_API_KEY", "HUGGINGFACEHUB_API_TOKEN"}},
	{Key: "github", Label: "GitHub Models", Base: "https://models.github.ai/inference", Model: "openai/gpt-4o-mini", Auth: "bearer", Env: []string{"GITHUB_TOKEN", "GH_TOKEN"}},
	{Key: "moonshot", Label: "Moonshot (Kimi)", Base: "https://api.moonshot.ai/v1", Model: "moonshot-v1-8k", Auth: "bearer", Env: []string{"MOONSHOT_API_KEY"}},
	{Key: "qwen", Label: "Alibaba Qwen (DashScope)", Base: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", Model: "qwen-plus", Auth: "bearer", Env: []string{"DASHSCOPE_API_KEY", "QWEN_API_KEY"}},
	{Key: "azure", Label: "Azure OpenAI", Base: "", Model: "", Auth: "azure", Env: []string{"AZURE_OPENAI_API_KEY"}},
	{Key: "ollama", Label: "Ollama (local)", Base: "http://localhost:11434/v1", Model: "llama3.2", Auth: "none", Env: nil},
	{Key: "lmstudio", Label: "LM Studio (local)", Base: "http://localhost:1234/v1", Model: "local-model", Auth: "none", Env: nil},
	{Key: "custom", Label: "Custom OpenAI-compatible", Base: "", Model: "", Auth: "bearer", Env: []string{"AI_API_KEY"}},
}

func getProvider(key string) *Provider {
	for i := range providerList {
		if strings.EqualFold(providerList[i].Key, key) {
			return &providerList[i]
		}
	}
	return nil
}

func detectProvider(key, base string) string {
	if base != "" {
		b := strings.ToLower(base)
		switch {
		case strings.Contains(b, "tokenrouter"):
			return "tokenrouter"
		case strings.Contains(b, "localhost:3001") || strings.Contains(b, "127.0.0.1:3001"):
			return "freellm"
		case strings.Contains(b, "omnirouter"):
			return "omnirouter"
		case strings.Contains(b, "localhost:20128") || strings.Contains(b, "127.0.0.1:20128"):
			return "9router"
		case strings.Contains(b, "anthropic.com"):
			return "anthropic"
		case strings.Contains(b, "openrouter.ai"):
			return "openrouter"
		case strings.Contains(b, "groq.com"):
			return "groq"
		case strings.Contains(b, "generativelanguage.googleapis.com"):
			return "gemini"
		case strings.Contains(b, "mistral.ai"):
			return "mistral"
		case strings.Contains(b, "deepseek.com"):
			return "deepseek"
		case strings.Contains(b, "api.x.ai"):
			return "xai"
		case strings.Contains(b, "together.xyz"):
			return "together"
		case strings.Contains(b, "fireworks.ai"):
			return "fireworks"
		case strings.Contains(b, "perplexity.ai"):
			return "perplexity"
		case strings.Contains(b, "cerebras.ai"):
			return "cerebras"
		case strings.Contains(b, "sambanova.ai"):
			return "sambanova"
		case strings.Contains(b, "nvidia.com"):
			return "nvidia"
		case strings.Contains(b, "huggingface.co"):
			return "huggingface"
		case strings.Contains(b, "models.github.ai"):
			return "github"
		case strings.Contains(b, "moonshot.ai"):
			return "moonshot"
		case strings.Contains(b, "dashscope"):
			return "qwen"
		case strings.Contains(b, "openai.azure.com"):
			return "azure"
		case strings.Contains(b, "localhost:11434") || strings.Contains(b, "127.0.0.1:11434"):
			return "ollama"
		case strings.Contains(b, "localhost:1234") || strings.Contains(b, "127.0.0.1:1234"):
			return "lmstudio"
		case strings.Contains(b, "api.openai.com"):
			return "openai"
		}
		return "custom"
	}
	k := strings.ToLower(strings.TrimSpace(key))
	switch {
	case strings.HasPrefix(k, "tr_"):
		return "tokenrouter"
	case strings.HasPrefix(k, "freellmapi-"):
		return "freellm"
	case strings.HasPrefix(k, "sk-ant-"):
		return "anthropic"
	case strings.HasPrefix(k, "sk-or-"):
		return "openrouter"
	case strings.HasPrefix(k, "gsk_"):
		return "groq"
	case strings.HasPrefix(k, "aiza"):
		return "gemini"
	case strings.HasPrefix(k, "xai-"):
		return "xai"
	case strings.HasPrefix(k, "pplx-"):
		return "perplexity"
	case strings.HasPrefix(k, "csk-"):
		return "cerebras"
	case strings.HasPrefix(k, "fw_"):
		return "fireworks"
	case strings.HasPrefix(k, "hf_"):
		return "huggingface"
	case strings.HasPrefix(k, "nvapi-"):
		return "nvidia"
	case strings.HasPrefix(k, "ghp_") || strings.HasPrefix(k, "github_pat_"):
		return "github"
	default:
		return "openai"
	}
}

type AIConfig struct {
	Enabled   bool
	Available bool
	Provider  *Provider
	Key       string
	BaseURL   string
	Model     string
}

func resolveAIConfig(o *Options) AIConfig {
	cfg := loadConfig()
	var saved *AISaved
	if cfg.AI != nil {
		saved = cfg.AI
	}
	key := o.AIKey
	if key == "" {
		key = firstNonEmpty(os.Getenv("LEADFORGE_AI_KEY"), os.Getenv("MAIL_SCRAPER_AI_KEY"))
	}
	provKey := o.AIProvider
	if provKey == "" {
		provKey = firstNonEmpty(os.Getenv("LEADFORGE_AI_PROVIDER"), os.Getenv("MAIL_SCRAPER_AI_PROVIDER"))
	}
	if provKey == "" && saved != nil {
		provKey = saved.Provider
	}
	if key == "" {
		if provKey != "" {
			if p := getProvider(provKey); p != nil {
				for _, envName := range p.Env {
					if v := os.Getenv(envName); v != "" {
						key = v
						break
					}
				}
			}
		} else {
			for i := range providerList {
				p := &providerList[i]
				found := false
				for _, envName := range p.Env {
					if v := os.Getenv(envName); v != "" {
						key = v
						provKey = p.Key
						found = true
						break
					}
				}
				if found {
					break
				}
			}
		}
	}
	if key == "" && saved != nil && saved.Key != "" {
		// Never reuse a saved key for a different provider selected on the
		// command line. That can silently send credentials to the wrong API.
		if provKey == "" || strings.EqualFold(saved.Provider, provKey) {
			key = saved.Key
		}
	}
	baseFlag := o.AIBase
	if baseFlag == "" {
		baseFlag = firstNonEmpty(os.Getenv("LEADFORGE_AI_BASE"), os.Getenv("MAIL_SCRAPER_AI_BASE"), os.Getenv("AI_API_BASE"), os.Getenv("OPENAI_BASE_URL"))
	}
	savedBase := ""
	savedModel := ""
	if saved != nil && (provKey == "" || strings.EqualFold(saved.Provider, provKey)) {
		savedBase = saved.Base
		savedModel = saved.Model
	}
	if provKey == "" {
		provKey = detectProvider(key, firstNonEmpty(baseFlag, savedBase))
	}
	p := getProvider(provKey)
	if p == nil {
		p = getProvider("custom")
		provKey = "custom"
	}
	base := firstNonEmpty(baseFlag, savedBase, p.Base)
	if provKey == "azure" && base == "" {
		if ep := os.Getenv("AZURE_OPENAI_ENDPOINT"); ep != "" {
			base = strings.TrimRight(ep, "/") + "/openai/v1"
		}
	}
	model := firstNonEmpty(o.AIModel, os.Getenv("LEADFORGE_AI_MODEL"), os.Getenv("MAIL_SCRAPER_AI_MODEL"), os.Getenv("AI_API_MODEL"), os.Getenv("OPENAI_MODEL"), savedModel, p.Model)
	needsKey := p.Auth != "none"
	available := (needsKey && key != "") || (!needsKey && base != "")
	enabled := available
	if o.NoAI {
		enabled = false
	}
	if o.AI {
		enabled = available
	}
	return AIConfig{Enabled: enabled, Available: available, Provider: p, Key: key, BaseURL: base, Model: model}
}

func describeAI(ai AIConfig) string {
	if ai.Provider == nil {
		return "not configured"
	}
	if ai.Provider.Auth != "none" && ai.Key == "" {
		return "not configured"
	}
	keyPart := "local"
	if ai.Provider.Auth != "none" {
		keyPart = "key " + maskKey(ai.Key)
	}
	return fmt.Sprintf("%s · %s · %s", ai.Provider.Label, ai.Model, keyPart)
}

type ChatMessage struct {
	Role    string
	Content string
}

func aiChat(ai AIConfig, system, user string, maxTokens int, temperature float64, timeout time.Duration) (string, error) {
	return aiChatMessages(ai, []ChatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}}, maxTokens, temperature, timeout)
}

func aiChatMessages(ai AIConfig, chatmsgs []ChatMessage, maxTokens int, temperature float64, timeout time.Duration) (string, error) {
	if ai.Provider == nil {
		return "", fmt.Errorf("AI provider not set")
	}
	base := strings.TrimRight(ai.BaseURL, "/")
	if base == "" {
		return "", fmt.Errorf("AI base URL is missing")
	}
	model := ai.Model
	if model == "" {
		return "", fmt.Errorf("AI model is missing")
	}
	if maxTokens <= 0 {
		maxTokens = 1200
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	auth := ai.Provider.Auth
	if auth != "none" && ai.Key == "" {
		return "", fmt.Errorf("AI API key is missing")
	}
	var sysParts []string
	var openAIMsgs []map[string]any
	for _, m := range chatmsgs {
		if strings.EqualFold(m.Role, "system") {
			if m.Content != "" {
				sysParts = append(sysParts, m.Content)
			}
		} else {
			openAIMsgs = append(openAIMsgs, map[string]any{"role": m.Role, "content": m.Content})
		}
	}
	system := strings.Join(sysParts, "\n")
	headers := map[string]string{}
	var url string
	var payload any
	if auth == "anthropic" {
		url = joinAPIEndpoint(base, "/messages")
		headers["x-api-key"] = ai.Key
		headers["anthropic-version"] = "2023-06-01"
		payload = map[string]any{
			"model":       model,
			"max_tokens":  maxTokens,
			"temperature": temperature,
			"system":      system,
			"messages":    openAIMsgs,
		}
	} else {
		url = joinAPIEndpoint(base, "/chat/completions")
		if auth == "azure" {
			headers["api-key"] = ai.Key
		} else if auth != "none" {
			headers["Authorization"] = "Bearer " + ai.Key
		}
		msgs := []map[string]any{}
		if system != "" {
			msgs = append(msgs, map[string]any{"role": "system", "content": system})
		}
		msgs = append(msgs, openAIMsgs...)
		payload = map[string]any{
			"model":       model,
			"messages":    msgs,
			"temperature": temperature,
			"max_tokens":  maxTokens,
		}
	}
	status, body, err := aiPostJSONWithRetry(url, headers, payload, timeout)
	if err != nil {
		return "", fmt.Errorf("AI request failed: %v", err)
	}
	if status < 200 || status >= 300 {
		var errResp struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal([]byte(body), &errResp)
		msg := firstNonEmpty(errResp.Error.Message, errResp.Message)
		if msg == "" {
			if len(body) > 220 {
				msg = body[:220]
			} else {
				msg = body
			}
		}
		return "", fmt.Errorf("AI request failed (%d): %s", status, msg)
	}
	if auth == "anthropic" {
		var parsed struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal([]byte(body), &parsed); err != nil {
			return "", fmt.Errorf("AI response parse error: %v", err)
		}
		var parts []string
		for _, c := range parsed.Content {
			if c.Type == "text" && c.Text != "" {
				parts = append(parts, c.Text)
			}
		}
		out := strings.TrimSpace(strings.Join(parts, "\n"))
		if out == "" {
			return "", fmt.Errorf("AI returned an empty response")
		}
		return out, nil
	}
	content, err := extractAIText(body)
	if err != nil {
		return "", err
	}
	if content == "" {
		return "", fmt.Errorf("AI returned an empty response")
	}
	return content, nil
}

// joinAPIEndpoint accepts either a provider root (/v1) or a fully-qualified
// endpoint (/v1/chat/completions). This makes custom gateways and self-hosted
// OpenAI-compatible servers work without the common double-path failure.
func joinAPIEndpoint(base, suffix string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	suffix = "/" + strings.TrimLeft(suffix, "/")
	if strings.HasSuffix(strings.ToLower(base), strings.ToLower(suffix)) {
		return base
	}
	return base + suffix
}

func aiPostJSONWithRetry(rawurl string, headers map[string]string, payload any, timeout time.Duration) (int, string, error) {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		status, body, err := httpPostJSON(rawurl, headers, payload, remaining)
		if err == nil && status >= 200 && status < 300 {
			return status, body, nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("HTTP %d", status)
		}
		if (err == nil && !retryableAIStatus(status)) || attempt == 2 {
			return status, body, err
		}
		backoff := time.Duration(250*(1<<attempt)) * time.Millisecond
		if remaining <= backoff {
			break
		}
		if !waitContext(runContext, backoff) {
			return 0, "", runContext.Err()
		}
	}
	return 0, "", lastErr
}

func retryableAIStatus(status int) bool {
	switch status {
	case 408, 425, 429, 500, 502, 503, 504:
		return true
	default:
		return false
	}
}

func extractAIText(body string) (string, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(body), &root); err != nil {
		return "", fmt.Errorf("AI response parse error: %v", err)
	}
	if text := jsonTextValue(root["output_text"]); text != "" {
		return strings.TrimSpace(text), nil
	}
	if choices, ok := root["choices"].([]any); ok && len(choices) > 0 {
		if choice, ok := choices[0].(map[string]any); ok {
			if msg, ok := choice["message"].(map[string]any); ok {
				if text := jsonTextValue(msg["content"]); text != "" {
					return strings.TrimSpace(text), nil
				}
				if text := jsonTextValue(msg["reasoning_content"]); text != "" {
					return strings.TrimSpace(text), nil
				}
			}
			if text := jsonTextValue(choice["text"]); text != "" {
				return strings.TrimSpace(text), nil
			}
		}
	}
	// Ollama-compatible gateways sometimes return {"message":{"content":"..."}}.
	if msg, ok := root["message"].(map[string]any); ok {
		if text := jsonTextValue(msg["content"]); text != "" {
			return strings.TrimSpace(text), nil
		}
	}
	return "", nil
}

func jsonTextValue(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, item := range x {
			if obj, ok := item.(map[string]any); ok {
				if text, _ := obj["text"].(string); text != "" {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, "")
	default:
		return ""
	}
}

func testAI(ai AIConfig) (string, error) {
	out, err := aiChat(ai, "Reply with exactly one word: pong", "ping", 200, 0, 45*time.Second)
	if err != nil {
		return "", err
	}
	if len(out) > 80 {
		out = out[:80]
	}
	return strings.TrimSpace(out), nil
}
