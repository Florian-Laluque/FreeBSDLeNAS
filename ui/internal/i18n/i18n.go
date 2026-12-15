// Package i18n provides a small gettext-style catalog backed by embedded
// Portable Object (.po) files.
package i18n

import (
	"bufio"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"
)

//go:embed locales/*.po
var localesFS embed.FS

// DefaultLanguage is used when the request does not select a supported language.
const DefaultLanguage = "en"

// SupportedLanguages lists the UI languages shipped with the image.
var SupportedLanguages = []string{"en", "fr"}

// LanguageNames maps language codes to their display names.
var LanguageNames = map[string]string{
	"en": "English",
	"fr": "Français",
}

var catalogs = map[string]map[string]string{}

func init() {
	entries, err := fs.ReadDir(localesFS, "locales")
	if err != nil {
		panic("i18n: " + err.Error())
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".po") {
			continue
		}
		lang := strings.TrimSuffix(entry.Name(), ".po")
		f, err := localesFS.Open("locales/" + entry.Name())
		if err != nil {
			panic("i18n: " + err.Error())
		}
		catalog, err := Parse(f)
		_ = f.Close()
		if err != nil {
			panic("i18n: " + entry.Name() + ": " + err.Error())
		}
		catalogs[lang] = catalog
	}
}

// Normalize maps a language tag such as "fr-FR" or "en_US" to a supported
// language code, falling back to DefaultLanguage.
func Normalize(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if i := strings.IndexAny(lang, "-_"); i >= 0 {
		lang = lang[:i]
	}
	if _, ok := LanguageNames[lang]; ok {
		return lang
	}
	return DefaultLanguage
}

// FromAcceptLanguage picks the best supported language from an HTTP
// Accept-Language header. It falls back to DefaultLanguage.
func FromAcceptLanguage(header string) string {
	for _, part := range strings.Split(header, ",") {
		tag := strings.TrimSpace(strings.SplitN(part, ";", 2)[0])
		if tag == "" || tag == "*" {
			continue
		}
		lang := Normalize(tag)
		if lang != DefaultLanguage || strings.HasPrefix(strings.ToLower(tag), DefaultLanguage) {
			return lang
		}
	}
	return DefaultLanguage
}

// Supported reports whether lang has a catalog.
func Supported(lang string) bool {
	_, ok := catalogs[lang]
	return ok
}

// T translates msgid for lang. Unknown messages fall back to msgid itself.
func T(lang, msgid string) string {
	if msgid == "" {
		return ""
	}
	catalog, ok := catalogs[Normalize(lang)]
	if ok {
		if s, found := catalog[msgid]; found && s != "" {
			return s
		}
	}
	return msgid
}

// Tf translates a printf-style message and formats it with args.
func Tf(lang, format string, args ...any) string {
	msg := T(lang, format)
	if len(args) == 0 {
		return msg
	}
	msg = strings.ReplaceAll(msg, "%w", "%v")
	return fmt.Sprintf(msg, args...)
}

// LocalizedError carries a translatable format string and its arguments.
type LocalizedError struct {
	Format string
	Args   []any
}

func (e *LocalizedError) Error() string {
	if len(e.Args) == 0 {
		return e.Format
	}
	// fmt.Sprintf does not understand %w; use %v for rendering and keep
	// Unwrap for errors.Is/errors.As.
	format := strings.ReplaceAll(e.Format, "%w", "%v")
	return fmt.Sprintf(format, e.Args...)
}

// Unwrap exposes a wrapped error argument so errors.Is/errors.As keep working
// for translated fmt.Errorf("%w", ...) errors.
func (e *LocalizedError) Unwrap() error {
	for _, a := range e.Args {
		if err, ok := a.(error); ok {
			return err
		}
	}
	return nil
}

// Errorf creates a lazily localized error.
func Errorf(format string, args ...any) error {
	return &LocalizedError{Format: format, Args: args}
}

// Localize renders err in lang when it is a LocalizedError, otherwise returns
// its original text.
func Localize(lang string, err error) string {
	if err == nil {
		return ""
	}
	if le, ok := err.(*LocalizedError); ok {
		return Tf(lang, le.Format, le.Args...)
	}
	return err.Error()
}

// Parse reads a Portable Object file into a msgid -> msgstr map.
func Parse(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	scanner := bufio.NewScanner(r)
	var state string // "id", "str", "ctx", "plural"
	var id, plural, str strings.Builder
	hasMsg := false
	flush := func() {
		if !hasMsg {
			return
		}
		msgid := id.String()
		msgstr := str.String()
		if msgid != "" && msgstr != "" {
			out[msgid] = msgstr
		}
		if plural.Len() > 0 {
			// Plural forms are not used by the UI; keep the singular mapping.
			plural.Reset()
		}
		id.Reset()
		str.Reset()
		state = ""
		hasMsg = false
	}
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "msgid ") {
			flush()
			hasMsg = true
			state = "id"
			s, err := poString(strings.TrimSpace(strings.TrimPrefix(line, "msgid")))
			if err != nil {
				return nil, err
			}
			id.WriteString(s)
			continue
		}
		if strings.HasPrefix(line, "msgid_plural ") {
			state = "plural"
			s, err := poString(strings.TrimSpace(strings.TrimPrefix(line, "msgid_plural")))
			if err != nil {
				return nil, err
			}
			plural.WriteString(s)
			continue
		}
		if strings.HasPrefix(line, "msgstr ") {
			state = "str"
			s, err := poString(strings.TrimSpace(strings.TrimPrefix(line, "msgstr")))
			if err != nil {
				return nil, err
			}
			str.WriteString(s)
			continue
		}
		if strings.HasPrefix(line, "msgstr[0] ") {
			state = "str"
			s, err := poString(strings.TrimSpace(strings.TrimPrefix(line, "msgstr[0]")))
			if err != nil {
				return nil, err
			}
			str.WriteString(s)
			continue
		}
		if strings.HasPrefix(line, "msgctxt ") {
			state = "ctx"
			continue
		}
		if strings.HasPrefix(line, "\"") {
			s, err := poString(line)
			if err != nil {
				return nil, err
			}
			switch state {
			case "id":
				id.WriteString(s)
			case "str":
				str.WriteString(s)
			case "plural":
				plural.WriteString(s)
			}
			continue
		}
		return nil, fmt.Errorf("unexpected PO line: %q", line)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	flush()
	return out, nil
}

func poString(s string) (string, error) {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", fmt.Errorf("invalid PO string: %q", s)
	}
	v, err := strconv.Unquote(s)
	if err != nil {
		return "", fmt.Errorf("invalid PO string %q: %w", s, err)
	}
	return v, nil
}
