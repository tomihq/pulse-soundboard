package boardview

import (
	"strconv"
	"strings"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

func ParseRegion(start, end, in, out string, loop bool) (library.Region, error) {
	values := []string{start, end, in, out}
	fields := [4]int{}
	for i, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > 2147483647 {
			return library.Region{}, i18n.Msg("region_number")
		}
		fields[i] = n
	}
	return library.Region{Start: fields[0], End: fields[1], In: fields[2], Out: fields[3], Loop: loop}, nil
}

func RegionLabel(lang i18n.Language, region library.Region, duration int) string {
	end, err := region.Bounds(duration)
	if err != nil {
		return lang.ErrorText(err)
	}
	seconds := func(ms int) string {
		return strings.ReplaceAll(strconv.FormatFloat(float64(ms)/1000, 'f', 3, 64), ".", lang.Text("decimal_separator"))
	}
	return lang.Text("region_selection", seconds(end-region.Start), seconds(duration))
}

func RegionHandle(region library.Region, duration, point int) int {
	end := region.End
	if end == 0 {
		end = duration
	}
	if point-region.Start < end-point {
		return 0
	}
	return 1
}

func DragRegion(region library.Region, handle, duration, point int) int {
	if handle == 0 {
		end := region.End
		if end == 0 {
			end = duration
		}
		return max(0, min(point, end-1))
	}
	return min(duration, max(region.Start+1, point))
}
