package platephoto

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// ErrProvider: the call itself failed (network, timeout, 4xx/5xx). Not counted toward the limit.
var ErrProvider = errors.New("platephoto: analyser unavailable")

// Usage is what one call cost; it is logged per request so spend can be tracked.
type Usage struct {
	Model        string
	InputTokens  int64
	OutputTokens int64
}

// Analyzer turns one plate photo into a Result. The handler and tests depend on this, not on the
// SDK. Errors: ErrNotFood, ErrBadReply, ErrProvider (wrapped). Usage is filled whenever a reply came.
type Analyzer interface {
	Analyze(ctx context.Context, image []byte, mediaType string) (Result, Usage, error)
}

// Call budget: 30 s per attempt and one retry on a 5xx/529 only. The whole call fits inside
// totalDeadline, which nginx and the server's write deadline allow for.
const (
	attemptTimeout = 30 * time.Second
	totalDeadline  = 62 * time.Second
	retryBackoff   = 1 * time.Second
	maxTokens      = 800
)

// ClaudeAnalyzer calls the Messages API through the official SDK.
type ClaudeAnalyzer struct {
	client  anthropic.Client
	model   string
	attempt time.Duration // tests shrink it
	backoff time.Duration
}

// NewClaudeAnalyzer returns an analyser for model. opts come after the defaults, so tests can point
// it at a fake server (option.WithBaseURL).
func NewClaudeAnalyzer(apiKey, model string, opts ...option.RequestOption) *ClaudeAnalyzer {
	base := []option.RequestOption{
		// Only our settings count: no ANTHROPIC_BASE_URL or on-disk profile from the environment.
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(apiKey),
		option.WithMaxRetries(0), // the one retry is ours: 5xx/529 only
	}
	return &ClaudeAnalyzer{client: anthropic.NewClient(append(base, opts...)...), model: model,
		attempt: attemptTimeout, backoff: retryBackoff}
}

const systemPrompt = `You estimate nutrition from a photo of a meal. The food is often Indian home
food (roti, rice, dal, sabzi, curd, paneer, eggs, chicken, poha, idli, dosa…) but can be anything.

Identify each distinct food on the plate or in the bowls. For each, estimate the portion in the
way people describe it (for example "2 roti", "1 katori dal", "1 cup rice", "100 g paneer"), its
weight in grams, and its calories, protein, carbohydrates, fat and fiber for that portion. Assume
typical home cooking (for example a teaspoon of oil or ghee per sabzi serving) unless the photo
shows otherwise. Keep each name short (a dish name, at most 40 characters, for example "Whey
protein in water") and each portion short (at most 25 characters). Drinks, shakes and supplements
count as food. Use realistic values from standard food composition data; do not round everything
to the same number.

Set is_food to false if the photo does not show food or a meal (then items is [], totals are all
0, confidence "low", and note says briefly what the photo shows). Use confidence "low" when the
portions or the dishes are hard to see. note is one short, practical sentence for the user, for
example what to add for more protein or fiber. Respond only with the JSON.`

// outputSchema is the reply's JSON schema (structured output), the same shape ParseReply checks.
func outputSchema() map[string]any {
	num := map[string]any{"type": "number"}
	totals := map[string]any{
		"type": "object", "additionalProperties": false,
		"required":   []any{"calories", "protein_g", "carbs_g", "fat_g", "fiber_g"},
		"properties": map[string]any{"calories": num, "protein_g": num, "carbs_g": num, "fat_g": num, "fiber_g": num},
	}
	item := map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []any{"name", "portion", "grams", "calories", "protein_g", "carbs_g", "fat_g", "fiber_g"},
		"properties": map[string]any{
			"name": map[string]any{"type": "string"}, "portion": map[string]any{"type": "string"},
			"grams": num, "calories": num, "protein_g": num, "carbs_g": num, "fat_g": num, "fiber_g": num,
		},
	}
	return map[string]any{
		"type": "object", "additionalProperties": false,
		"required": []any{"is_food", "items", "totals", "confidence", "note"},
		"properties": map[string]any{
			"is_food":    map[string]any{"type": "boolean"},
			"items":      map[string]any{"type": "array", "items": item},
			"totals":     totals,
			"confidence": map[string]any{"type": "string", "enum": []any{"low", "medium", "high"}},
			"note":       map[string]any{"type": "string"},
		},
	}
}

// Analyze implements Analyzer. The photo is the only user content: no user id, name or email (as voice, D32).
func (a *ClaudeAnalyzer) Analyze(ctx context.Context, image []byte, mediaType string) (Result, Usage, error) {
	resp, err := a.call(ctx, anthropic.MessageNewParams{
		Model:     anthropic.Model(a.model),
		MaxTokens: maxTokens,
		System:    []anthropic.TextBlockParam{{Text: systemPrompt}},
		Messages: []anthropic.MessageParam{anthropic.NewUserMessage(
			anthropic.NewImageBlockBase64(mediaType, base64.StdEncoding.EncodeToString(image)),
			anthropic.NewTextBlock("Estimate the foods and macros on this plate."),
		)},
		// A single estimate needs no long reasoning: thinking off keeps the reply inside 800 tokens
		// and the cost down. Haiku 5.5 accepts disabled thinking at effort high or below.
		Thinking: anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}},
		OutputConfig: anthropic.OutputConfigParam{
			Effort: anthropic.OutputConfigEffortLow,
			Format: anthropic.JSONOutputFormatParam{Schema: outputSchema()},
		},
	})
	if err != nil {
		return Result{}, Usage{Model: a.model}, fmt.Errorf("%w: %v", ErrProvider, err)
	}
	usage := Usage{Model: string(resp.Model), InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens}
	switch resp.StopReason {
	case anthropic.StopReasonRefusal, anthropic.StopReasonMaxTokens:
		return Result{}, usage, fmt.Errorf("%w: stop reason %s", ErrBadReply, resp.StopReason)
	}
	var text strings.Builder
	for _, block := range resp.Content {
		if t, ok := block.AsAny().(anthropic.TextBlock); ok {
			text.WriteString(t.Text)
		}
	}
	r, err := ParseReply(text.String())
	return r, usage, err
}

// call makes one attempt and, after a 5xx or 529 (overloaded), one more. Timeouts, 4xx and 429 are
// not retried. Both attempts fit in totalDeadline.
func (a *ClaudeAnalyzer) call(ctx context.Context, params anthropic.MessageNewParams) (*anthropic.Message, error) {
	ctx, cancel := context.WithTimeout(ctx, totalDeadline)
	defer cancel()
	for n := 1; ; n++ {
		actx, acancel := context.WithTimeout(ctx, a.attempt)
		resp, err := a.client.Messages.New(actx, params)
		acancel()
		if err == nil {
			return resp, nil
		}
		var apierr *anthropic.Error
		if n >= 2 || ctx.Err() != nil || !errors.As(err, &apierr) || apierr.StatusCode < 500 {
			return nil, err
		}
		select {
		case <-time.After(a.backoff):
		case <-ctx.Done():
			return nil, err
		}
	}
}
