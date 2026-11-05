package app

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"supportai/internal/model"
	"testing"
)

func TestCheckCustomerPaymentEndpoint(t *testing.T) {
	h, err := Handler(Config{OpenAIKey: "test", OpenAIModel: "test", Attempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id       string
		found    bool
		statuses []string
	}{
		{"customer-1", true, []string{"failed", "pending", "pending"}},
		{"customer-2", true, []string{}},
		{"customer-3", true, []string{"succeeded"}},
		{"missing", false, []string{}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/tools/execute", strings.NewReader(`{"user_id":"`+tc.id+`","name":"check_customer_payment","arguments":{}}`)))
			var got model.CustomerPayment
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if got.CustomerID != tc.id || got.Found != tc.found || got.Source != "mock" || got.Payments == nil || len(got.Payments) != len(tc.statuses) {
				t.Fatalf("unexpected result: %+v", got)
			}
			for i, p := range got.Payments {
				if p.Status != tc.statuses[i] || p.AmountMinor != 2999 || p.Currency != "USD" || p.ID == "" || p.CreatedAt == "" {
					t.Fatalf("unexpected payment: %+v", p)
				}
			}
		})
	}
	for _, body := range []string{
		`{"user_id":"customer-1","name":"check_customer_payment","arguments":{"user_id":"customer-3"}}`,
		`{"user_id":"customer-1","name":"check_customer_payment","arguments":{"customer_id":"customer-3"}}`,
		`{"user_id":"customer-1","name":"check_customer_payment","arguments":null}`,
		`{"user_id":"customer-1","name":"check_customer_payment","arguments":[]}`,
		`{"user_id":"customer-1","name":"check_customer_payment"}`,
		`{"user_id":" ","name":"check_customer_payment","arguments":{}}`,
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/tools/execute", strings.NewReader(body)))
		if w.Code != 400 || !strings.Contains(w.Body.String(), `"invalid_tool_request"`) {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
}
