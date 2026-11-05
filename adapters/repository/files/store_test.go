package files

import (
	"io/fs"
	"strings"
	assets "supportai"
	"testing"
	"testing/fstest"
)

func TestLoadFailureAndCopyIsolation(t *testing.T) {
	if _, err := Load(fstest.MapFS{}); err == nil {
		t.Fatal("missing fixture accepted")
	}
	s, err := Load(assets.Files)
	if err != nil {
		t.Fatal(err)
	}
	h := s.CustomerHistory("customer-1")
	h.Messages[0].Content = "changed"
	if s.CustomerHistory("customer-1").Messages[0].Content == "changed" {
		t.Fatal("caller mutated store")
	}
}

func TestPaymentCopyIsolationAndFixtureValidation(t *testing.T) {
	s, err := Load(assets.Files)
	if err != nil {
		t.Fatal(err)
	}
	p := s.CustomerPayment("customer-1")
	p.Payments[0].Status = "refunded"
	if s.CustomerPayment("customer-1").Payments[0].Status != "failed" {
		t.Fatal("caller mutated payment store")
	}
	fixtures := fstest.MapFS{}
	err = fs.WalkDir(assets.Files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(assets.Files, name)
		if err != nil {
			return err
		}
		fixtures[name] = &fstest.MapFile{Data: data}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	original := fixtures["mock_data/payments.json"]
	for _, data := range []string{
		`not-json`,
		`[]`,
		`[{"user_id":"missing","payments":[]}]`,
		`[{"user_id":"customer-1","payments":[]},{"user_id":"customer-1","payments":[]}]`,
		`[{"user_id":"customer-1","payments":null}]`,
		strings.Replace(string(original.Data), `"status":"failed"`, `"status":"invalid"`, 1),
		strings.Replace(string(original.Data), `"amount_minor":2999`, `"amount_minor":-1`, 1),
		strings.Replace(string(original.Data), `pay-102`, `pay-101`, 1),
		strings.Replace(string(original.Data), `2026-11-04T01:00:00Z`, `invalid-date`, 1),
	} {
		fixtures["mock_data/payments.json"] = &fstest.MapFile{Data: []byte(data)}
		if _, err := Load(fixtures); err == nil {
			t.Fatalf("invalid payment fixture accepted: %s", data)
		}
	}
	delete(fixtures, "mock_data/payments.json")
	if _, err := Load(fixtures); err == nil {
		t.Fatal("missing payments fixture accepted")
	}
}
