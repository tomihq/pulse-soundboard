// Package playback models decoded PCM independently of inputs and audio devices.
package playback

import (
	"errors"
	"math"
)

const (
	SampleRate = 48000
	Channels   = 2
)

// Clip holds interleaved stereo float32 PCM at SampleRate.
type Clip struct {
	samples []float32
}

// NewClip takes ownership of samples. The caller must not modify them afterward.
func NewClip(samples []float32) (Clip, error) {
	if len(samples) == 0 || len(samples)%Channels != 0 {
		return Clip{}, errors.New("expected non-empty stereo PCM")
	}
	return Clip{samples: samples}, nil
}

func (c Clip) Frames() int {
	return len(c.samples) / Channels
}

// Process returns a non-destructive playback copy with trim, gain, and edge fades applied.
func (c Clip) Process(startMs, endMs, gain, fadeInMs, fadeOutMs int) (Clip, error) {
	first := min(max(startMs, 0)*SampleRate/1000, c.Frames())
	last := c.Frames()
	if endMs > 0 {
		last = min(endMs*SampleRate/1000, last)
	}
	if last <= first {
		return Clip{}, errors.New("trim range contains no audio")
	}
	gain = min(max(gain, 0), 100)
	frames := last - first
	fadeIn := min(max(fadeInMs, 0)*SampleRate/1000, frames)
	fadeOut := min(max(fadeOutMs, 0)*SampleRate/1000, frames)
	samples := make([]float32, frames*Channels)
	for frame := range frames {
		envelope := float64(gain) / 100
		if fadeIn > 0 && frame < fadeIn {
			envelope *= float64(frame) / float64(fadeIn)
		}
		remaining := frames - 1 - frame
		if fadeOut > 0 && remaining < fadeOut {
			envelope *= float64(remaining) / float64(fadeOut)
		}
		for channel := range Channels {
			samples[frame*Channels+channel] = float32(float64(c.samples[(first+frame)*Channels+channel]) * envelope)
		}
	}
	return Clip{samples: samples}, nil
}

// Cursor creates an independent position in a clip.
func (c Clip) Cursor() Cursor {
	return Cursor{clip: c}
}

type Cursor struct {
	clip  Clip
	frame int
}

func (c *Cursor) Rewind() {
	c.frame = 0
}

func (c *Cursor) Exhausted() bool {
	return c.frame == c.clip.Frames()
}

// Next advances by up to frames and returns a read-only view of the samples.
// The third slice bound prevents an append from overwriting later frames.
func (c *Cursor) Next(frames uint32) []float32 {
	start := c.frame * Channels
	c.frame += int(min(uint64(frames), uint64(c.clip.Frames()-c.frame)))
	end := c.frame * Channels
	return c.clip.samples[start:end:end]
}

// Tone builds the default probe clip with a short fade at both ends.
func Tone() Clip {
	const frames = SampleRate / 2
	const fadeFrames = SampleRate / 100
	samples := make([]float32, frames*Channels)
	for frame := range frames {
		envelope := float64(min(frame, frames-1-frame, fadeFrames)) / fadeFrames
		sample := float32(.15 * envelope * math.Sin(2*math.Pi*440*float64(frame)/SampleRate))
		samples[frame*Channels] = sample
		samples[frame*Channels+1] = sample
	}
	return Clip{samples: samples}
}
