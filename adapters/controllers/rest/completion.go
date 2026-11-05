package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"supportai/internal/model"
	"supportai/internal/ports/inbound"
	"time"
)

func RegisterCompletion(mux *http.ServeMux, service inbound.CompletionService) {
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if err != nil {
			completionError(w, model.InvalidModel("request body exceeds limit or cannot be read"))
			return
		}
		req, err := model.DecodeCompletionRequest(body)
		if err != nil {
			completionError(w, err)
			return
		}
		req.RequestID = r.Header.Get("X-Request-ID")
		if !req.Stream {
			result, err := service.Complete(r.Context(), req)
			if err != nil {
				completionError(w, err)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(result)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			completionError(w, &model.ModelFailure{Code: "stream_unavailable", Message: "streaming unavailable", Status: 500})
			return
		}
		started := false
		responseControl := http.NewResponseController(w)
		err = service.Stream(r.Context(), req, func(chunk model.Completion) error {
			if !started {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("X-Accel-Buffering", "no")
				started = true
			}
			data, err := json.Marshal(chunk)
			if err != nil {
				return err
			}
			// Bound a stalled downstream write without imposing a total stream deadline.
			_ = responseControl.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if _, err = fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
				return err
			}
			flusher.Flush()
			return nil
		})
		if err != nil {
			if !started {
				completionError(w, err)
				return
			}
			if r.Context().Err() == nil {
				payload, _ := json.Marshal(completionErrorBody(err))
				fmt.Fprintf(w, "event: error\ndata: %s\n\n", payload)
				flusher.Flush()
			}
			return
		}
		if !started {
			completionError(w, &model.ModelFailure{Code: "incomplete_stream", Message: "provider returned no stream chunks", Status: 502})
			return
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	})
}

func completionErrorBody(err error) map[string]any {
	var failure *model.ModelFailure
	if !errors.As(err, &failure) {
		failure = &model.ModelFailure{Code: "internal_error", Message: "request failed", Status: 500}
	}
	return map[string]any{"error": map[string]any{"message": failure.Message, "type": failure.Code, "code": failure.Code, "param": nil}}
}
func completionError(w http.ResponseWriter, err error) {
	status := 500
	var failure *model.ModelFailure
	if errors.As(err, &failure) {
		status = failure.Status
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(completionErrorBody(err))
}
