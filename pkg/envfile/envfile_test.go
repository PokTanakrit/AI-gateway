package envfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadQuotesBOMAndShellPrecedence(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	t.Setenv("TRIAGE_TEST_SHELL", "shell")
	_ = os.Unsetenv("TRIAGE_TEST_FILE")
	t.Cleanup(func() { _ = os.Unsetenv("TRIAGE_TEST_FILE") })
	if err := os.WriteFile(path, []byte("\ufeff# settings\nTRIAGE_TEST_SHELL=file\nTRIAGE_TEST_FILE='test value'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Load(path); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("TRIAGE_TEST_SHELL") != "shell" || os.Getenv("TRIAGE_TEST_FILE") != "test value" {
		t.Fatal("incorrect env precedence/quotes")
	}
	if err := Load(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Fatal(err)
	}
}
func TestErrorDoesNotExposeValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	_ = os.WriteFile(path, []byte("KEY='secret"), 0600)
	if err := Load(path); err == nil || err.Error() != "unclosed .env quote on line 1" {
		t.Fatal(err)
	}
}
