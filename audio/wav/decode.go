// Copyright 2016 Hajime Hoshi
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

// Package wav provides a WAV (RIFF) decoder.
package wav

import (
	"errors"
	"fmt"
	"io"

	"github.com/ebitengine/media"
	mediawav "github.com/ebitengine/media/wav"

	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/audio/internal/convert"
	"github.com/hajimehoshi/ebiten/v2/audio/internal/mediastream"
	"github.com/hajimehoshi/ebiten/v2/internal/mathutil"
)

const (
	channelCount           = 2
	bitDepthInBytesInt16   = 2
	bitDepthInBytesFloat32 = 4
)

// Stream is a decoded audio stream.
//
// The format is signed 16bit integer little endian PCM (DecodeWithoutResampling, etc.),
// or 32bit float little endian PCM (DecodeF32).
// The channel count is 2.
type Stream struct {
	inner      io.ReadSeeker
	size       int64
	sampleRate int
	seekable   bool

	// bytesPerSample is the size in bytes of one sample across all the channels.
	bytesPerSample int64
}

// Read is an implementation of io.Reader's Read.
//
// Read returns only whole samples (4 bytes each in the 16-bit integer format, 8 bytes each in the 32-bit float format).
// For a non-empty buffer shorter than one sample, Read returns [io.ErrShortBuffer], or [io.EOF] once the stream has ended.
func (s *Stream) Read(p []byte) (int, error) {
	return s.inner.Read(p)
}

// Seek is an implementation of io.Seeker's Seek.
//
// When seeking fails because the source is not an io.Seeker, the error wraps [errors.ErrUnsupported].
//
// The returned position can differ from the requested one with a nil error: a position in the middle of a sample is
// rounded down to a sample boundary.
func (s *Stream) Seek(offset int64, whence int) (int64, error) {
	var base int64
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		cur, err := s.inner.Seek(0, io.SeekCurrent)
		if err != nil {
			return 0, err
		}
		// A query does not seek the inner reader, so that the bytes it buffers are kept.
		if offset == 0 {
			return cur, nil
		}
		base = cur
	case io.SeekEnd:
		// The end is unknown, so the underlying reader reports the error.
		if s.size < 0 {
			return s.inner.Seek(offset, whence)
		}
		base = s.size
	default:
		return 0, fmt.Errorf("wav: whence must be io.SeekStart, io.SeekCurrent, or io.SeekEnd but was %d", whence)
	}
	pos, ok := mathutil.AddForSeek(base, offset)
	if !ok {
		return 0, fmt.Errorf("wav: invalid seek offset %d for position %d", offset, base)
	}
	// A position in the middle of a sample is rounded down to a sample boundary, as reading from there
	// would return bytes straddling two samples.
	pos = pos / s.bytesPerSample * s.bytesPerSample
	return s.inner.Seek(pos, io.SeekStart)
}

// Length returns the size of decoded stream in bytes.
//
// Length returns -1 when the size is unknown. The size is initially unknown when the 'data' chunk does not
// declare its size and the source cannot seek to its end. Resampling determines the size when it reaches the source's end.
func (s *Stream) Length() int64 {
	if r, ok := s.inner.(*convert.Resampling); ok {
		return r.Length()
	}
	return s.size
}

// SampleRate returns the sample rate of the decoded stream.
func (s *Stream) SampleRate() int {
	return s.sampleRate
}

// DecodeF32 decodes WAV (RIFF) data to a playable stream in 32-bit float, little endian, 2 channels (stereo) format.
//
// The src format must be 1 or 2 channels of 8, 16, 24, or 32-bit little endian PCM, 32 or 64-bit IEEE float,
// or WAVE_FORMAT_EXTENSIBLE with a supported PCM or IEEE float subformat.
// The src format is converted into 2 channels and 32-bit float.
//
// DecodeF32 returns an error when decoding fails or an IO error happens.
//
// The returned Stream's Seek returns an error when src is not an io.Seeker.
//
// A Stream doesn't close src even if src implements io.Closer.
// Closing the source is the src owner's responsibility.
func DecodeF32(src io.Reader) (*Stream, error) {
	return decode(src, bitDepthInBytesFloat32)
}

// DecodeWithoutResampling decodes WAV (RIFF) data to a playable stream in signed 16-bit integer, little endian, 2 channels (stereo) format.
//
// The src format must be 1 or 2 channels of 8, 16, 24, or 32-bit little endian PCM, 32 or 64-bit IEEE float,
// or WAVE_FORMAT_EXTENSIBLE with a supported PCM or IEEE float subformat.
// The src format is converted into 2 channels and 16-bit.
//
// DecodeWithoutResampling returns an error when decoding fails or an IO error happens.
//
// The returned Stream's Seek returns an error when src is not an io.Seeker.
//
// A Stream doesn't close src even if src implements io.Closer.
// Closing the source is the src owner's responsibility.
func DecodeWithoutResampling(src io.Reader) (*Stream, error) {
	return decode(src, bitDepthInBytesInt16)
}

// DecodeWithSampleRate decodes WAV (RIFF) data to a playable stream in signed 16-bit integer, little endian, 2 channels (stereo) format.
//
// The src format must be 1 or 2 channels of 8, 16, 24, or 32-bit little endian PCM, 32 or 64-bit IEEE float,
// or WAVE_FORMAT_EXTENSIBLE with a supported PCM or IEEE float subformat.
// The src format is converted into 2 channels and 16-bit.
//
// DecodeWithSampleRate returns an error when decoding fails, an IO error happens, or sampleRate is not positive.
//
// DecodeWithSampleRate automatically resamples the stream to fit with sampleRate if necessary.
//
// The returned Stream's Seek returns an error when src is not an io.Seeker.
//
// A Stream doesn't close src even if src implements io.Closer.
// Closing the source is the src owner's responsibility.
//
// Resampling can be a very heavy task. Stream has a cache for resampling, but the size is limited.
// Do not expect that Stream has a resampling cache even after whole data is played.
func DecodeWithSampleRate(sampleRate int, src io.Reader) (*Stream, error) {
	if sampleRate <= 0 {
		return nil, fmt.Errorf("wav: sample rate must be positive but was %d", sampleRate)
	}
	s, err := decode(src, bitDepthInBytesInt16)
	if err != nil {
		return nil, err
	}

	if sampleRate == s.sampleRate {
		return s, nil
	}

	var source io.Reader = s.inner
	if !s.seekable {
		source = struct{ io.Reader }{source}
	}
	r := convert.NewResampling(source, s.size, s.sampleRate, sampleRate, bitDepthInBytesInt16)
	return &Stream{
		inner:          r,
		size:           r.Length(),
		sampleRate:     sampleRate,
		seekable:       s.seekable,
		bytesPerSample: channelCount * bitDepthInBytesInt16,
	}, nil
}

func decode(src io.Reader, bitDepthInBytes int) (*Stream, error) {
	dec, err := mediawav.NewDecoder(src)
	if err != nil {
		return nil, err
	}
	_, seekable := src.(io.Seeker)
	if seekable {
		for _, info := range dec.Streams() {
			if info.Type == media.MediaTypeAudio {
				if info.Samples <= 0 {
					if err := dec.Seek(0); errors.Is(err, media.ErrSeekNotSupported) {
						seekable = false
					}
				}
				break
			}
		}
	}
	var ms *mediastream.Stream
	switch bitDepthInBytes {
	case bitDepthInBytesFloat32:
		ms, err = mediastream.NewF32(dec, seekable)
	case bitDepthInBytesInt16:
		ms, err = mediastream.NewI16(dec, seekable)
	default:
		return nil, fmt.Errorf("wav: unsupported bit depth in bytes: %d", bitDepthInBytes)
	}
	if err != nil {
		return nil, err
	}
	size := ms.Length()
	if size == 0 && !seekable {
		size = -1
	}
	return &Stream{
		inner:          ms,
		size:           size,
		sampleRate:     ms.SampleRate(),
		seekable:       seekable,
		bytesPerSample: int64(channelCount * bitDepthInBytes),
	}, nil
}

// Decode decodes WAV (RIFF) data to a playable stream in signed 16-bit integer, little endian, 2 channels (stereo) format.
//
// The src format must be 1 or 2 channels of 8, 16, 24, or 32-bit little endian PCM, 32 or 64-bit IEEE float,
// or WAVE_FORMAT_EXTENSIBLE with a supported PCM or IEEE float subformat.
// The src format is converted into 2 channels and 16-bit.
//
// Decode returns an error when decoding fails or an IO error happens.
//
// Decode automatically resamples the stream to fit with the audio context if necessary.
//
// The returned Stream's Seek returns an error when src is not an io.Seeker.
//
// A Stream doesn't close src even if src implements io.Closer.
// Closing the source is the src owner's responsibility.
//
// Deprecated: as of v2.1. Use DecodeWithSampleRate instead.
func Decode(context *audio.Context, src io.Reader) (*Stream, error) {
	return DecodeWithSampleRate(context.SampleRate(), src)
}
