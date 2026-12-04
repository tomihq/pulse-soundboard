// Package i18n provides the shared desktop translation catalog.
package i18n

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type Language string

const English Language = "en"

//go:embed catalog.json
var catalogJSON []byte

type catalogEntry struct {
	Name string            `json:"name"`
	Text map[string]string `json:"text"`
}

var catalog = loadCatalog()

func loadCatalog() map[Language]catalogEntry {
	var entries map[Language]catalogEntry
	if err := json.Unmarshal(catalogJSON, &entries); err != nil {
		panic(err)
	}
	return entries
}

func (l Language) Valid() bool {
	_, ok := catalog[l]
	return ok
}

func Languages() []Language {
	languages := make([]Language, 0, len(catalog))
	for language := range catalog {
		languages = append(languages, language)
	}
	slices.Sort(languages)
	return languages
}

func (l Language) Name() string {
	return catalog[l].Name
}

func (l Language) Text(key string, args ...any) string {
	pattern := catalog[l].Text[key]
	if pattern == "" {
		pattern = catalog[English].Text[key]
	}
	if pattern == "" {
		return key
	}
	if len(args) != 0 {
		return fmt.Sprintf(pattern, args...)
	}
	return pattern
}

// Message holds the key and values needed to render a message in any language.
type Message struct {
	key  string
	args []any
}

func Msg(key string, args ...any) Message { return Message{key, args} }

func (m Message) Text(lang Language) string { return lang.Text(m.key, m.args...) }

func (m Message) Error() string { return m.Text(English) }

// ErrorText translates application messages and preserves diagnostic detail from
// the operating system and external libraries.
func (l Language) ErrorText(err error) string {
	switch value := err.(type) {
	case nil:
		return ""
	case Message:
		return value.Text(l)
	case interface{ Unwrap() []error }:
		var parts []string
		for _, cause := range value.Unwrap() {
			parts = append(parts, l.ErrorText(cause))
		}
		return strings.Join(parts, "\n")
	case interface{ Unwrap() error }:
		if cause := value.Unwrap(); cause != nil {
			if prefix, ok := strings.CutSuffix(err.Error(), cause.Error()); ok {
				return prefix + l.ErrorText(cause)
			}
		}
	}
	return err.Error()
}
