package boardview

import "testing"

func TestEffectiveVolumeLabel(t *testing.T) {
	for _, test := range []struct {
		master, clip int
		want         string
	}{
		{80, 35, "Volumen efectivo: 28%"},
		{100, 100, "Volumen efectivo: 100%"},
		{0, 35, "Volumen efectivo: 0%"},
		{1, 1, "Volumen efectivo: 0,01%"},
	} {
		if got := EffectiveVolumeLabel(test.master, test.clip); got != test.want {
			t.Fatalf("master %d, clip %d: got %q, want %q", test.master, test.clip, got, test.want)
		}
	}
}
