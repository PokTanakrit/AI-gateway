package outbound

import "supportai/internal/model"

type ToolRepository interface {
	CustomerHistory(string) model.CustomerHistory
	CustomerPayment(string) model.CustomerPayment
	ListKnowledge(string) ([]model.Document, error)
	ReadKnowledge(string) (model.Document, error)
}
