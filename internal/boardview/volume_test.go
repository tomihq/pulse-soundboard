package boardview

import (
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
)

func TestEffectiveVolumeLabel(t *testing.T) {
	for _, test := range []struct {
		lang         i18n.Language
		master, clip int
		want         string
	}{
		{i18n.English, 80, 35, "Effective volume: 28%"},
		{i18n.English, 100, 100, "Effective volume: 100%"},
		{i18n.English, 0, 35, "Effective volume: 0%"},
		{i18n.English, 1, 1, "Effective volume: 0.01%"},
		{"es", 1, 1, "Volumen efectivo: 0,01%"},
	} {
		if got := EffectiveVolumeLabel(test.lang, test.master, test.clip); got != test.want {
			t.Fatalf("master %d, clip %d: got %q, want %q", test.master, test.clip, got, test.want)
		}
	}
}
