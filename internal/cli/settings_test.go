package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.toml")
	if err := os.WriteFile(path, []byte("[credentials]\nprefixes = [\"Prof\"]\nsuffixes = [\"RN\"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ABP_SETTINGS_FILE", path)
	t.Setenv("ABP_CREDENTIAL_SUFFIXES", "LPC, M.D.")

	rules, err := loadCredentials()
	if err != nil || rules.AuthorNames("Prof. Prof. KC Davis, L.P.C.") != "Kc Davis" || rules.AuthorNames("Dr. Sam Bell RN") != "Dr. Sam Bell Rn" {
		t.Fatal(rules, err)
	}
	t.Setenv("ABP_CREDENTIAL_PREFIXES", "")
	t.Setenv("ABP_CREDENTIAL_SUFFIXES", "")
	rules, err = loadCredentials()
	if err != nil || rules.CreditNames("Prof. Sam Bell LPC") != "Prof. Sam Bell LPC" {
		t.Fatal(rules, err)
	}
}
