package library

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tomihq/live-engine-soundboard/internal/jsonfile"
)

type SortMode string

const (
	SortManual SortMode = "manual"
	SortName   SortMode = "name"
	SortRecent SortMode = "recent"
	SortOldest SortMode = "oldest"
)

func (m SortMode) normalized() SortMode {
	switch m {
	case SortManual, SortName, SortRecent, SortOldest:
		return m
	default:
		return SortManual
	}
}

func (m SortMode) sort(sounds []Sound) {
	switch m {
	case SortName:
		slices.SortStableFunc(sounds, func(a, b Sound) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
	case SortRecent:
		slices.SortStableFunc(sounds, func(a, b Sound) int { return cmp.Compare(b.ID, a.ID) })
	case SortOldest:
		slices.SortStableFunc(sounds, func(a, b Sound) int { return cmp.Compare(a.ID, b.ID) })
	}
}

func (l *Library) SortMode() SortMode { return l.data.SortMode }

func (l *Library) SortBy(mode SortMode) error {
	if mode != mode.normalized() {
		return fmt.Errorf("unknown sort mode %q", mode)
	}
	if mode == l.data.SortMode {
		return nil
	}
	next := l.data
	next.SortMode = mode
	next.Sounds = slices.Clone(next.Sounds)
	mode.sort(next.Sounds)
	return l.save(next)
}

// Older catalogs stored the order preference alongside input settings.
func legacySortMode(dir string) SortMode {
	var settings struct {
		SortMode SortMode `json:"sort_mode"`
	}
	if err := jsonfile.Read(filepath.Join(dir, "settings.json"), &settings); err != nil {
		return SortManual
	}
	return settings.SortMode
}
