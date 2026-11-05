package files

import (
	"fmt"
	"io/fs"
	"supportai/internal/model"
	"time"
)

func (s *Store) loadCustomers(source fs.FS) error {
	var customers []model.Customer
	if err := readJSON(source, "mock_data/customers.json", &customers); err != nil {
		return fmt.Errorf("load customers: %w", err)
	}
	for _, c := range customers {
		if c.ID == "" || s.customers[c.ID].ID != "" {
			return fmt.Errorf("invalid or duplicate customer ID")
		}
		s.customers[c.ID] = c
	}
	return nil
}

func (s *Store) loadHistories(source fs.FS) error {
	var histories []struct {
		UserID   string                 `json:"user_id"`
		Messages []model.HistoryMessage `json:"messages"`
	}
	if err := readJSON(source, "mock_data/histories.json", &histories); err != nil {
		return fmt.Errorf("load histories: %w", err)
	}
	for _, h := range histories {
		if _, ok := s.customers[h.UserID]; !ok {
			return fmt.Errorf("history has unknown customer")
		}
		if _, ok := s.histories[h.UserID]; ok {
			return fmt.Errorf("duplicate history")
		}
		s.histories[h.UserID] = h.Messages
	}
	return nil
}

func (s *Store) loadPayments(source fs.FS) error {
	var payments []struct {
		UserID   string          `json:"user_id"`
		Payments []model.Payment `json:"payments"`
	}
	if err := readJSON(source, "mock_data/payments.json", &payments); err != nil {
		return fmt.Errorf("load payments: %w", err)
	}
	paymentIDs := map[string]bool{}
	for _, entry := range payments {
		if _, ok := s.customers[entry.UserID]; !ok {
			return fmt.Errorf("payment has unknown customer")
		}
		if _, ok := s.payments[entry.UserID]; ok {
			return fmt.Errorf("duplicate customer payment entry")
		}
		if entry.Payments == nil {
			return fmt.Errorf("payments must be an array")
		}
		for _, p := range entry.Payments {
			if p.ID == "" || paymentIDs[p.ID] || p.AmountMinor < 0 || p.Currency != "USD" {
				return fmt.Errorf("invalid or duplicate payment")
			}
			switch p.Status {
			case "pending", "succeeded", "failed", "refunded":
			default:
				return fmt.Errorf("invalid payment status")
			}
			if _, err := time.Parse(time.RFC3339, p.CreatedAt); err != nil {
				return fmt.Errorf("invalid payment timestamp: %w", err)
			}
			paymentIDs[p.ID] = true
		}
		s.payments[entry.UserID] = entry.Payments
	}
	for id := range s.customers {
		if _, ok := s.payments[id]; !ok {
			return fmt.Errorf("customer missing payment fixture")
		}
	}
	return nil
}
