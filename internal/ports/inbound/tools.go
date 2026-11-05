package inbound

import (
	"context"
	"supportai/internal/model"
)

type ToolService interface {
	Execute(context.Context, model.ToolRequest) (any, error)
}
