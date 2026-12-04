package i18n

import (
	"errors"
	"fmt"
	"testing"
)

func TestCatalogCoverage(t *testing.T) {
	english := catalog[English].Text
	if len(english) == 0 {
		t.Fatal("English catalog is empty")
	}
	for lang, entry := range catalog {
		if entry.Name == "" {
			t.Errorf("%s has no display name", lang)
		}
		for key := range english {
			if entry.Text[key] == "" {
				t.Errorf("missing %s translation for %s", lang, key)
			}
		}
		for key := range entry.Text {
			if _, ok := english[key]; !ok {
				t.Errorf("%s translation for %s has no English entry", lang, key)
			}
		}
	}
}

func TestMessageCanBeRenderedAfterLanguageChange(t *testing.T) {
	message := Msg("playing_sound", "Intro")
	if got := message.Text(English); got != "Playing: Intro" {
		t.Fatalf("English = %q", got)
	}
	if got := message.Text("es"); got != "Reproduciendo: Intro" {
		t.Fatalf("Spanish = %q", got)
	}
	if got := message.Text("unknown"); got != message.Text(English) {
		t.Fatalf("fallback = %q", got)
	}
}

func TestErrorTextTranslatesAppMessagesWithDiagnostics(t *testing.T) {
	err := errors.Join(fmt.Errorf("clip.wav: %w", Msg("error_wav_invalid")), errors.New("I/O error"))
	if got := Language("es").ErrorText(err); got != "clip.wav: WAV inválido\nI/O error" {
		t.Fatalf("translated error = %q", got)
	}
}
