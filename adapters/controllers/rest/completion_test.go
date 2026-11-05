package rest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"supportai/internal/model"
)

type fakeCompletion struct {
	stream func(context.Context, model.CompletionRequest, func(model.Completion) error) error
	called bool
}

func (f *fakeCompletion) Complete(context.Context, model.CompletionRequest) (model.Completion, error) {
	f.called = true
	return model.Completion{}, nil
}
func (f *fakeCompletion) Stream(ctx context.Context, r model.CompletionRequest, emit func(model.Completion) error) error {
	f.called = true
	return f.stream(ctx, r, emit)
}
func TestCompletionRejectsUnsupportedFieldsBeforeProvider(t *testing.T) {
	for _, body := range []string{
		`{"model":"support-default","messages":[{"role":"user","content":"hi"}],"n":2}`,
		`{"model":"support-default","messages":[{"role":"user","content":"hi","image_url":"url"}]}`,
		`{"model":"arbitrary-model","messages":[{"role":"user","content":"hi"}]}`,
		`{"model":"support-default","messages":[{"role":"user","content":"hi"}],"stream_options":{"include_usage":true}}`,
		`{"model":"support-default","messages":[{"role":"user","content":"hi"}],"response_format":{"type":"invalid"}}`,
	} {
		f := &fakeCompletion{}
		mux := http.NewServeMux()
		RegisterCompletion(mux, f)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		if w.Code != 400 || f.called {
			t.Errorf("body %s: status %d called %v", body, w.Code, f.called)
		}
	}
}
func TestStreamErrorAfterStartNeverSendsDone(t *testing.T) {
	f := &fakeCompletion{stream: func(ctx context.Context, r model.CompletionRequest, emit func(model.Completion) error) error {
		text := "partial"
		if err := emit(model.Completion{ID: "c1", Object: "chat.completion.chunk", Choices: []model.CompletionChoice{{Delta: &model.OutputMessage{Content: &text}}}}); err != nil {
			return err
		}
		return errors.New("private failure")
	}}
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	RegisterCompletion(mux, f)
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"support-default","messages":[{"role":"user","content":"hi"}],"stream":true}`)))
	if w.Code != 200 || !w.Flushed || !strings.Contains(w.Body.String(), "event: error") || strings.Contains(w.Body.String(), "[DONE]") || strings.Contains(w.Body.String(), "private failure") {
		t.Fatalf("bad stream: %d %s", w.Code, w.Body.String())
	}
}
func TestStreamFailureBeforeStartReturnsHTTPError(t *testing.T) {
	f := &fakeCompletion{stream: func(context.Context, model.CompletionRequest, func(model.Completion) error) error {
		return &model.ModelFailure{Code: "dependency_failure", Message: "provider unavailable", Status: 502}
	}}
	w := httptest.NewRecorder()
	mux := http.NewServeMux()
	RegisterCompletion(mux, f)
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"support-default","messages":[{"role":"user","content":"hi"}],"stream":true}`)))
	if w.Code != 502 || strings.Contains(w.Header().Get("Content-Type"), "event-stream") {
		t.Fatalf("bad response %d %s", w.Code, w.Body.String())
	}
}
