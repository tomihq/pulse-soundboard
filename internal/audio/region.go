package audio

import (
	"context"
	"errors"
	"io"

	"github.com/tomihq/live-engine-soundboard/internal/library"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

type Waveform struct {
	Duration int
	Peaks    []float32
}

func Analyze(ctx context.Context, path string) (Waveform, error) {
	const columns = 512
	var peaks []float32
	var stride, frames, rate int
	err := Scan(ctx, path, func(hz, ch int, pcm []float32) bool {
		if stride == 0 {
			rate, stride = hz, max(1, hz/100)
		}
		for i := 0; i < len(pcm); i += ch {
			index := frames / stride
			if index == columns {
				for j := 0; j < columns/2; j++ {
					peaks[j] = max(peaks[j*2], peaks[j*2+1])
				}
				peaks = peaks[:columns/2]
				stride *= 2
				index = frames / stride
			}
			if index == len(peaks) {
				peaks = append(peaks, 0)
			}
			for _, x := range pcm[i : i+ch] {
				peaks[index] = max(peaks[index], x, -x)
			}
			frames++
		}
		return true
	})
	if err != nil {
		return Waveform{}, err
	}
	if frames == 0 {
		return Waveform{}, errors.New("El archivo no contiene audio")
	}
	return Waveform{Duration: (frames*1000 + rate - 1) / rate, Peaks: peaks}, nil
}

func Prepare(ctx context.Context, path string, r library.Region) (playback.Clip, error) {
	const maxFrames = playback.SampleRate * library.MaxEditableDuration / 1000
	var samples []float32
	var rate, frames, selected int
	var previous [2]float32
	var tooLong bool
	err := Scan(ctx, path, func(hz, ch int, pcm []float32) bool {
		rate = hz
		count := len(pcm) / ch
		start := int(max(0, int64(r.Start)*int64(hz)/1000-int64(frames)))
		end := count
		if r.End > 0 {
			end = int(min(int64(end), (int64(r.End)*int64(hz)+999)/1000-int64(frames)))
		}
		for i := start; i < end; i++ {
			current := [2]float32{pcm[i*ch], pcm[i*ch+ch-1]}
			for int64(len(samples)/2)*int64(hz) <= int64(selected)*playback.SampleRate {
				if len(samples)/2 == maxFrames {
					tooLong = true
					return false
				}
				position := int64(len(samples)/2) * int64(hz)
				fraction := float32(position-int64(selected-1)*playback.SampleRate) / playback.SampleRate
				if selected == 0 {
					previous = current
					fraction = 0
				}
				for channel, value := range current {
					samples = append(samples, previous[channel]+(value-previous[channel])*fraction)
				}
			}
			previous = current
			selected++
		}
		frames += max(0, end)
		return r.End == 0 || end == count
	})
	if err != nil {
		return playback.Clip{}, err
	}
	if tooLong {
		return playback.Clip{}, errors.New("Seleccioná un tramo de hasta 120 segundos para editar o previsualizar")
	}
	if selected == 0 {
		return playback.Clip{}, io.ErrUnexpectedEOF
	}
	for int64(len(samples)/2)*int64(rate) < int64(selected)*playback.SampleRate {
		if len(samples)/2 == maxFrames {
			return playback.Clip{}, errors.New("Seleccioná un tramo de hasta 120 segundos para editar o previsualizar")
		}
		samples = append(samples, previous[:]...)
	}
	if _, err := r.Bounds((frames*1000 + rate - 1) / rate); err != nil {
		return playback.Clip{}, err
	}
	n := len(samples) / 2
	fadeIn := r.In * playback.SampleRate / 1000
	fadeOut := r.Out * playback.SampleRate / 1000
	for i := 0; i < min(fadeIn, n); i++ {
		gain := float32(i) / float32(max(1, fadeIn-1))
		samples[i*2] *= gain
		samples[i*2+1] *= gain
	}
	for i := 0; i < min(fadeOut, n); i++ {
		gain := float32(i) / float32(max(1, fadeOut-1))
		samples[(n-1-i)*2] *= gain
		samples[(n-1-i)*2+1] *= gain
	}
	return playback.NewClip(samples)
}
