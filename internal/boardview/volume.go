package boardview

import (
	"fmt"
	"strings"

	"github.com/tomihq/live-engine-soundboard/internal/library"
)

func VolumeLabel(level int) string { return fmt.Sprintf("%d%%", level) }

func EffectiveVolumeLabel(master, clip int) string {
	percent := library.EffectiveGain(master, clip) * library.MaxVolume
	value := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", percent), "0"), ".")
	return "Volumen efectivo: " + strings.ReplaceAll(value, ".", ",") + "%"
}
