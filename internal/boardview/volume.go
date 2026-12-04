package boardview

import (
	"fmt"
	"strings"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

func VolumeLabel(level int) string { return fmt.Sprintf("%d%%", level) }

func EffectiveVolumeLabel(lang i18n.Language, master, clip int) string {
	percent := library.EffectiveGain(master, clip) * library.MaxVolume
	value := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", percent), "0"), ".")
	return lang.Text("effective_volume", strings.ReplaceAll(value, ".", lang.Text("decimal_separator")))
}
