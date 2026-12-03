package desktop

import (
	"slices"
	"testing"
	"unicode/utf16"
)

func TestAudioFileFilter(t *testing.T) {
	filter := audioFileFilter()
	want := "Audio (WAV, MP3, OGG)\x00*.wav;*.mp3;*.ogg\x00Todos\x00*.*\x00\x00"
	if got := string(utf16.Decode(filter)); got != want {
		t.Fatalf("filter = %q, want %q", got, want)
	}
}

func TestSelectedPaths(t *testing.T) {
	tests := []struct {
		name  string
		files string
		want  []string
	}{
		{"empty", "\x00\x00", nil},
		{"single", "C:\\Mis sonidos\\Alerta 🚀.wav\x00\x00", []string{"C:\\Mis sonidos\\Alerta 🚀.wav"}},
		{"multiple", "C:\\Mis sonidos\x00Primero.mp3\x00Alerta 🚀.ogg\x00\x00", []string{
			"C:\\Mis sonidos\\Primero.mp3", "C:\\Mis sonidos\\Alerta 🚀.ogg",
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := selectedPaths(utf16.Encode([]rune(test.files))); !slices.Equal(got, test.want) {
				t.Fatalf("selected paths = %q, want %q", got, test.want)
			}
		})
	}
}
