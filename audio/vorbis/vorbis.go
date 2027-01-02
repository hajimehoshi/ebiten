// Copyright 2015 Hajime Hoshi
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

// Package vorbis provides an Ogg/Vorbis decoder.
package vorbis

import (
	"errors"
	"fmt"
	"io"

	"github.com/ebitengine/media"
	mediaogg "github.com/ebitengine/media/ogg"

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
type Stream struct {
	readSeeker     io.ReadSeeker
	length         int64
	sampleRate     int
	seekable       bool
	bytesPerSample int64
}

// Read is an implementation of io.Reader's Read.
//
// Read returns only whole samples (4 bytes each in the 16-bit integer format, 8 bytes each in the 32-bit float format).
// For a non-empty buffer shorter than one sample, Read returns [io.ErrShortBuffer], or [io.EOF] once the stream has ended.
func (s *Stream) Read(p []byte) (int, error) {
	return s.readSeeker.Read(p)
}

// Seek is an implementation of io.Seeker's Seek.
//
// When seeking fails because the source is not an io.Seeker, the error wraps [errors.ErrUnsupported].
//
// Note that Seek can take long since decoding is a relatively heavy task.
//
// The returned position can differ from the requested one with a nil error: a position in the middle of a sample is
// rounded down to a sample boundary.
func (s *Stream) Seek(offset int64, whence int) (int64, error) {
	if !s.seekable {
		return 0, fmt.Errorf("vorbis: source must be io.Seeker: %w", errors.ErrUnsupported)
	}

	var base int64
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		cur, err := s.readSeeker.Seek(0, io.SeekCurrent)
		if err != nil {
			return 0, err
		}
		// A query does not seek the inner reader, so that the bytes it buffers are kept.
		if offset == 0 {
			return cur, nil
		}
		base = cur
	case io.SeekEnd:
		length := s.length
		if r, ok := s.readSeeker.(*convert.Resampling); ok {
			length = r.Length()
		}
		if length < 0 {
			return 0, fmt.Errorf("vorbis: seeking from the end is not possible when the length is unknown: %w", errors.ErrUnsupported)
		}
		base = length
	default:
		return 0, fmt.Errorf("vorbis: whence must be io.SeekStart, io.SeekCurrent, or io.SeekEnd but was %d", whence)
	}
	pos, ok := mathutil.AddForSeek(base, offset)
	if !ok {
		return 0, fmt.Errorf("vorbis: invalid seek offset %d for position %d", offset, base)
	}
	// A position in the middle of a sample is rounded down to a sample boundary, as reading from there
	// would return bytes straddling two samples.
	pos = pos / s.bytesPerSample * s.bytesPerSample
	return s.readSeeker.Seek(pos, io.SeekStart)
}

// Length returns the size of decoded stream in bytes.
//
// If the source is not io.Seeker, Length returns 0.
func (s *Stream) Length() int64 {
	if s.length < 0 {
		return 0
	}
	return s.length
}

// SampleRate returns the sample rate of the decoded stream.
func (s *Stream) SampleRate() int {
	return s.sampleRate
}

// DecodeF32 decodes Ogg/Vorbis data to playable stream in 32bit float, little endian, 2 channels (stereo) format.
//
// DecodeF32 returns error when decoding fails or IO error happens.
//
// The returned Stream's Seek is available only when src is an io.Seeker.
//
// A Stream doesn't close src even if src implements io.Closer.
// Closing the source is src owner's responsibility.
func DecodeF32(src io.Reader) (*Stream, error) {
	return decode(src, bitDepthInBytesFloat32)
}

// DecodeWithoutResampling decodes Ogg/Vorbis data to playable stream in signed 16bit integer, little endian, 2 channels (stereo) format.
//
// DecodeWithoutResampling returns error when decoding fails or IO error happens.
//
// The returned Stream's Seek is available only when src is an io.Seeker.
//
// A Stream doesn't close src even if src implements io.Closer.
// Closing the source is src owner's responsibility.
func DecodeWithoutResampling(src io.Reader) (*Stream, error) {
	return decode(src, bitDepthInBytesInt16)
}

// DecodeWithSampleRate decodes Ogg/Vorbis data to playable stream in signed 16bit integer, little endian, 2 channels (stereo) format.
//
// DecodeWithSampleRate returns error when decoding fails or IO error happens, or when sampleRate is not positive.
//
// DecodeWithSampleRate automatically resamples the stream to fit with sampleRate if necessary.
//
// The returned Stream's Seek is available only when src is an io.Seeker.
//
// A Stream doesn't close src even if src implements io.Closer.
// Closing the source is src owner's responsibility.
//
// Resampling can be a very heavy task. Stream has a cache for resampling, but the size is limited.
// Do not expect that Stream has a resampling cache even after whole data is played.
func DecodeWithSampleRate(sampleRate int, src io.Reader) (*Stream, error) {
	if sampleRate <= 0 {
		return nil, fmt.Errorf("vorbis: sample rate must be positive but was %d", sampleRate)
	}
	s, err := decode(src, bitDepthInBytesInt16)
	if err != nil {
		return nil, err
	}

	if sampleRate == s.sampleRate {
		return s, nil
	}

	var source io.Reader = s.readSeeker
	if !s.seekable {
		source = struct{ io.Reader }{source}
	}
	r := convert.NewResampling(source, s.length, s.sampleRate, sampleRate, bitDepthInBytesInt16)
	return &Stream{
		readSeeker:     r,
		length:         r.Length(),
		sampleRate:     sampleRate,
		seekable:       s.seekable,
		bytesPerSample: channelCount * bitDepthInBytesInt16,
	}, nil
}

func decode(src io.Reader, bitDepthInBytes int) (*Stream, error) {
	dec, err := mediaogg.NewDecoder(src)
	if err != nil {
		return nil, err
	}

	var foundAudio bool
	for _, info := range dec.Streams() {
		if info.Type == media.MediaTypeAudio {
			foundAudio = true
			if info.Codec != media.CodecVorbis {
				return nil, fmt.Errorf("vorbis: unsupported codec %q", info.Codec)
			}
			break
		}
	}
	if !foundAudio {
		return nil, errors.New("vorbis: no audio stream found")
	}

	_, seekable := src.(io.Seeker)
	var ms *mediastream.Stream
	switch bitDepthInBytes {
	case bitDepthInBytesFloat32:
		ms, err = mediastream.NewF32(dec, seekable)
	case bitDepthInBytesInt16:
		ms, err = mediastream.NewI16(dec, seekable)
	default:
		return nil, fmt.Errorf("vorbis: unsupported bit depth in bytes: %d", bitDepthInBytes)
	}
	if err != nil {
		return nil, err
	}
	return &Stream{
		readSeeker:     ms,
		length:         ms.Length(),
		sampleRate:     ms.SampleRate(),
		seekable:       seekable,
		bytesPerSample: int64(channelCount * bitDepthInBytes),
	}, nil
}

// Decode decodes Ogg/Vorbis data to playable stream in signed 16bit integer, little endian, 2 channels (stereo) format.
//
// Decode returns error when decoding fails or IO error happens.
//
// Decode automatically resamples the stream to fit with the audio context if necessary.
//
// The returned Stream's Seek is available only when src is an io.Seeker.
//
// A Stream doesn't close src even if src implements io.Closer.
// Closing the source is src owner's responsibility.
//
// Deprecated: as of v2.1. Use DecodeWithSampleRate instead.
func Decode(context *audio.Context, src io.Reader) (*Stream, error) {
	return DecodeWithSampleRate(context.SampleRate(), src)
}
