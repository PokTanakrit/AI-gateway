package rest

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func trafficEvents(t *testing.T, logs *bytes.Buffer) []map[string]any {
	t.Helper()
	var events []map[string]any
	d := json.NewDecoder(logs)
	for d.More() {
		var event map[string]any
		if err := d.Decode(&event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	if len(events) != 2 {
		t.Fatalf("expected request and response events: %v", events)
	}
	return events
}

func TestTrafficLoggingPreservesBodiesAndRedactsKey(t *testing.T) {
	var logs bytes.Buffer
	body := `{"message":"hello","key":"private-api-key"}`
	h := LogTraffic(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != body {
			t.Fatalf("request changed: %s %v", data, err)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(data)
	}), slog.New(slog.NewJSONHandler(&logs, nil)), "private-api-key")
	r := httptest.NewRequest("POST", "/echo?token=query-secret", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer header-secret")
	r.Header.Set("X-Request-ID", "req-123")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 201 || w.Body.String() != body {
		t.Fatalf("response changed: %d %s", w.Code, w.Body.String())
	}
	for _, secret := range []string{"private-api-key", "header-secret", "query-secret"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("log contains secret %s", secret)
		}
	}
	events := trafficEvents(t, &logs)
	if events[0]["msg"] != "http request" || events[1]["status"] != float64(201) || events[1]["request_id"] != "req-123" || events[1]["request_body"] != events[1]["response_body"] {
		t.Fatal(events)
	}
}

func TestTrafficLoggingBoundsCaptureWithoutTruncatingTraffic(t *testing.T) {
	var logs bytes.Buffer
	body := strings.Repeat("x", trafficBodyLimit+100)
	h := LogTraffic(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(w, r.Body)
	}), slog.New(slog.NewJSONHandler(&logs, nil)), "")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/echo", strings.NewReader(body)))
	if w.Body.String() != body {
		t.Fatal("traffic was truncated")
	}
	event := trafficEvents(t, &logs)[1]
	for _, prefix := range []string{"request", "response"} {
		if len(event[prefix+"_body"].(string)) != trafficBodyLimit || event[prefix+"_body_truncated"] != true {
			t.Fatal(event)
		}
	}
}

func TestTrafficLoggingPreservesCompletionValidationAndStreaming(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(map[bool]string{false: "invalid", true: "stream"}[stream], func(t *testing.T) {
			var logs bytes.Buffer
			mux := http.NewServeMux()
			RegisterCompletion(mux, &fakeCompletion{stream: nil})
			body := `{"model":"invalid","messages":[]}`
			want := http.StatusBadRequest
			if stream {
				// Exercise SSE flushing through the logging wrapper.
				mux = http.NewServeMux()
				mux.HandleFunc("POST /", func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, "data: first\n\n")
					if err := http.NewResponseController(w).Flush(); err != nil {
						t.Error(err)
					}
					_, _ = io.WriteString(w, "data: [DONE]\n\n")
				})
				want = http.StatusOK
			}
			h := LogTraffic(mux, slog.New(slog.NewJSONHandler(&logs, nil)), "")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
			if w.Code != want || (stream && (!w.Flushed || !strings.Contains(w.Body.String(), "[DONE]"))) {
				t.Fatalf("unexpected response: %d %s", w.Code, w.Body.String())
			}
			event := trafficEvents(t, &logs)[1]
			if event["response_body"] != w.Body.String() || event["status"] != float64(want) {
				t.Fatal(event)
			}
		})
	}
}
