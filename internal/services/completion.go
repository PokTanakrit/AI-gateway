package services

import (
	"context"
	"supportai/internal/model"
	"supportai/internal/ports/inbound"
	"supportai/internal/ports/outbound"
)

type completionService struct{ provider outbound.ModelProvider }

func NewCompletion(provider outbound.ModelProvider) inbound.CompletionService {
	return &completionService{provider: provider}
}
func (s *completionService) Complete(ctx context.Context, r model.CompletionRequest) (model.Completion, error) {
	if err := r.Validate(); err != nil {
		return model.Completion{}, err
	}
	return s.provider.Complete(ctx, r)
}
func (s *completionService) Stream(ctx context.Context, r model.CompletionRequest, emit func(model.Completion) error) error {
	if err := r.Validate(); err != nil {
		return err
	}
	return s.provider.Stream(ctx, r, emit)
}
