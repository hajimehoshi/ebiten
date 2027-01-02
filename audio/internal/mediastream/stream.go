// Copyright 2027 The Ebitengine Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package mediastream adapts a media.Decoder audio stream to an io.ReadSeeker
// producing interleaved stereo PCM bytes.
package mediastream

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"time"

	"github.com/ebitengine/media"

	"github.com/hajimehoshi/ebiten/v2/internal/mathutil"
)

const (
	frameSizeI16 = 4
	frameSizeF32 = 8
)

// Stream wraps a media.Decoder's audio stream as an io.ReadSeeker outputting
// 2-channel stereo little-endian PCM bytes (either 32-bit float or signed 16-bit int)
// at the stream's native sample rate.
type Stream struct {
	dec          media.Decoder
	seekable     bool
	streamIndex  int
	sampleRate   int
	srcChannels  int
	frameSize    int64
	totalSamples int64
	length       int64
	f32          bool

	buf    []byte
	bufOff int
	pos    int64
	atEnd  bool
}

// NewF32 returns a Stream outputting 32-bit float little-endian stereo PCM from d.
func NewF32(d media.Decoder, seekable bool) (*Stream, error) {
	return newStream(d, seekable, true)
}

// NewI16 returns a Stream outputting signed 16-bit integer little-endian stereo PCM from d.
func NewI16(d media.Decoder, seekable bool) (*Stream, error) {
	return newStream(d, seekable, false)
}

func newStream(d media.Decoder, seekable bool, f32 bool) (*Stream, error) {
	if d == nil {
		return nil, errors.New("mediastream: decoder is nil")
	}

	var info media.StreamInfo
	var found bool
	for _, s := range d.Streams() {
		if s.Type == media.MediaTypeAudio {
			info = s
			found = true
			break
		}
	}
	if !found {
		return nil, errors.New("mediastream: no audio stream found")
	}
	if info.SampleRate <= 0 {
		return nil, fmt.Errorf("mediastream: sample rate must be positive but was %d", info.SampleRate)
	}
	if info.Channels != 1 && info.Channels != 2 {
		return nil, fmt.Errorf("mediastream: number of channels must be 1 or 2 but was %d", info.Channels)
	}

	frameSize := int64(frameSizeI16)
	if f32 {
		frameSize = frameSizeF32
	}

	totalSamples := int64(-1)
	length := int64(-1)
	if info.Samples >= 0 {
		totalSamples = info.Samples
		var ok bool
		length, ok = mathutil.Mul(totalSamples, frameSize)
		if !ok {
			return nil, fmt.Errorf("mediastream: stream length overflows int64")
		}
	}

	return &Stream{
		dec:          d,
		seekable:     seekable,
		streamIndex:  info.Index,
		sampleRate:   info.SampleRate,
		srcChannels:  info.Channels,
		frameSize:    frameSize,
		totalSamples: totalSamples,
		length:       length,
		f32:          f32,
	}, nil
}

// Read implements io.Reader, returning whole stereo frames.
func (s *Stream) Read(p []byte) (int, error) {
	if s.atEnd {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	if len(p) < int(s.frameSize) {
		return 0, io.ErrShortBuffer
	}

	maxBytes := len(p) / int(s.frameSize) * int(s.frameSize)

	if s.bufOff == len(s.buf) {
		for {
			frame, err := s.dec.NextFrame()
			if errors.Is(err, io.EOF) {
				s.atEnd = true
				return 0, io.EOF
			}
			if err != nil {
				return 0, err
			}
			if frame.StreamIndex != s.streamIndex || frame.Type != media.MediaTypeAudio || len(frame.Samples) == 0 {
				continue
			}
			if frame.SampleRate != s.sampleRate || frame.Channels != s.srcChannels {
				return 0, fmt.Errorf("mediastream: stream parameters changed mid-stream (got %d Hz, %d ch; want %d Hz, %d ch)", frame.SampleRate, frame.Channels, s.sampleRate, s.srcChannels)
			}
			if len(frame.Samples)%s.srcChannels != 0 {
				return 0, fmt.Errorf("mediastream: sample count %d is not a multiple of channel count %d", len(frame.Samples), s.srcChannels)
			}

			s.encodeFrame(frame.Samples)
			s.bufOff = 0
			break
		}
	}

	n := copy(p[:maxBytes], s.buf[s.bufOff:])
	s.bufOff += n
	s.pos += int64(n)
	return n, nil
}

func (s *Stream) encodeFrame(samples []float32) {
	sampleFrames := len(samples) / s.srcChannels
	needed := sampleFrames * int(s.frameSize)
	if cap(s.buf) < needed {
		s.buf = make([]byte, needed)
	} else {
		s.buf = s.buf[:needed]
	}

	if s.f32 {
		if s.srcChannels == 1 {
			for i, v := range samples {
				bits := math.Float32bits(v)
				off := i * frameSizeF32
				binary.LittleEndian.PutUint32(s.buf[off:], bits)
				binary.LittleEndian.PutUint32(s.buf[off+4:], bits)
			}
		} else {
			for i, v := range samples {
				binary.LittleEndian.PutUint32(s.buf[i*4:], math.Float32bits(v))
			}
		}
		return
	}

	if s.srcChannels == 1 {
		for i, v := range samples {
			u := uint16(float32ToInt16(v))
			off := i * frameSizeI16
			binary.LittleEndian.PutUint16(s.buf[off:], u)
			binary.LittleEndian.PutUint16(s.buf[off+2:], u)
		}
	} else {
		for i, v := range samples {
			binary.LittleEndian.PutUint16(s.buf[i*2:], uint16(float32ToInt16(v)))
		}
	}
}

func float32ToInt16(f float32) int16 {
	if math.IsNaN(float64(f)) {
		return 0
	}
	v := math.Round(float64(f) * 32768)
	if v < -32768 {
		return -32768
	}
	if v > 32767 {
		return 32767
	}
	return int16(v)
}

// Seek implements io.Seeker, rounding the target position down to a stereo frame boundary.
func (s *Stream) Seek(offset int64, whence int) (int64, error) {
	if !s.seekable {
		return 0, fmt.Errorf("mediastream: source must be io.Seeker: %w (%w)", media.ErrSeekNotSupported, errors.ErrUnsupported)
	}
	if offset == 0 && whence == io.SeekCurrent {
		return s.pos, nil
	}

	var base int64
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		base = s.pos
	case io.SeekEnd:
		if s.totalSamples < 0 {
			return 0, errors.New("mediastream: cannot seek from end with unknown stream length")
		}
		base = s.length
	default:
		return 0, fmt.Errorf("mediastream: whence must be io.SeekStart, io.SeekCurrent, or io.SeekEnd but was %d", whence)
	}

	pos, ok := mathutil.AddForSeek(base, offset)
	if !ok {
		return 0, fmt.Errorf("mediastream: invalid seek offset %d for position %d", offset, base)
	}
	pos = pos / s.frameSize * s.frameSize

	if s.totalSamples >= 0 && pos >= s.length {
		s.buf = s.buf[:0]
		s.bufOff = 0
		s.pos = pos
		s.atEnd = true
		return pos, nil
	}

	targetSample := pos / s.frameSize
	ts, ok := samplesToDuration(targetSample, s.sampleRate)
	if !ok {
		return 0, fmt.Errorf("mediastream: seek target %d overflows time.Duration", targetSample)
	}

	if err := s.dec.Seek(ts); err != nil {
		if errors.Is(err, media.ErrSeekNotSupported) {
			return 0, fmt.Errorf("mediastream: %w (%w)", err, errors.ErrUnsupported)
		}
		return 0, err
	}

	s.buf = s.buf[:0]
	s.bufOff = 0
	s.pos = pos
	s.atEnd = false
	return s.pos, nil
}

func samplesToDuration(samples int64, sampleRate int) (time.Duration, bool) {
	const nsPerSec = int64(time.Second)
	sr := int64(sampleRate)
	sec := samples / sr
	rem := samples % sr
	if sec > math.MaxInt64/nsPerSec {
		return 0, false
	}
	hi, lo := bits.Mul64(uint64(rem), uint64(nsPerSec))
	lo, carry := bits.Add64(lo, uint64(sr/2), 0)
	hi += carry
	remNS, _ := bits.Div64(hi, lo, uint64(sr))
	secNS := sec * nsPerSec
	if secNS > math.MaxInt64-int64(remNS) {
		return 0, false
	}
	return time.Duration(secNS + int64(remNS)), true
}

// Length returns the total decoded stream length in bytes, or -1 if unknown.
func (s *Stream) Length() int64 {
	return s.length
}

// SampleRate returns the audio sample rate in Hz.
func (s *Stream) SampleRate() int {
	return s.sampleRate
}
