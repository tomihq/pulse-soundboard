package library

import (
	"strings"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
)

const MaxEditableDuration = 120000

// Region stores per-button playback settings in milliseconds. Zero end means EOF.
type Region struct {
	Start int  `json:"start_ms,omitempty"`
	End   int  `json:"end_ms,omitempty"`
	In    int  `json:"fade_in_ms,omitempty"`
	Out   int  `json:"fade_out_ms,omitempty"`
	Loop  bool `json:"loop,omitempty"`
}

func (r Region) Bounds(duration int) (int, error) {
	end := r.End
	if end == 0 {
		end = duration
	}
	if r.Start < 0 || end <= r.Start || end > duration ||
		r.In < 0 || r.Out < 0 || r.In > end-r.Start || r.Out > end-r.Start-r.In {
		return 0, i18n.Msg("error_region_bounds")
	}
	return end, nil
}

func (l *Library) EditRegion(id int, name string, volume int, region Region, duration int) (Sound, error) {
	if region != (Region{}) {
		end, err := region.Bounds(duration)
		if err != nil {
			return Sound{}, err
		}
		if end-region.Start > MaxEditableDuration {
			return Sound{}, i18n.Msg("error_region_limit")
		}
	}
	sound, ok := l.Find(id)
	if !ok {
		return Sound{}, i18n.Msg("error_sound_missing")
	}
	sound.Region = region
	sound.Name, sound.Volume = strings.TrimSpace(name), volume
	return l.update(sound)
}
