package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	mp3 "github.com/hajimehoshi/go-mp3"
	"github.com/jfreymuth/oggvorbis"
	"github.com/pion/opus"
	"github.com/pion/opus/pkg/oggreader"

	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

// Scan decodes interleaved PCM in blocks. A false consume result ends the scan.
func Scan(ctx context.Context, path string, consume func(int, int, []float32) bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	push := func(rate, channels int, block []float32) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !consume(rate, channels, block) {
			return errScanComplete
		}
		return nil
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav":
		stat, e := f.Stat()
		if e != nil {
			return e
		}
		err = scanWave(f, stat.Size(), false, push)
	case ".mp3":
		// A non-seekable wrapper avoids indexing the entire MP3 at startup.
		d, e := mp3.NewDecoder(struct{ io.Reader }{f})
		if e != nil {
			return e
		}
		err = scanPCM16(d, d.SampleRate(), 2, push)
	case ".ogg":
		var header [36]byte
		n, _ := f.ReadAt(header[:], 0)
		if bytes.Contains(header[:n], []byte("OpusHead")) {
			err = scanOpus(f, push)
		} else {
			d, e := oggvorbis.NewReader(f)
			if e != nil {
				return e
			}
			if d.Channels() < 1 || d.Channels() > 2 || d.SampleRate() < 1 || d.SampleRate() > 384000 {
				return errors.New("Ogg requiere audio mono o estéreo")
			}
			block := make([]float32, 2048*d.Channels())
			for {
				n, e := d.Read(block)
				if n > 0 {
					if err = push(d.SampleRate(), d.Channels(), block[:n]); err != nil {
						break
					}
				}
				if e != nil {
					err = e
					break
				}
			}
		}
	default:
		return errors.New("Formato de audio incompatible")
	}
	if errors.Is(err, errScanComplete) || errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

var errScanComplete = errors.New("scan complete")

func scanPCM16(r io.Reader, rate, channels int, push func(int, int, []float32) error) error {
	raw := make([]byte, 8192)
	block := make([]float32, len(raw)/2)
	for {
		n, err := io.ReadFull(r, raw)
		if n%(channels*2) != 0 {
			return io.ErrUnexpectedEOF
		}
		for i := 0; i < n/2; i++ {
			block[i] = pcm16(raw[i*2:])
		}
		if n > 0 {
			if e := push(rate, channels, block[:n/2]); e != nil {
				return e
			}
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func scanWave(f io.ReaderAt, fileSize int64, probe bool, push func(int, int, []float32) error) error {
	var hdr [12]byte
	if _, err := f.ReadAt(hdr[:], 0); err != nil {
		return err
	}
	if string(hdr[:4]) != "RIFF" || string(hdr[8:]) != "WAVE" {
		return errors.New("WAV inválido")
	}
	end := int64(binary.LittleEndian.Uint32(hdr[4:])) + 8
	if end < 12 || end > fileSize {
		return io.ErrUnexpectedEOF
	}
	var rate, channels, bits, format, align int
	var offset, size int64
	for pos := int64(12); pos < end; {
		if end-pos < 8 {
			return io.ErrUnexpectedEOF
		}
		var chunk [8]byte
		if _, err := f.ReadAt(chunk[:], pos); err != nil {
			return err
		}
		length := int64(binary.LittleEndian.Uint32(chunk[4:]))
		pos += 8
		if length+length%2 > end-pos {
			return io.ErrUnexpectedEOF
		}
		switch string(chunk[:4]) {
		case "fmt ":
			var b [40]byte
			if length < 16 || channels != 0 {
				return errors.New("Formato WAV inválido")
			}
			if _, err := f.ReadAt(b[:min(length, 40)], pos); err != nil {
				return err
			}
			format = int(binary.LittleEndian.Uint16(b[:]))
			if format == 65534 && length >= 40 {
				format = int(binary.LittleEndian.Uint32(b[24:]))
			}
			channels = int(binary.LittleEndian.Uint16(b[2:]))
			rate = int(binary.LittleEndian.Uint32(b[4:]))
			align = int(binary.LittleEndian.Uint16(b[12:]))
			bits = int(binary.LittleEndian.Uint16(b[14:]))
		case "data":
			if offset != 0 {
				return errors.New("WAV contiene más de un bloque de audio")
			}
			offset, size = pos, length
		}
		pos += length + length%2
	}
	if (channels != 1 && channels != 2) || rate < 1 || rate > 384000 || align != channels*(bits/8) || align == 0 || offset == 0 || size == 0 || size%int64(align) != 0 ||
		!(format == 1 && (bits == 8 || bits == 16 || bits == 24 || bits == 32) || format == 3 && bits == 32) {
		return errors.New("WAV requiere PCM mono o estéreo")
	}
	if probe && (format != 1 || bits != 16 || rate != playback.SampleRate || size/int64(align) > playback.SampleRate*60) {
		return errors.New("expected up to 60 seconds of 48 kHz PCM16 WAV")
	}
	reader := io.NewSectionReader(f, offset, size)
	raw := make([]byte, 2048*align)
	block := make([]float32, 2048*channels)
	for left := size; left > 0; {
		n := int(min(left, int64(len(raw))))
		if _, err := io.ReadFull(reader, raw[:n]); err != nil {
			return err
		}
		left -= int64(n)
		width := bits / 8
		for i := 0; i < n/width; i++ {
			b := raw[i*width:]
			switch {
			case format == 3:
				x := math.Float32frombits(binary.LittleEndian.Uint32(b))
				if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
					return errors.New("Muestras WAV inválidas")
				}
				block[i] = max(-1, min(1, x))
			case bits == 8:
				block[i] = float32(int(b[0])-128) / 128
			case bits == 16:
				block[i] = pcm16(b)
			case bits == 24:
				block[i] = float32(int32(uint32(b[0])<<8|uint32(b[1])<<16|uint32(b[2])<<24)) / 2147483648
			case bits == 32:
				block[i] = float32(int32(binary.LittleEndian.Uint32(b))) / 2147483648
			}
		}
		if err := push(rate, channels, block[:n/width]); err != nil {
			return err
		}
	}
	return nil
}

func scanOpus(f *os.File, push func(int, int, []float32) error) error {
	r, h, err := oggreader.NewWith(f)
	if err != nil {
		return err
	}
	ch := int(h.Channels)
	if ch < 1 || ch > 2 {
		return errors.New("Opus requiere audio mono o estéreo")
	}
	d, err := opus.NewDecoderWithOutput(48000, ch)
	if err != nil {
		return err
	}
	block := make([]float32, 5760*ch)
	gain := float32(math.Pow(10, float64(int16(h.OutputGain))/5120))
	skip := int(h.PreSkip)
	var decoded uint64
	for {
		pkt, page, e := r.ParseNextPacket()
		if e != nil {
			return e
		}
		if bytes.HasPrefix(pkt, []byte("OpusTags")) {
			continue
		}
		n, e := d.DecodeToFloat32(pkt, block)
		if e != nil {
			return fmt.Errorf("Opus: %w", e)
		}
		valid := n
		if granule := page.GranulePosition; granule != ^uint64(0) && granule >= decoded && granule-decoded < uint64(n) {
			valid = int(granule - decoded)
		}
		decoded += uint64(n)
		start := min(skip, n)
		skip -= start
		if valid > start {
			out := block[start*ch : valid*ch]
			for i := range out {
				out[i] = max(-1, min(1, out[i]*gain))
			}
			if e := push(48000, ch, out); e != nil {
				return e
			}
		}
	}
}
