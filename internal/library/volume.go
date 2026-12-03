package library

import (
	"fmt"
	"slices"
)

const MaxVolume = 100

func validateVolume(level int) error {
	if level < 0 || level > MaxVolume {
		return fmt.Errorf("el volumen debe estar entre 0 y %d", MaxVolume)
	}
	return nil
}

// EffectiveGain combines two validated percentages into a linear output gain.
func EffectiveGain(master, clip int) float64 {
	return float64(master*clip) / (MaxVolume * MaxVolume)
}

func (l *Library) MasterVolume() int { return l.data.MasterVolume }

func (l *Library) SetMasterVolume(level int) error {
	if l.data.MasterVolume == level {
		return nil
	}
	next := l.data
	next.MasterVolume = level
	return l.save(next)
}

func (l *Library) SetClipVolume(id, level int) error {
	sound, ok := l.Find(id)
	if !ok {
		return fmt.Errorf("sound %d not found", id)
	}
	if sound.Volume == level {
		return nil
	}
	sound.Volume = level
	return l.Update(sound)
}

// ResetVolumes saves the master and all clip volumes in a single replacement.
func (l *Library) ResetVolumes() error {
	next := l.data
	next.MasterVolume = MaxVolume
	next.Sounds = slices.Clone(next.Sounds)
	for i := range next.Sounds {
		next.Sounds[i].Volume = MaxVolume
	}
	return l.save(next)
}
