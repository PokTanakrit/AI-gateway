package rest

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

const trafficBodyLimit = 64 << 10

// bodyCapture keeps memory bounded even for large requests and long SSE streams.
type bodyCapture struct {
	data  bytes.Buffer
	total int64
}

func (c *bodyCapture) Write(p []byte) (int, error) {
	c.total += int64(len(p))
	if remaining := trafficBodyLimit - c.data.Len(); remaining > 0 {
		_, _ = c.data.Write(p[:min(len(p), remaining)])
	}
	return len(p), nil
}

type loggedBody struct {
	io.Reader
	io.Closer
}

type loggedResponse struct {
	http.ResponseWriter
	body   bodyCapture
	status int
}

// Unwrap lets ResponseController reach the original writer's deadlines and flush.
func (w *loggedResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *loggedResponse) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	if status >= 200 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *loggedResponse) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(p)
	_, _ = w.body.Write(p[:n])
	return n, err
}

type loggedFlushResponse struct{ *loggedResponse }

func (w *loggedFlushResponse) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

// LogTraffic records inbound HTTP traffic, without logging headers or query strings.
// The configured provider key is redacted even if it appears in a message body.
func LogTraffic(next http.Handler, logger *slog.Logger, providerKey string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		redact := func(s string) string {
			if providerKey != "" {
				return strings.ReplaceAll(s, providerKey, "[REDACTED]")
			}
			return s
		}
		log := logger.With("method", r.Method, "path", redact(r.URL.Path), "request_id", redact(r.Header.Get("X-Request-ID")))
		log.Info("http request")
		var requestBody bodyCapture
		if r.Body != nil {
			r.Body = &loggedBody{Reader: io.TeeReader(r.Body, &requestBody), Closer: r.Body}
		}
		response := &loggedResponse{ResponseWriter: w}
		var writer http.ResponseWriter = response
		if _, ok := w.(http.Flusher); ok {
			writer = &loggedFlushResponse{response}
		}
		next.ServeHTTP(writer, r)
		status := response.status
		if status == 0 {
			status = http.StatusOK
		}
		log.Info("http response",
			"status", status, "duration_ms", float64(time.Since(start).Microseconds())/1000,
			"request_body", redact(requestBody.data.String()),
			"request_body_bytes_read", requestBody.total,
			"request_body_truncated", requestBody.total > trafficBodyLimit,
			"response_body", redact(response.body.data.String()),
			"response_body_bytes", response.body.total,
			"response_body_truncated", response.body.total > trafficBodyLimit)
	})
}
