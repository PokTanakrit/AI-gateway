package files

import (
	"encoding/json"
	"io/fs"
	"sort"
	"supportai/internal/model"
)

type Store struct {
	customers map[string]model.Customer
	histories map[string][]model.HistoryMessage
	documents map[string]model.Document
	payments  map[string][]model.Payment
}

func Load(source fs.FS) (*Store, error) {
	s := &Store{
		customers: make(map[string]model.Customer),
		histories: make(map[string][]model.HistoryMessage),
		payments:  make(map[string][]model.Payment),
		documents: make(map[string]model.Document),
	}
	for _, load := range []func(fs.FS) error{
		s.loadCustomers,
		s.loadHistories,
		s.loadPayments,
		s.loadKnowledge,
	} {
		if err := load(source); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func readJSON(source fs.FS, name string, out any) error {
	data, err := fs.ReadFile(source, name)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func (s *Store) CustomerHistory(id string) model.CustomerHistory {
	c, ok := s.customers[id]
	messages := []model.HistoryMessage{}
	if !ok {
		c = model.Customer{ID: id, Plan: "unknown", Region: "unknown", History: "unknown"}
	} else {
		messages = append(messages, s.histories[id]...)
	}
	return model.CustomerHistory{Customer: c, Messages: messages, Found: ok}
}
func (s *Store) CustomerPayment(id string) model.CustomerPayment {
	_, found := s.customers[id]
	return model.CustomerPayment{CustomerID: id, Found: found, Source: "mock", Payments: append([]model.Payment{}, s.payments[id]...)}
}

func (s *Store) ListKnowledge(topic string) ([]model.Document, error) {
	docs := []model.Document{}
	for _, d := range s.documents {
		if topic == "" || topic == d.Topic {
			d.Content = ""
			docs = append(docs, d)
		}
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].ID < docs[j].ID })
	if len(docs) == 0 {
		return nil, &model.ToolFailure{Code: "unknown_topic", Message: "unknown knowledge topic", Status: 404}
	}
	return docs, nil
}
func (s *Store) ReadKnowledge(id string) (model.Document, error) {
	d, ok := s.documents[id]
	if !ok {
		return d, &model.ToolFailure{Code: "unknown_document", Message: "unknown document ID", Status: 404}
	}
	return d, nil
}
