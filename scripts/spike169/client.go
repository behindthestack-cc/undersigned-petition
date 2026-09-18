package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"time"
)

// Pinned OpenRouter client. Every request carries provider.order +
// allow_fallbacks:false + require_parameters:true, and every response is
// resolved back to the endpoint that actually served it. ADR-0035: silent
// cross-provider fallback is OpenRouter's default, and an unpinned run
// measures nothing durable.

const apiBase = "https://openrouter.ai/api/v1"

type Client struct {
	Key  string
	HTTP *http.Client
}

func NewClient(key string) *Client {
	return &Client{Key: key, HTTP: &http.Client{Timeout: 180 * time.Second}}
}

type chatReq struct {
	Model          string        `json:"model"`
	Provider       providerPin   `json:"provider"`
	Messages       []chatMessage `json:"messages"`
	ResponseFormat any           `json:"response_format"`
	Temperature    float64       `json:"temperature"`
	MaxTokens      int           `json:"max_tokens"`
	Usage          usageOpt      `json:"usage"`
}

type providerPin struct {
	Order             []string `json:"order"`
	AllowFallbacks    bool     `json:"allow_fallbacks"`
	RequireParameters bool     `json:"require_parameters"`
}

type usageOpt struct {
	Include bool `json:"include"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResp struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Choices  []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int     `json:"prompt_tokens"`
		CompletionTokens int     `json:"completion_tokens"`
		Cost             float64 `json:"cost"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Code    any    `json:"code"`
	} `json:"error"`
}

type genMeta struct {
	Data struct {
		ProviderName           string  `json:"provider_name"`
		Model                  string  `json:"model"`
		TotalCost              float64 `json:"total_cost"`
		GenerationTime         float64 `json:"generation_time"`
		Latency                float64 `json:"latency"`
		TokensCompletion       int     `json:"tokens_completion"`
		NativeTokensCompletion int     `json:"native_tokens_completion"`
		TokensPrompt           int     `json:"tokens_prompt"`
		FinishReason           string  `json:"finish_reason"`
	} `json:"data"`
}

// CallResult is everything we record about one translation call.
type CallResult struct {
	Model            string  `json:"model"`
	Pin              string  `json:"pin"`
	ServedBy         string  `json:"served_by"`
	ServedModel      string  `json:"served_model"`
	GenerationID     string  `json:"generation_id"`
	Content          string  `json:"content"`
	FinishReason     string  `json:"finish_reason"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	Cost             float64 `json:"cost"`
	GenerationTimeMS float64 `json:"generation_time_ms"`
	TokensPerSecond  float64 `json:"tokens_per_second"`
	StrictHonoured   bool    `json:"strict_honoured"`
	Err              string  `json:"error,omitempty"`
	WallSeconds      float64 `json:"wall_seconds"`
}

func (c *Client) Chat(ctx context.Context, model, pin string, msgs []chatMessage, schema any, maxTokens int) (*CallResult, error) {
	body := chatReq{
		Model: model,
		Provider: providerPin{
			Order:             []string{pin},
			AllowFallbacks:    false,
			RequireParameters: true,
		},
		Messages:       msgs,
		ResponseFormat: schema,
		Temperature:    0,
		MaxTokens:      maxTokens,
		Usage:          usageOpt{Include: true},
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	res := &CallResult{Model: model, Pin: pin}
	start := time.Now()

	var cr chatResp
	err = c.retry(ctx, func() error {
		req, err := http.NewRequestWithContext(ctx, "POST", apiBase+"/chat/completions", bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+c.Key)
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return retryable{err}
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			return retryable{fmt.Errorf("http %d: %s", resp.StatusCode, truncate(string(b), 200))}
		}
		cr = chatResp{}
		if err := json.Unmarshal(b, &cr); err != nil {
			return fmt.Errorf("decode: %w (body %s)", err, truncate(string(b), 200))
		}
		if cr.Error != nil {
			return fmt.Errorf("openrouter: %s", cr.Error.Message)
		}
		if resp.StatusCode != 200 {
			return fmt.Errorf("http %d: %s", resp.StatusCode, truncate(string(b), 200))
		}
		return nil
	})
	res.WallSeconds = time.Since(start).Seconds()
	if err != nil {
		res.Err = err.Error()
		return res, err
	}

	res.GenerationID = cr.ID
	res.ServedBy = cr.Provider
	res.ServedModel = cr.Model
	res.PromptTokens = cr.Usage.PromptTokens
	res.CompletionTokens = cr.Usage.CompletionTokens
	res.Cost = cr.Usage.Cost
	if len(cr.Choices) > 0 {
		res.Content = cr.Choices[0].Message.Content
		res.FinishReason = cr.Choices[0].FinishReason
	}

	// The authoritative "which endpoint served this" lookup happens in Backfill
	// after the run: the /generation record is not available the instant the
	// completion returns, and blocking on it here would stall every worker.
	return res, nil
}

// Backfill resolves a CallResult against /api/v1/generation, which is the field
// of record for the serving endpoint, the real cost and the provider-side
// timing. Returns true when the record was found.
func (c *Client) Backfill(ctx context.Context, res *CallResult) bool {
	if res.GenerationID == "" {
		return false
	}
	g := c.generation(ctx, res.GenerationID)
	if g == nil {
		return false
	}
	if g.Data.ProviderName != "" {
		res.ServedBy = g.Data.ProviderName
	}
	if g.Data.Model != "" {
		res.ServedModel = g.Data.Model
	}
	if g.Data.TotalCost > 0 {
		res.Cost = g.Data.TotalCost
	}
	res.GenerationTimeMS = g.Data.GenerationTime
	// Provider-side token count is the right numerator for provider-side time.
	ctok := g.Data.NativeTokensCompletion
	if ctok == 0 {
		ctok = g.Data.TokensCompletion
	}
	if ctok > 0 {
		res.CompletionTokens = ctok
	}
	if g.Data.GenerationTime > 0 && ctok > 0 {
		res.TokensPerSecond = float64(ctok) / (g.Data.GenerationTime / 1000)
	}
	return true
}

// generation polls briefly: the record is not always available the instant the
// completion returns.
func (c *Client) generation(ctx context.Context, id string) *genMeta {
	for attempt := 0; attempt < 7; attempt++ {
		req, err := http.NewRequestWithContext(ctx, "GET", apiBase+"/generation?id="+id, nil)
		if err != nil {
			return nil
		}
		req.Header.Set("Authorization", "Bearer "+c.Key)
		resp, err := c.HTTP.Do(req)
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == 200 {
				var g genMeta
				if json.Unmarshal(b, &g) == nil && g.Data.ProviderName != "" {
					return &g
				}
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Duration(600*(attempt+1)) * time.Millisecond):
		}
	}
	return nil
}

type retryable struct{ error }

func (c *Client) retry(ctx context.Context, fn func() error) error {
	var last error
	for attempt := 0; attempt < 5; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		last = err
		if _, ok := err.(retryable); !ok {
			// Rate limits sometimes arrive as a plain error message.
			if !isTransientMsg(err.Error()) {
				return err
			}
		}
		backoff := time.Duration(1<<attempt)*time.Second + time.Duration(rand.Intn(400))*time.Millisecond
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
	}
	return last
}

func isTransientMsg(s string) bool {
	for _, m := range []string{"rate limit", "Rate limit", "429", "timeout", "temporarily", "overloaded", "503", "502"} {
		if contains(s, m) {
			return true
		}
	}
	return false
}

func contains(s, sub string) bool { return len(sub) > 0 && len(s) >= len(sub) && indexOf(s, sub) >= 0 }

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// KeyInfo is the /key probe, used to report starting spend.
func (c *Client) KeyInfo(ctx context.Context) (label string, usage float64, limit *float64, err error) {
	req, err := http.NewRequestWithContext(ctx, "GET", apiBase+"/key", nil)
	if err != nil {
		return "", 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", 0, nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Data struct {
			Label string   `json:"label"`
			Usage float64  `json:"usage"`
			Limit *float64 `json:"limit"`
		} `json:"data"`
	}
	b, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(b, &out); err != nil {
		return "", 0, nil, err
	}
	return out.Data.Label, out.Data.Usage, out.Data.Limit, nil
}
