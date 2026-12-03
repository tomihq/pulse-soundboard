package windows

import (
	"errors"
	"fmt"
	"math"
)

func openMCIFile(path string, gain float64, send func(string) error) error {
	open := fmt.Sprintf(`open "%s" alias pulse_sound`, path)
	if err := send(open); err != nil {
		return err
	}
	if gain == 1 {
		return nil
	}
	level := int(math.Round(gain * 1000))
	command := fmt.Sprintf("setaudio pulse_sound volume to %d", level)
	if err := send(command); err != nil {
		if closeErr := send("close pulse_sound"); closeErr != nil {
			return errors.Join(err, closeErr)
		}
		// Waveform-audio devices do not implement setaudio. The MPEGVideo
		// driver can play files recognized by its installed codecs.
		if fallbackErr := send(fmt.Sprintf(`open "%s" type MPEGVideo alias pulse_sound`, path)); fallbackErr != nil {
			return fmt.Errorf("aplicar volumen MCI: %w", errors.Join(err, fallbackErr))
		}
		if fallbackErr := send(command); fallbackErr != nil {
			return fmt.Errorf("aplicar volumen MCI: %w", errors.Join(fallbackErr, send("close pulse_sound")))
		}
	}
	return nil
}
