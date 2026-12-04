package windows

import (
	"errors"
	"slices"
	"testing"
)

func TestOpenMCIFileSetsGainBeforePlayback(t *testing.T) {
	const (
		path      = `C:\Music\clip.wav`
		open      = `open "C:\Music\clip.wav" alias pulse_sound_42`
		videoOpen = `open "C:\Music\clip.wav" type MPEGVideo alias pulse_sound_42`
		close     = "close pulse_sound_42"
	)
	unsupported := errors.New("driver does not support this command")
	tests := []struct {
		name string
		gain float64
		fail []int
		want []string
	}{
		{"unity", 1, nil, []string{open}},
		{"attenuation", 0.28, nil, []string{open, "setaudio pulse_sound_42 volume to 280"}},
		{"mute", 0, nil, []string{open, "setaudio pulse_sound_42 volume to 0"}},
		{"alternate driver", 0.28, []int{2},
			[]string{open, "setaudio pulse_sound_42 volume to 280", close, videoOpen, "setaudio pulse_sound_42 volume to 280"}},
		{"unsupported gain", 0, []int{2, 5},
			[]string{open, "setaudio pulse_sound_42 volume to 0", close, videoOpen, "setaudio pulse_sound_42 volume to 0", close}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var commands []string
			err := openMCIFile(path, "pulse_sound_42", test.gain, func(command string) error {
				commands = append(commands, command)
				if slices.Contains(test.fail, len(commands)) {
					return unsupported
				}
				return nil
			})
			wantErr := len(test.fail) == 2
			if (err != nil) != wantErr || !slices.Equal(commands, test.want) {
				t.Fatalf("commands %q, err %v; want commands %q, error %v", commands, err, test.want, wantErr)
			}
		})
	}
}
