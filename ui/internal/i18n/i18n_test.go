package i18n

import (
	"errors"
	"strings"
	"testing"
)

func TestParsePO(t *testing.T) {
	po := `# comment
msgid ""
msgstr ""
"Language: fr\n"

msgid "Hello"
msgstr "Bonjour"

msgid "Count: %d"
msgstr "Nombre : %d"

msgid "Line one\nline two"
msgstr "Ligne une\nligne deux"

msgid "unused"
msgstr ""
`
	cat, err := Parse(strings.NewReader(po))
	if err != nil {
		t.Fatal(err)
	}
	if cat["Hello"] != "Bonjour" {
		t.Fatalf("Hello = %q", cat["Hello"])
	}
	if cat["Count: %d"] != "Nombre : %d" {
		t.Fatalf("Count = %q", cat["Count: %d"])
	}
	if cat["Line one\nline two"] != "Ligne une\nligne deux" {
		t.Fatalf("multiline = %q", cat["Line one\nline two"])
	}
	if _, ok := cat["unused"]; ok {
		t.Fatal("empty translation should not be stored")
	}
}

func TestNormalizeAndAcceptLanguage(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"fr", "fr"},
		{"fr-FR", "fr"},
		{"fr_CA", "fr"},
		{"en-US", "en"},
		{"de", "en"},
		{"", "en"},
	} {
		if got := Normalize(tc.in); got != tc.want {
			t.Errorf("Normalize(%q)=%q want %q", tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct {
		in, want string
	}{
		{"fr-FR,fr;q=0.9,en;q=0.8", "fr"},
		{"en-US,en;q=0.9", "en"},
		{"de-DE,fr;q=0.7", "fr"},
		{"", "en"},
	} {
		if got := FromAcceptLanguage(tc.in); got != tc.want {
			t.Errorf("FromAcceptLanguage(%q)=%q want %q", tc.in, got, tc.want)
		}
	}
}

func TestTfAndLocalizedError(t *testing.T) {
	if got := Tf("fr", "Count: %d", 3); got != "Nombre : 3" && got != "Count: 3" {
		// The real catalog may not contain the test key; fallback must work.
		if got != "Count: 3" {
			t.Fatalf("Tf fallback = %q", got)
		}
	}
	base := errors.New("boom")
	err := Errorf("wrapped: %w", base)
	if !errors.Is(err, base) {
		t.Fatal("LocalizedError must preserve errors.Is wrapping")
	}
	if got := Localize("en", err); got != "wrapped: boom" {
		t.Fatalf("Localize = %q", got)
	}
}
