package openai

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	sdk "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"supportai/internal/model"
)

type Provider struct {
	client   sdk.Client
	model    string
	timeout  time.Duration
	attempts int
}

func New(apiKey, modelName string, attempts int, timeout time.Duration) *Provider {
	return &Provider{client: sdk.NewClient(option.WithAPIKey(apiKey), option.WithBaseURL("https://api.openai.com/v1/"), option.WithMaxRetries(0)), model: modelName, timeout: timeout, attempts: attempts}
}

func (p *Provider) request(ctx context.Context, req model.CompletionRequest) (*http.Response, error) {
	req.Model = p.model
	payload := struct {
		model.CompletionRequest
		ReasoningEffort string `json:"reasoning_effort,omitempty"`
	}{CompletionRequest: req}
	// This model requires reasoning to be disabled for Chat Completions tools.
	if p.model == "gpt-5.6-luna" && len(req.Tools) > 0 {
		payload.ReasoningEffort = "none"
	}
	var last error
	delay := 100 * time.Millisecond
	for attempt := 0; attempt < p.attempts; attempt++ {
		if attempt > 0 {
			if deadline, ok := ctx.Deadline(); ok && delay >= time.Until(deadline) {
				return nil, modelError(last)
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, modelError(ctx.Err())
			case <-timer.C:
			}
		}
		var response *http.Response
		last = p.client.Execute(ctx, http.MethodPost, "chat/completions", payload, &response)
		if response != nil {
			slog.InfoContext(ctx, "model provider response", "request_id", req.RequestID, "provider_request_id", response.Header.Get("X-Request-ID"), "status", response.StatusCode, "attempt", attempt+1)
		}
		if last == nil {
			return response, nil
		}
		var apiErr *sdk.Error
		if errors.As(last, &apiErr) {
			providerRequestID := ""
			if response != nil {
				providerRequestID = response.Header.Get("X-Request-ID")
			}
			// Provider diagnostics stay in server logs, not in client-facing errors.
			slog.ErrorContext(ctx, "OpenAI rejected request",
				"request_id", req.RequestID,
				"provider_request_id", providerRequestID,
				"status", apiErr.StatusCode,
				"attempt", attempt+1,
				"model", p.model,
				"type", apiErr.Type,
				"code", apiErr.Code,
				"param", apiErr.Param,
				"message", apiErr.Message,
			)
		}
		if response != nil && response.Body != nil {
			response.Body.Close()
		}
		delay = time.Duration(1<<min(attempt, 3)) * 100 * time.Millisecond
		if response != nil {
			if seconds, err := strconv.ParseFloat(response.Header.Get("Retry-After"), 64); err == nil && seconds >= 0 && !math.IsNaN(seconds) {
				if seconds >= float64(math.MaxInt64)/float64(time.Second) {
					return nil, modelError(last)
				}
				delay = max(delay, time.Duration(seconds*float64(time.Second)))
			} else if until, err := http.ParseTime(response.Header.Get("Retry-After")); err == nil {
				delay = max(delay, time.Until(until))
			}
		}
		if errors.As(last, &apiErr) {
			if apiErr.StatusCode != 408 && apiErr.StatusCode != 409 && apiErr.StatusCode != 429 && apiErr.StatusCode < 500 {
				break
			}
		} else if ctx.Err() != nil {
			break
		}
	}
	return nil, modelError(last)
}

func (p *Provider) Complete(ctx context.Context, req model.CompletionRequest) (model.Completion, error) {
	if _, err := compileStructured(req); err != nil {
		return model.Completion{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	req.Stream = false
	req.StreamOptions = nil
	response, err := p.request(ctx, req)
	if err != nil {
		return model.Completion{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 8<<20+1))
	if err != nil {
		return model.Completion{}, modelError(err)
	}
	if len(body) > 8<<20 {
		return model.Completion{}, invalidResponse()
	}
	var result model.Completion
	if json.Unmarshal(body, &result) != nil || result.Object != "chat.completion" || result.ID == "" || len(result.Choices) != 1 {
		return model.Completion{}, invalidResponse()
	}
	c := result.Choices[0]
	if c.Index != 0 || c.Message == nil || c.FinishReason == nil || !validFinish(*c.FinishReason) {
		return model.Completion{}, invalidResponse()
	}
	if *c.FinishReason == "length" || *c.FinishReason == "content_filter" {
		return model.Completion{}, &model.ModelFailure{Code: "incomplete_completion", Message: "provider did not produce a complete result", Status: 502}
	}
	if (c.Message.Content == nil || *c.Message.Content == "") && (c.Message.Refusal == nil || *c.Message.Refusal == "") && len(c.Message.ToolCalls) == 0 {
		return model.Completion{}, invalidResponse()
	}
	if c.Message.Role != "assistant" || (*c.FinishReason == "tool_calls" && len(c.Message.ToolCalls) == 0) {
		return model.Completion{}, invalidResponse()
	}
	for _, call := range c.Message.ToolCalls {
		if !validOutputCall(call) {
			return model.Completion{}, invalidResponse()
		}
	}
	if err := validateStructured(req, c.Message); err != nil {
		return model.Completion{}, err
	}
	logUsage(ctx, result.Usage, req.RequestID)
	return result, nil
}

func (p *Provider) Stream(ctx context.Context, req model.CompletionRequest, emit func(model.Completion) error) error {
	if _, err := compileStructured(req); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	startedAt := time.Now()
	completed := false
	defer func() {
		slog.InfoContext(ctx, "model stream terminated", "request_id", req.RequestID, "completed", completed, "duration_ms", time.Since(startedAt).Milliseconds())
	}()
	req.Stream = true
	response, err := p.request(ctx, req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	media, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if media != "text/event-stream" {
		return invalidResponse()
	}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	var data []string
	eventBytes := 0
	finished := false
	seen := false
	streamID := ""
	var finishReason string
	outputSeen := false
	toolBytes := 0
	toolCalls := map[int]model.ToolCall{}
	var structuredContent strings.Builder
	contentSeen := false
	refusalSeen := false
	consume := func() (bool, error) {
		if len(data) == 0 {
			return false, nil
		}
		payload := strings.Join(data, "\n")
		data = nil
		eventBytes = 0
		if payload == "[DONE]" {
			if !seen || !finished || !outputSeen {
				return false, incompleteStream()
			}
			if finishReason == "tool_calls" && len(toolCalls) == 0 {
				return false, invalidResponse()
			}
			for _, call := range toolCalls {
				if !validOutputCall(call) {
					return false, invalidResponse()
				}
			}
			if contentSeen && !refusalSeen && len(toolCalls) == 0 && len(req.ResponseFormat) > 0 {
				text := structuredContent.String()
				if err := validateStructured(req, &model.OutputMessage{Content: &text}); err != nil {
					return false, err
				}
			}
			return true, nil
		}
		var chunk model.Completion
		if json.Unmarshal([]byte(payload), &chunk) != nil || chunk.Object != "chat.completion.chunk" || chunk.ID == "" || len(chunk.Choices) > 1 {
			return false, invalidResponse()
		}
		if streamID != "" && streamID != chunk.ID {
			return false, invalidResponse()
		}
		streamID = chunk.ID
		if len(chunk.Choices) == 0 {
			if len(chunk.Usage) == 0 || string(chunk.Usage) == "null" {
				return false, invalidResponse()
			}
		} else {
			c := chunk.Choices[0]
			if c.Index != 0 || c.Delta == nil || finished {
				return false, invalidResponse()
			}
			if (c.Delta.Content != nil && *c.Delta.Content != "") || (c.Delta.Refusal != nil && *c.Delta.Refusal != "") || len(c.Delta.ToolCalls) > 0 {
				outputSeen = true
			}
			contentSeen = contentSeen || c.Delta.Content != nil
			refusalSeen = refusalSeen || c.Delta.Refusal != nil
			if len(req.ResponseFormat) > 0 && c.Delta.Content != nil {
				if structuredContent.Len()+len(*c.Delta.Content) > 8<<20 {
					return false, invalidResponse()
				}
				structuredContent.WriteString(*c.Delta.Content)
			}
			for _, call := range c.Delta.ToolCalls {
				if call.Index == nil || *call.Index < 0 || *call.Index >= 128 {
					return false, invalidResponse()
				}
				toolBytes += len(call.ID) + len(call.Type) + len(call.Function.Name) + len(call.Function.Arguments)
				if toolBytes > 2<<20 {
					return false, invalidResponse()
				}
				previous := toolCalls[*call.Index]
				previous.ID += call.ID
				previous.Type += call.Type
				previous.Function.Name += call.Function.Name
				previous.Function.Arguments += call.Function.Arguments
				toolCalls[*call.Index] = previous
			}
			if c.FinishReason != nil {
				if !validFinish(*c.FinishReason) {
					return false, invalidResponse()
				}
				if *c.FinishReason == "length" || *c.FinishReason == "content_filter" {
					return false, incompleteStream()
				}
				finished = true
				finishReason = *c.FinishReason
			}
		}
		if !seen {
			slog.InfoContext(ctx, "model first chunk", "request_id", req.RequestID, "time_to_first_chunk_ms", time.Since(startedAt).Milliseconds())
		}
		seen = true
		if len(chunk.Usage) > 0 {
			logUsage(ctx, chunk.Usage, req.RequestID)
		}
		if err := emit(chunk); err != nil {
			return false, err
		}
		return false, nil
	}
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			done, err := consume()
			if err != nil {
				return err
			}
			if done {
				completed = true
				return nil
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			eventBytes += len(line)
			if eventBytes > 1<<20 {
				return invalidResponse()
			}
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	if scanner.Err() != nil {
		return modelError(scanner.Err())
	}
	// An unterminated SSE event (including [DONE]) is deliberately not accepted.
	return incompleteStream()
}

func validOutputCall(call model.ToolCall) bool {
	return call.ID != "" && call.Type == "function" && call.Function.Name != "" && json.Valid([]byte(call.Function.Arguments))
}
func validateStructured(req model.CompletionRequest, message *model.OutputMessage) error {
	if len(req.ResponseFormat) == 0 || message.Content == nil || message.Refusal != nil || len(message.ToolCalls) > 0 {
		return nil
	}
	var format struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(req.ResponseFormat, &format)
	if format.Type == "json_object" {
		var object map[string]json.RawMessage
		if json.Unmarshal([]byte(*message.Content), &object) != nil || object == nil {
			return invalidResponse()
		}
	}
	if format.Type == "json_schema" {
		schema, err := compileStructured(req)
		if err != nil {
			return err
		}
		instance, err := jsonschema.UnmarshalJSON(strings.NewReader(*message.Content))
		if err != nil || schema.Validate(instance) != nil {
			return invalidResponse()
		}
	}
	return nil
}

func compileStructured(req model.CompletionRequest) (*jsonschema.Schema, error) {
	if len(req.ResponseFormat) == 0 {
		return nil, nil
	}
	var format struct {
		Type       string `json:"type"`
		JSONSchema struct {
			Schema json.RawMessage `json:"schema"`
		} `json:"json_schema"`
	}
	if json.Unmarshal(req.ResponseFormat, &format) != nil {
		return nil, model.InvalidModel("invalid response_format")
	}
	if format.Type != "json_schema" {
		return nil, nil
	}
	document, err := jsonschema.UnmarshalJSON(strings.NewReader(string(format.JSONSchema.Schema)))
	if err != nil {
		return nil, model.InvalidModel("invalid output JSON Schema")
	}
	compiler := jsonschema.NewCompiler()
	// Only the supplied schema and its internal references may be resolved.
	compiler.UseLoader(jsonschema.SchemeURLLoader{})
	const schemaURL = "https://supportai.invalid/output-schema.json"
	if err = compiler.AddResource(schemaURL, document); err != nil {
		return nil, model.InvalidModel("invalid output JSON Schema")
	}
	schema, err := compiler.Compile(schemaURL)
	if err != nil {
		return nil, model.InvalidModel("invalid or unsupported output JSON Schema; external references are disabled")
	}
	return schema, nil
}

func logUsage(ctx context.Context, raw json.RawMessage, requestID string) {
	if len(raw) == 0 || string(raw) == "null" {
		return
	}
	var usage struct {
		Prompt     int64 `json:"prompt_tokens"`
		Completion int64 `json:"completion_tokens"`
		Total      int64 `json:"total_tokens"`
	}
	if json.Unmarshal(raw, &usage) == nil {
		slog.InfoContext(ctx, "model usage", "request_id", requestID, "prompt_tokens", usage.Prompt, "completion_tokens", usage.Completion, "total_tokens", usage.Total)
	}
}

func validFinish(reason string) bool {
	return reason == "stop" || reason == "tool_calls" || reason == "length" || reason == "content_filter"
}
func invalidResponse() error {
	return &model.ModelFailure{Code: "invalid_provider_response", Message: "provider returned an invalid response", Status: 502}
}
func incompleteStream() error {
	return &model.ModelFailure{Code: "incomplete_stream", Message: "provider stream ended without a complete result", Status: 502}
}
func modelError(err error) error {
	if errors.Is(err, context.Canceled) {
		return &model.ModelFailure{Code: "request_cancelled", Message: "request cancelled", Status: 499}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &model.ModelFailure{Code: "dependency_timeout", Message: "provider request timed out", Status: 504}
	}
	var apiErr *sdk.Error
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case 400, 422:
			return &model.ModelFailure{Code: "provider_rejected_request", Message: "provider rejected the model request or options", Status: 400}
		case 429:
			return &model.ModelFailure{Code: "rate_limit_exceeded", Message: "provider rate limit exceeded", Status: 429}
		}
	}
	return &model.ModelFailure{Code: "dependency_failure", Message: "model provider request failed", Status: 502}
}
