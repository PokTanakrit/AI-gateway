package app

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	assets "supportai"
	"supportai/internal/model"
	"testing"
)

func TestToolsEndpointFixturesAndValidation(t *testing.T) {
	h, err := Handler(Config{OpenAIKey: "test", OpenAIModel: "test", Attempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	execute := func(body string, want int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/tools/execute", strings.NewReader(body)))
		if w.Code != want {
			t.Fatalf("%s: status %d: %s", body, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	var histories []struct {
		UserID   string                 `json:"user_id"`
		Messages []model.HistoryMessage `json:"messages"`
	}
	data, _ := assets.Files.ReadFile("mock_data/histories.json")
	if err := json.Unmarshal(data, &histories); err != nil {
		t.Fatal(err)
	}
	var samples []struct {
		UserID  string `json:"user_id"`
		Message string `json:"message"`
	}
	data, _ = assets.Files.ReadFile("mock_data/sample_messages.json")
	if err := json.Unmarshal(data, &samples); err != nil || len(samples) != len(histories) {
		t.Fatalf("invalid manual sample fixtures: %v", err)
	}
	for i, sample := range samples {
		if sample.UserID != histories[i].UserID || sample.Message == "" {
			t.Fatal("manual sample does not match user")
		}
		for _, message := range histories[i].Messages {
			if message.Content == sample.Message {
				t.Fatal("latest manual message duplicated in history")
			}
		}
	}
	for _, fixture := range histories {
		data := execute(`{"user_id":"`+fixture.UserID+`","name":"get_customer_history","arguments":{}}`, 200)
		var got model.CustomerHistory
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if !got.Found || got.Customer.ID != fixture.UserID || len(got.Messages) != 3 {
			t.Fatal(string(data))
		}
		for i, m := range got.Messages {
			if m != fixture.Messages[i] {
				t.Fatal("history differs from fixture")
			}
		}
	}
	data = execute(`{"user_id":"unseen","name":"get_customer_history","arguments":{}}`, 200)
	var unknown model.CustomerHistory
	json.Unmarshal(data, &unknown)
	if unknown.Found || unknown.Customer.ID != "unseen" || unknown.Customer.Plan != "unknown" || len(unknown.Messages) != 0 {
		t.Fatal(string(data))
	}
	docsData := execute(`{"user_id":"customer-1","name":"list_knowledge","arguments":{"topic":""}}`, 200)
	if bytes.Contains(docsData, []byte(`"content"`)) {
		t.Fatal("catalog leaked content")
	}
	var docs []model.Document
	json.Unmarshal(docsData, &docs)
	if len(docs) == 0 {
		t.Fatal("empty catalog")
	}
	docData := execute(`{"user_id":"customer-1","name":"read_knowledge","arguments":{"document_id":"`+docs[0].ID+`"}}`, 200)
	var doc model.Document
	json.Unmarshal(docData, &doc)
	if doc.Content == "" || doc.ID != docs[0].ID {
		t.Fatal(string(docData))
	}
	for _, body := range []string{
		`{"user_id":" ","name":"get_customer_history","arguments":{}}`,
		`{"user_id":"customer-1","name":"get_customer_history","arguments":{"user_id":"customer-2"}}`,
		`{"user_id":"customer-1","name":"get_customer_history","arguments":null}`,
		`{"user_id":"customer-1","name":"get_customer_history","arguments":[]}`,
		`{"user_id":"customer-1","name":"get_customer_history","arguments":{"unused":1}}`,
		`{"user_id":"customer-1","name":"list_knowledge","arguments":{}}`,
		`{"user_id":"customer-1","name":"list_knowledge","arguments":{"topic":null}}`,
		`{"user_id":"customer-1","name":"read_knowledge","arguments":{"document_id":12}}`,
		`{"user_id":"customer-1","name":"read_knowledge","arguments":{"document_id":""}}`,
		`{"user_id":"customer-1","name":"unknown","arguments":{}}`,
		`{"user_id":"customer-1","name":"get_customer_history","arguments":{},"other":1}`,
		`{"user_id":"customer-1","name":"get_customer_history","arguments":{}} {}`,
	} {
		data := execute(body, 400)
		var envelope struct {
			Error model.ToolFailure `json:"error"`
		}
		if json.Unmarshal(data, &envelope) != nil || envelope.Error.Code == "" || envelope.Error.Message == "" {
			t.Fatal(string(data))
		}
	}
	for _, id := range []string{"../mock_data/customers.json", "/etc/passwd", "missing.md", "billing/../index.md"} {
		execute(`{"user_id":"customer-1","name":"read_knowledge","arguments":{"document_id":"`+id+`"}}`, 404)
	}
	execute(`{"user_id":"customer-1","name":"list_knowledge","arguments":{"topic":"missing"}}`, 404)
}
