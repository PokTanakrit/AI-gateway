package outbound

import (
	"context"
	"supportai/internal/model"
)

type ModelProvider interface {
	Complete(context.Context, model.CompletionRequest) (model.Completion, error)
	Stream(context.Context, model.CompletionRequest, func(model.Completion) error) error
}
