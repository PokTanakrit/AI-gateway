package services

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"supportai/internal/model"
	"supportai/internal/ports/inbound"
	"supportai/internal/ports/outbound"
)

type tools struct{ repo outbound.ToolRepository }

func NewTools(repo outbound.ToolRepository) inbound.ToolService { return &tools{repo: repo} }
func decodeArgs(raw json.RawMessage, out any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return model.InvalidTool("arguments must be a JSON object")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return model.InvalidTool("invalid tool arguments")
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return model.InvalidTool("invalid tool arguments")
	}
	return nil
}
func (s *tools) Execute(ctx context.Context, req model.ToolRequest) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.UserID) == "" {
		return nil, model.InvalidTool("user_id is required")
	}
	switch req.Name {
	case "check_customer_payment":
		if err := decodeArgs(req.Arguments, &struct{}{}); err != nil {
			return nil, err
		}
		return s.repo.CustomerPayment(req.UserID), nil
	case "get_customer_history":
		if err := decodeArgs(req.Arguments, &struct{}{}); err != nil {
			return nil, err
		}
		return s.repo.CustomerHistory(req.UserID), nil
	case "list_knowledge":
		var a struct {
			Topic *string `json:"topic"`
		}
		if err := decodeArgs(req.Arguments, &a); err != nil {
			return nil, err
		}
		if a.Topic == nil {
			return nil, model.InvalidTool("topic is required")
		}
		return s.repo.ListKnowledge(*a.Topic)
	case "read_knowledge":
		var a struct {
			ID *string `json:"document_id"`
		}
		if err := decodeArgs(req.Arguments, &a); err != nil {
			return nil, err
		}
		if a.ID == nil || strings.TrimSpace(*a.ID) == "" {
			return nil, model.InvalidTool("document_id is required")
		}
		return s.repo.ReadKnowledge(*a.ID)
	default:
		return nil, &model.ToolFailure{Code: "unknown_tool", Message: "unknown tool name", Status: 400}
	}
}
