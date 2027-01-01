package cli

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/pelletier/go-toml/v2"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func loadCredentials() (*book.Credentials, error) {
	settings := struct {
		Credentials book.Credentials `toml:"credentials"`
	}{*book.DefaultCredentials()}
	if path := os.Getenv("ABP_SETTINGS_FILE"); path != "" {
		raw, err := os.ReadFile(path) // #nosec G703 -- The operator selects the settings file.
		if err != nil {
			return nil, err
		}
		if err := toml.NewDecoder(bytes.NewReader(raw)).DisallowUnknownFields().Decode(&settings); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	rules := &settings.Credentials
	for key, values := range map[string]*[]string{"ABP_CREDENTIAL_PREFIXES": &rules.Prefixes, "ABP_CREDENTIAL_SUFFIXES": &rules.Suffixes} {
		if raw, ok := os.LookupEnv(key); ok {
			*values = []string{}
			if strings.TrimSpace(raw) != "" {
				*values = strings.Split(raw, ",")
			}
		}
		for i, value := range *values {
			token := strings.ReplaceAll(strings.TrimSpace(value), ".", "")
			if token == "" || strings.IndexFunc(token, func(r rune) bool { return !unicode.IsLetter(r) }) >= 0 {
				return nil, fmt.Errorf("%s: invalid credential %q", key, value)
			}
			(*values)[i] = token
		}
	}
	return rules, nil
}
