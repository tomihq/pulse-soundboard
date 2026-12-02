//go:build linux || (windows && amd64)

package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/tomihq/live-engine-soundboard/internal/audio"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

func main() {
	wav := flag.String("wav", "", "48 kHz mono or stereo PCM16 WAV file (defaults to a test tone)")
	var options platformOptions
	options.registerFlags()
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}

	if err := run(*wav, options); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(wav string, options platformOptions) error {
	var clip playback.Clip
	if wav == "" {
		clip = playback.Tone()
	} else {
		var err error
		clip, err = audio.LoadWAV(wav)
		if err != nil {
			return fmt.Errorf("load clip: %w", err)
		}
	}
	return options.run(clip)
}
