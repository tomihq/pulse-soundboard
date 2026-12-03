package playback

// CopyWithGain writes a block of scaled PCM to an equally sized output buffer.
func CopyWithGain(output, samples []float32, gain float32) {
	switch gain {
	case 0:
		clear(output)
	case 1:
		copy(output, samples)
	default:
		for i, sample := range samples {
			output[i] = sample * gain
		}
	}
}
