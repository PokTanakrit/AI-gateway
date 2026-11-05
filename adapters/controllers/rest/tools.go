package rest

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"supportai/internal/model"
	"supportai/internal/ports/inbound"
)

func RegisterTools(mux *http.ServeMux, service inbound.ToolService) {
	mux.HandleFunc("POST /v1/tools/execute", func(w http.ResponseWriter, r *http.Request) {
		var req model.ToolRequest
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		d.DisallowUnknownFields()
		err := d.Decode(&req)
		if err == nil {
			if d.Decode(new(any)) != io.EOF {
				err = model.InvalidTool("invalid request JSON")
			}
		}
		if err != nil {
			toolError(w, model.InvalidTool("invalid request JSON"))
			return
		}
		result, err := service.Execute(r.Context(), req)
		if err != nil {
			toolError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
	})
}
func toolError(w http.ResponseWriter, err error) {
	var failure *model.ToolFailure
	if !errors.As(err, &failure) {
		failure = &model.ToolFailure{Code: "internal_error", Message: "tool execution failed", Status: 500}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(failure.Status)
	json.NewEncoder(w).Encode(map[string]any{"error": failure})
}
