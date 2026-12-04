package boardview

import (
	"fmt"
	"strconv"
	"strings"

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
			return library.Region{}, fmt.Errorf("Ingresá milisegundos enteros y positivos")
		}
		fields[i] = n
	}
	return library.Region{Start: fields[0], End: fields[1], In: fields[2], Out: fields[3], Loop: loop}, nil
}

func RegionLabel(region library.Region, duration int) string {
	end, err := region.Bounds(duration)
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("Selección: %.3f s de %.3f s", float64(end-region.Start)/1000, float64(duration)/1000)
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
