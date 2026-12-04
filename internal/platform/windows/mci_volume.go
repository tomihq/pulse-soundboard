package windows

import (
	"errors"
	"fmt"
	"math"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
)

func openMCIFile(path, alias string, gain float64, send func(string) error) error {
	open := fmt.Sprintf(`open "%s" alias %s`, path, alias)
	if err := send(open); err != nil {
		return err
	}
	if gain == 1 {
		return nil
	}
	level := int(math.Round(gain * 1000))
	command := fmt.Sprintf("setaudio %s volume to %d", alias, level)
	if err := send(command); err != nil {
		if closeErr := send("close " + alias); closeErr != nil {
			return errors.Join(err, closeErr)
		}
		// Waveform-audio devices do not implement setaudio. The MPEGVideo
		// driver can play files recognized by its installed codecs.
		if fallbackErr := send(fmt.Sprintf(`open "%s" type MPEGVideo alias %s`, path, alias)); fallbackErr != nil {
			return errors.Join(i18n.Msg("error_mci_volume"), err, fallbackErr)
		}
		if fallbackErr := send(command); fallbackErr != nil {
			return errors.Join(i18n.Msg("error_mci_volume"), fallbackErr, send("close "+alias))
		}
	}
	return nil
}
