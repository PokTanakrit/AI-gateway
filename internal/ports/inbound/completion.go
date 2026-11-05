package inbound

import (
	"context"
	"supportai/internal/model"
)

type CompletionService interface {
	Complete(context.Context, model.CompletionRequest) (model.Completion, error)
	Stream(context.Context, model.CompletionRequest, func(model.Completion) error) error
}
