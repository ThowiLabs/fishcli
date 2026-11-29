package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
)

// wavAudio holds decoded audio as normalized interleaved samples. Only
// the standard library is used: no ffmpeg, no MP3 decoding. Scenes are
// generated as wav so the mix can be done in pure Go.
type wavAudio struct {
	sampleRate int
	channels   int
	samples    []float64
}

func (w *wavAudio) frames() int {
	if w.channels == 0 {
		return 0
	}
	return len(w.samples) / w.channels
}

func (w *wavAudio) durationSeconds() float64 {
	if w.sampleRate == 0 {
		return 0
	}
	return float64(w.frames()) / float64(w.sampleRate)
}

func readWav(path string) (*wavAudio, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	audio, err := parseWav(data)
	if err != nil {
		return nil, fmt.Errorf("read wav %s: %w", path, err)
	}
	return audio, nil
}

func parseWav(data []byte) (*wavAudio, error) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, fmt.Errorf("not a wav file")
	}
	var fmtChunk, dataChunk []byte
	offset := 12
	for offset+8 <= len(data) {
		id := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		start := offset + 8
		end := start + size
		if end > len(data) {
			return nil, fmt.Errorf("truncated wav chunk %q", id)
		}
		switch id {
		case "fmt ":
			fmtChunk = data[start:end]
		case "data":
			dataChunk = data[start:end]
		}
		offset = end
		if size%2 == 1 {
			offset++
		}
	}
	if fmtChunk == nil || dataChunk == nil {
		return nil, fmt.Errorf("wav is missing fmt or data chunk")
	}
	if len(fmtChunk) < 16 {
		return nil, fmt.Errorf("wav fmt chunk too short")
	}
	format := binary.LittleEndian.Uint16(fmtChunk[0:2])
	channels := int(binary.LittleEndian.Uint16(fmtChunk[2:4]))
	sampleRate := int(binary.LittleEndian.Uint32(fmtChunk[4:8]))
	blockAlign := int(binary.LittleEndian.Uint16(fmtChunk[12:14]))
	bits := int(binary.LittleEndian.Uint16(fmtChunk[14:16]))
	if format != 1 && format != 3 {
		return nil, fmt.Errorf("unsupported wav format %d (only PCM and float)", format)
	}
	if channels < 1 || sampleRate < 1 || blockAlign < 1 {
		return nil, fmt.Errorf("invalid wav header")
	}
	bytesPerSample := bits / 8
	if bytesPerSample < 1 || blockAlign != channels*bytesPerSample {
		return nil, fmt.Errorf("unsupported wav layout: %d bits, %d channels", bits, channels)
	}
	frames := len(dataChunk) / blockAlign
	samples := make([]float64, 0, frames*channels)
	for i := 0; i < frames; i++ {
		for ch := 0; ch < channels; ch++ {
			off := i*blockAlign + ch*bytesPerSample
			samples = append(samples, decodeSample(dataChunk[off:off+bytesPerSample], format, bits))
		}
	}
	return &wavAudio{sampleRate: sampleRate, channels: channels, samples: samples}, nil
}

func decodeSample(b []byte, format uint16, bits int) float64 {
	if format == 3 {
		switch bits {
		case 32:
			return float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
		case 64:
			return math.Float64frombits(binary.LittleEndian.Uint64(b))
		}
		return 0
	}
	switch bits {
	case 8:
		return (float64(b[0]) - 128) / 128
	case 16:
		return float64(int16(binary.LittleEndian.Uint16(b))) / 32768
	case 24:
		v := int32(b[0]) | int32(b[1])<<8 | int32(b[2])<<16
		if v&(1<<23) != 0 {
			v -= 1 << 24
		}
		return float64(v) / 8388608
	case 32:
		return float64(int32(binary.LittleEndian.Uint32(b))) / 2147483648
	}
	return 0
}

// writeWav writes PCM 16-bit wav, through a temporary file renamed only
// on success, like the generated scene files.
func writeWav(path string, audio *wavAudio) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	dataLen := len(audio.samples) * 2
	buf := make([]byte, 0, 44+dataLen)
	buf = append(buf, []byte("RIFF")...)
	buf = appendUint32(buf, uint32(36+dataLen))
	buf = append(buf, []byte("WAVE")...)
	buf = append(buf, []byte("fmt ")...)
	buf = appendUint32(buf, 16)
	buf = appendUint16(buf, 1)
	buf = appendUint16(buf, uint16(audio.channels))
	buf = appendUint32(buf, uint32(audio.sampleRate))
	buf = appendUint32(buf, uint32(audio.sampleRate*audio.channels*2))
	buf = appendUint16(buf, uint16(audio.channels*2))
	buf = appendUint16(buf, 16)
	buf = append(buf, []byte("data")...)
	buf = appendUint32(buf, uint32(dataLen))
	for _, s := range audio.samples {
		if s > 1 {
			s = 1
		}
		if s < -1 {
			s = -1
		}
		buf = appendUint16(buf, uint16(int16(math.Round(s*32767))))
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, buf, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func appendUint16(buf []byte, v uint16) []byte {
	var b [2]byte
	binary.LittleEndian.PutUint16(b[:], v)
	return append(buf, b[:]...)
}

func appendUint32(buf []byte, v uint32) []byte {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	return append(buf, b[:]...)
}
