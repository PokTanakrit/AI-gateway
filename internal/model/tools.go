package model

import "encoding/json"

type Customer struct {
	ID      string `json:"id"`
	Plan    string `json:"plan"`
	Region  string `json:"region"`
	Seats   int    `json:"seats"`
	History string `json:"history"`
}
type HistoryMessage struct {
	ID      string `json:"id"`
	When    string `json:"when"`
	Content string `json:"content"`
}
type CustomerHistory struct {
	Customer Customer         `json:"customer"`
	Messages []HistoryMessage `json:"messages"`
	Found    bool             `json:"found"`
}
type Payment struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	CreatedAt   string `json:"created_at"`
}

type CustomerPayment struct {
	CustomerID string    `json:"customer_id"`
	Found      bool      `json:"found"`
	Source     string    `json:"source"`
	Payments   []Payment `json:"payments"`
}

type Document struct {
	ID      string `json:"id"`
	Topic   string `json:"topic"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Content string `json:"content,omitempty"`
}
type ToolRequest struct {
	UserID    string          `json:"user_id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}
type ToolFailure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"-"`
}

func (e *ToolFailure) Error() string { return e.Message }
func InvalidTool(message string) error {
	return &ToolFailure{Code: "invalid_tool_request", Message: message, Status: 400}
}
