package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"supportai/internal/model"
)

func testProvider(t *testing.T, handler http.HandlerFunc) *Provider {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	p := New("test-key", "configured-model", 3, time.Second)
	p.client = sdk.NewClient(option.WithAPIKey("test-key"), option.WithBaseURL(server.URL+"/"), option.WithMaxRetries(0))
	return p
}
func request() model.CompletionRequest {
	text := "hello"
	return model.CompletionRequest{Model: "support-default", Messages: []model.ChatMessage{{Role: "user", Content: &text}}}
}
func chunk(delta, finish string) string {
	return fmt.Sprintf(`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"configured-model","choices":[{"index":0,"delta":%s,"finish_reason":%s}]}`+"\n\n", delta, finish)
}

func TestCompleteResolvesAliasAndKeepsTools(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		var body model.CompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Model != "configured-model" || len(body.Tools) != 1 || body.Tools[0].Function.Name != "lookup" {
			t.Errorf("unexpected body: %+v", body)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("missing provider authorization")
		}
		fmt.Fprint(w, `{"id":"c1","object":"chat.completion","created":1,"model":"configured-model","choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"id":"tool1","type":"function","function":{"name":"lookup","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"total_tokens":5}}`)
	})
	req := request()
	req.Tools = []model.FunctionTool{{Type: "function", Function: model.FunctionDefinition{Name: "lookup", Parameters: json.RawMessage(`{"type":"object"}`)}}}
	result, err := p.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if result.Choices[0].Message.ToolCalls[0].ID != "tool1" || string(result.Usage) != `{"total_tokens":5}` {
		t.Fatalf("lost response data: %+v", result)
	}
}

func TestLunaToolsDisableReasoningForChatCompletions(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		tools       bool
		wantEffort  string
	}{
		{"luna_with_tools", "gpt-5.6-luna", true, "none"},
		{"luna_without_tools", "gpt-5.6-luna", false, ""},
		{"other_model_with_tools", "configured-model", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				var effort string
				if raw, ok := body["reasoning_effort"]; ok {
					if err := json.Unmarshal(raw, &effort); err != nil {
						t.Error(err)
					}
					if tc.wantEffort == "" {
						t.Error("unexpected reasoning_effort for unaffected request")
					}
				}
				if effort != tc.wantEffort {
					t.Errorf("reasoning_effort = %q, want %q", effort, tc.wantEffort)
					w.WriteHeader(http.StatusBadRequest)
					fmt.Fprint(w, `{"error":{"message":"Function tools require reasoning_effort none","type":"invalid_request_error","param":"reasoning_effort"}}`)
					return
				}
				if string(body["model"]) != fmt.Sprintf("%q", tc.model) || len(body["messages"]) == 0 || (len(body["tools"]) > 0) != tc.tools {
					t.Error("model, messages or tools changed in outgoing request")
				}
				fmt.Fprint(w, `{"id":"c1","object":"chat.completion","created":1,"model":"test","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
			})
			p.model = tc.model
			req := request()
			if tc.tools {
				req.Tools = []model.FunctionTool{{Type: "function", Function: model.FunctionDefinition{Name: "lookup", Parameters: json.RawMessage(`{"type":"object"}`)}}}
			}
			if _, err := p.Complete(context.Background(), req); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStreamPreservesToolFragmentsAndUsage(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"tool1","type":"function","function":{"name":"lookup","arguments":"{\"id\":"}}]}`, `null`))
		fmt.Fprint(w, chunk(`{"tool_calls":[{"index":0,"function":{"arguments":"\"one\"}"}}]}`, `null`))
		fmt.Fprint(w, chunk(`{}`, `"tool_calls"`))
		fmt.Fprint(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"configured-model\",\"choices\":[],\"usage\":{\"total_tokens\":5}}\n\ndata: [DONE]\n\n")
	})
	var chunks []model.Completion
	err := p.Stream(context.Background(), request(), func(c model.Completion) error { chunks = append(chunks, c); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 4 {
		t.Fatalf("chunks = %d", len(chunks))
	}
	args := chunks[0].Choices[0].Delta.ToolCalls[0].Function.Arguments + chunks[1].Choices[0].Delta.ToolCalls[0].Function.Arguments
	if args != `{"id":"one"}` || len(chunks[3].Choices) != 0 {
		t.Fatalf("fragments changed: %q", args)
	}
}

func TestStreamRejectsIncompleteAndMalformedResponses(t *testing.T) {
	for name, body := range map[string]string{
		"missing_done":        chunk(`{"content":"partial"}`, `null`),
		"finish_without_done": chunk(`{}`, `"stop"`),
		"done_without_finish": chunk(`{"content":"partial"}`, `null`) + "data: [DONE]\n\n",
		"unterminated_done":   chunk(`{}`, `"stop"`) + "data: [DONE]\n",
		"malformed":           "data: {broken}\n\n",
		"length":              chunk(`{}`, `"length"`) + "data: [DONE]\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, body)
			})
			err := p.Stream(context.Background(), request(), func(model.Completion) error { return nil })
			if err == nil {
				t.Fatal("accepted invalid stream")
			}
		})
	}
}

func TestStreamDoesNotRetryAfterChunkAndCancelsUpstream(t *testing.T) {
	var calls atomic.Int32
	cancelled := make(chan struct{})
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, chunk(`{"content":"hello"}`, `null`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(cancelled)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := p.Stream(ctx, request(), func(model.Completion) error { cancel(); return errors.New("consumer stopped") })
	if err == nil {
		t.Fatal("expected consumer failure")
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("upstream not cancelled")
	}
	if calls.Load() != 1 {
		t.Fatalf("replayed stream %d times", calls.Load())
	}
}

func TestRetryBudgetAndSanitizedErrors(t *testing.T) {
	var calls atomic.Int32
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(503)
		fmt.Fprint(w, `{"error":{"message":"secret customer content","type":"server_error"}}`)
	})
	_, err := p.Complete(context.Background(), request())
	if calls.Load() != 3 {
		t.Fatalf("attempts %d", calls.Load())
	}
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("unsafe error: %v", err)
	}
}

func TestInvalidKeyIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(401)
		fmt.Fprint(w, `{"error":{"message":"bad key","type":"authentication_error"}}`)
	})
	_, err := p.Complete(context.Background(), request())
	if err == nil || calls.Load() != 1 {
		t.Fatalf("err %v calls %d", err, calls.Load())
	}
}

func TestRejectedRequestLogsDiagnosticsWithoutExposingThemToClient(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	var calls atomic.Int32
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-ID", "req_provider_test")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":{"message":"Unsupported schema for triage_result","type":"invalid_request_error","code":"invalid_json_schema","param":"response_format"}}`)
	})
	req := request()
	req.RequestID = "business-test"
	_, err := p.Complete(context.Background(), req)
	if err == nil || calls.Load() != 1 {
		t.Fatalf("err %v calls %d", err, calls.Load())
	}
	if strings.Contains(err.Error(), "Unsupported schema") {
		t.Fatalf("provider diagnostics leaked to client: %v", err)
	}
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		if entry["msg"] != "OpenAI rejected request" {
			continue
		}
		for key, want := range map[string]any{
			"request_id": "business-test", "provider_request_id": "req_provider_test",
			"status": float64(400), "attempt": float64(1), "model": "configured-model",
			"type": "invalid_request_error", "code": "invalid_json_schema",
			"param": "response_format", "message": "Unsupported schema for triage_result",
		} {
			if entry[key] != want {
				t.Errorf("%s = %v, want %v", key, entry[key], want)
			}
		}
		if strings.Contains(logs.String(), "test-key") || strings.Contains(logs.String(), "Authorization") {
			t.Error("credentials included in diagnostics")
		}
		return
	}
	t.Fatal("missing provider error diagnostics")
}

func TestStreamEmitsBeforeProviderCompletes(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, chunk(`{"content":"first"}`, `null`))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, chunk(`{}`, `"stop"`)+"data: [DONE]\n\n")
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- p.Stream(ctx, request(), func(model.Completion) error {
			select {
			case first <- struct{}{}:
			default:
			}
			return nil
		})
	}()
	select {
	case <-first:
		cancel()
	case <-time.After(time.Second):
		t.Fatal("first chunk buffered until completion")
	}
	if err := <-done; err == nil {
		t.Fatal("cancelled partial stream succeeded")
	}
}

func TestStructuredOutputRejectsInvalidJSON(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"not json"},"finish_reason":"stop"}]}`)
	})
	req := request()
	req.ResponseFormat = json.RawMessage(`{"type":"json_object"}`)
	if _, err := p.Complete(context.Background(), req); err == nil {
		t.Fatal("accepted invalid structured output")
	}
}

func TestStructuredOutputValidatesSchema(t *testing.T) {
	for name, content := range map[string]string{"wrong_property_type": `{"count":"one"}`, "missing_required": `{}`, "extra_property": `{"count":1,"unexpected":true}`, "valid": `{"count":1}`} {
		t.Run(name, func(t *testing.T) {
			p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
				encoded, _ := json.Marshal(content)
				fmt.Fprintf(w, `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":%s},"finish_reason":"stop"}]}`, encoded)
			})
			req := request()
			req.ResponseFormat = json.RawMessage(`{"type":"json_schema","json_schema":{"name":"test","strict":true,"schema":{"type":"object","properties":{"count":{"type":"integer"}},"required":["count"],"additionalProperties":false}}}`)
			_, err := p.Complete(context.Background(), req)
			if (err == nil) != (name == "valid") {
				t.Fatalf("content %s error %v", content, err)
			}
		})
	}
}

func TestStreamSchemaFailurePreventsSuccessfulCompletion(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, chunk(`{"content":"{}"}`, `null`)+chunk(`{}`, `"stop"`)+"data: [DONE]\n\n")
	})
	req := request()
	req.ResponseFormat = json.RawMessage(`{"type":"json_schema","json_schema":{"name":"test","schema":{"type":"object","required":["answer"]}}}`)
	if err := p.Stream(context.Background(), req, func(model.Completion) error { return nil }); err == nil {
		t.Fatal("stream with missing required property completed")
	}
}

func TestExternalSchemaReferenceRejectedBeforeProvider(t *testing.T) {
	var calls atomic.Int32
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1) })
	req := request()
	req.ResponseFormat = json.RawMessage(`{"type":"json_schema","json_schema":{"name":"test","schema":{"$ref":"file:///etc/passwd"}}}`)
	if _, err := p.Complete(context.Background(), req); err == nil || calls.Load() != 0 {
		t.Fatalf("error %v calls %d", err, calls.Load())
	}
}

func TestRetryAfterBeyondBudgetDoesNotRetryEarly(t *testing.T) {
	for _, retryAfter := range []string{"120", time.Now().Add(120 * time.Second).UTC().Format(http.TimeFormat)} {
		var calls atomic.Int32
		p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Retry-After", retryAfter)
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"message":"limited","type":"rate_limit_error"}}`)
		})
		start := time.Now()
		_, err := p.Complete(context.Background(), request())
		if err == nil || calls.Load() != 1 || time.Since(start) > time.Second {
			t.Fatalf("delay %q: err %v calls %d duration %s", retryAfter, err, calls.Load(), time.Since(start))
		}
	}
}

func TestStreamPreservesInterleavedMultipleToolCalls(t *testing.T) {
	p := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, chunk(`{"tool_calls":[{"index":0,"id":"first","type":"function","function":{"name":"lookup","arguments":"{\"id\":"}},{"index":1,"id":"second","type":"function","function":{"name":"search","arguments":"{\"query\":"}}]}`, `null`))
		fmt.Fprint(w, chunk(`{"tool_calls":[{"index":1,"function":{"arguments":"\"abc\"}"}},{"index":0,"function":{"arguments":"1}"}}]}`, `null`))
		fmt.Fprint(w, chunk(`{}`, `"tool_calls"`)+"data: [DONE]\n\n")
	})
	arguments := map[int]string{}
	ids := map[int]string{}
	err := p.Stream(context.Background(), request(), func(c model.Completion) error {
		for _, choice := range c.Choices {
			for _, call := range choice.Delta.ToolCalls {
				arguments[*call.Index] += call.Function.Arguments
				ids[*call.Index] += call.ID
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if arguments[0] != `{"id":1}` || arguments[1] != `{"query":"abc"}` || ids[0] != "first" || ids[1] != "second" {
		t.Fatalf("lost call association: arguments %v ids %v", arguments, ids)
	}
}

func TestCompleteRejectsEmptyMalformedAndTruncatedResults(t *testing.T) {
	for name, body := range map[string]string{
		"malformed":          `{broken`,
		"empty_choices":      `{"id":"c1","object":"chat.completion","choices":[]}`,
		"empty_content":      `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":""},"finish_reason":"stop"}]}`,
		"length":             `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"partial"},"finish_reason":"length"}]}`,
		"bad_tool_arguments": `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"id":"tool1","type":"function","function":{"name":"lookup","arguments":"{"}}]},"finish_reason":"tool_calls"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			p := testProvider(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) })
			if _, err := p.Complete(context.Background(), request()); err == nil {
				t.Fatal("accepted invalid completion")
			}
		})
	}
}
