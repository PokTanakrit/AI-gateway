package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// CompletionRequest is the supported model-call subset, independent of any SDK.
type CompletionRequest struct {
	RequestID           string          `json:"-"`
	Model               string          `json:"model"`
	Messages            []ChatMessage   `json:"messages"`
	Tools               []FunctionTool  `json:"tools,omitempty"`
	ToolChoice          json.RawMessage `json:"tool_choice,omitempty"`
	ResponseFormat      json.RawMessage `json:"response_format,omitempty"`
	Stream              bool            `json:"stream,omitempty"`
	StreamOptions       *StreamOptions  `json:"stream_options,omitempty"`
	Temperature         *float64        `json:"temperature,omitempty"`
	TopP                *float64        `json:"top_p,omitempty"`
	MaxCompletionTokens *int            `json:"max_completion_tokens,omitempty"`
	ParallelToolCalls   *bool           `json:"parallel_tool_calls,omitempty"`
}
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}
type ChatMessage struct {
	Role       string     `json:"role"`
	Content    *string    `json:"content,omitempty"`
	Name       string     `json:"name,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
}
type ToolCall struct {
	Index    *int         `json:"index,omitempty"`
	ID       string       `json:"id,omitempty"`
	Type     string       `json:"type,omitempty"`
	Function FunctionCall `json:"function"`
}
type FunctionCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}
type FunctionTool struct {
	Type     string             `json:"type"`
	Function FunctionDefinition `json:"function"`
}
type FunctionDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
	Strict      *bool           `json:"strict,omitempty"`
}
type Completion struct {
	ID                string             `json:"id"`
	Object            string             `json:"object"`
	Created           int64              `json:"created"`
	Model             string             `json:"model"`
	Choices           []CompletionChoice `json:"choices"`
	Usage             json.RawMessage    `json:"usage,omitempty"`
	SystemFingerprint string             `json:"system_fingerprint,omitempty"`
	ServiceTier       string             `json:"service_tier,omitempty"`
}
type CompletionChoice struct {
	Index        int             `json:"index"`
	Message      *OutputMessage  `json:"message,omitempty"`
	Delta        *OutputMessage  `json:"delta,omitempty"`
	FinishReason *string         `json:"finish_reason"`
	Logprobs     json.RawMessage `json:"logprobs,omitempty"`
}
type OutputMessage struct {
	Role      string     `json:"role,omitempty"`
	Content   *string    `json:"content,omitempty"`
	Refusal   *string    `json:"refusal,omitempty"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
}
type ModelFailure struct {
	Code    string
	Message string
	Status  int
}

func (e *ModelFailure) Error() string { return e.Code + ": " + e.Message }
func InvalidModel(message string) error {
	return &ModelFailure{Code: "invalid_request_error", Message: message, Status: 400}
}

func (r CompletionRequest) Validate() error {
	if r.Model != "support-default" {
		return InvalidModel("model must be support-default")
	}
	if len(r.Messages) == 0 || len(r.Messages) > 500 {
		return InvalidModel("messages must contain 1 to 500 entries")
	}
	for _, m := range r.Messages {
		switch m.Role {
		case "system", "developer", "user", "assistant", "tool":
		default:
			return InvalidModel("unsupported message role")
		}
		if m.Content == nil && len(m.ToolCalls) == 0 {
			return InvalidModel("message requires content or tool_calls")
		}
		if m.Role == "tool" && m.ToolCallID == "" {
			return InvalidModel("tool message requires tool_call_id")
		}
		if len(m.ToolCalls) > 0 && m.Role != "assistant" {
			return InvalidModel("only assistant messages may contain tool_calls")
		}
		for _, t := range m.ToolCalls {
			if t.Type != "function" || t.ID == "" || t.Function.Name == "" || !json.Valid([]byte(t.Function.Arguments)) {
				return InvalidModel("invalid function tool call")
			}
		}
	}
	for _, t := range r.Tools {
		if t.Type != "function" || t.Function.Name == "" || !json.Valid(t.Function.Parameters) {
			return InvalidModel("invalid function tool definition")
		}
	}
	if r.StreamOptions != nil && !r.Stream {
		return InvalidModel("stream_options requires stream=true")
	}
	if r.Temperature != nil && (*r.Temperature < 0 || *r.Temperature > 2) {
		return InvalidModel("temperature must be between 0 and 2")
	}
	if r.TopP != nil && (*r.TopP < 0 || *r.TopP > 1) {
		return InvalidModel("top_p must be between 0 and 1")
	}
	if r.MaxCompletionTokens != nil && *r.MaxCompletionTokens < 1 {
		return InvalidModel("max_completion_tokens must be positive")
	}
	if len(r.ToolChoice) > 0 {
		var choice string
		if json.Unmarshal(r.ToolChoice, &choice) == nil {
			if choice != "auto" && choice != "none" && choice != "required" {
				return InvalidModel("unsupported tool_choice")
			}
		} else {
			var named struct {
				Type     string `json:"type"`
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			}
			if err := strictJSON(r.ToolChoice, &named); err != nil || named.Type != "function" || named.Function.Name == "" {
				return InvalidModel("invalid named tool_choice")
			}
		}
	}
	if len(r.ResponseFormat) > 0 {
		var format struct {
			Type       string `json:"type"`
			JSONSchema *struct {
				Name        string          `json:"name"`
				Description string          `json:"description,omitempty"`
				Schema      json.RawMessage `json:"schema"`
				Strict      *bool           `json:"strict,omitempty"`
			} `json:"json_schema,omitempty"`
		}
		if err := strictJSON(r.ResponseFormat, &format); err != nil {
			return InvalidModel("invalid response_format")
		}
		switch format.Type {
		case "text", "json_object":
			if format.JSONSchema != nil {
				return InvalidModel("json_schema requires type=json_schema")
			}
		case "json_schema":
			if format.JSONSchema == nil || format.JSONSchema.Name == "" || !json.Valid(format.JSONSchema.Schema) {
				return InvalidModel("json_schema requires name and schema")
			}
		default:
			return InvalidModel("unsupported response_format")
		}
	}
	return nil
}

// DecodeCompletionRequest rejects unsupported fields at all typed levels.
func DecodeCompletionRequest(data []byte) (CompletionRequest, error) {
	var req CompletionRequest
	if err := strictJSON(data, &req); err != nil {
		return req, InvalidModel(fmt.Sprintf("invalid request JSON: %v", err))
	}
	return req, req.Validate()
}

func strictJSON(data []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected one JSON value")
	}
	return nil
}
