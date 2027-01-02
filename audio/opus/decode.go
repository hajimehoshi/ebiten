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

// Package opus provides an Ogg/Opus decoder.
package opus

import (
	"errors"
	"fmt"
	"io"

	"github.com/ebitengine/media"
	mediaogg "github.com/ebitengine/media/ogg"

	"github.com/hajimehoshi/ebiten/v2/audio/internal/mediastream"
)

const (
	bitDepthInBytesInt16   = 2
	bitDepthInBytesFloat32 = 4
)

// Stream is a decoded audio stream.
type Stream struct {
	stream *mediastream.Stream
}

// Read is an implementation of io.Reader's Read.
//
// Read returns only whole stereo samples (4 bytes each for Decode, 8 bytes each for DecodeF32).
// For a non-empty buffer shorter than one sample, Read returns [io.ErrShortBuffer], or [io.EOF] once the stream has ended.
func (s *Stream) Read(buf []byte) (int, error) {
	return s.stream.Read(buf)
}

// Seek is an implementation of io.Seeker's Seek.
//
// When seeking fails because the source is not an io.Seeker, the error wraps [errors.ErrUnsupported].
//
// The returned position can differ from the requested one with a nil error: a position in the middle of a sample is
// rounded down to a sample boundary.
func (s *Stream) Seek(offset int64, whence int) (int64, error) {
	return s.stream.Seek(offset, whence)
}

// Length returns the size of the decoded stream in bytes, or -1 if the length is unknown
// (such as when the source is not an io.Seeker).
func (s *Stream) Length() int64 {
	return s.stream.Length()
}

// SampleRate returns the sample rate of the decoded stream in Hz.
func (s *Stream) SampleRate() int {
	return s.stream.SampleRate()
}

// DecodeF32 decodes Ogg/Opus data to a playable stream in 32-bit float, little-endian, 2-channel stereo format.
//
// The returned Stream's Seek is available only when src is an io.Seeker.
//
// A Stream does not close src even if src implements io.Closer.
// Closing the source is the caller's responsibility.
func DecodeF32(src io.Reader) (*Stream, error) {
	return decode(src, bitDepthInBytesFloat32)
}

// Decode decodes Ogg/Opus data to a playable stream in signed 16-bit integer, little-endian, 2-channel stereo format.
//
// The returned Stream's Seek is available only when src is an io.Seeker.
//
// A Stream does not close src even if src implements io.Closer.
// Closing the source is the caller's responsibility.
func Decode(src io.Reader) (*Stream, error) {
	return decode(src, bitDepthInBytesInt16)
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
			if info.Codec != media.CodecOpus {
				return nil, fmt.Errorf("opus: unsupported codec %q", info.Codec)
			}
			break
		}
	}
	if !foundAudio {
		return nil, errors.New("opus: no audio stream found")
	}

	_, seekable := src.(io.Seeker)
	var ms *mediastream.Stream
	switch bitDepthInBytes {
	case bitDepthInBytesFloat32:
		ms, err = mediastream.NewF32(dec, seekable)
	case bitDepthInBytesInt16:
		ms, err = mediastream.NewI16(dec, seekable)
	default:
		return nil, fmt.Errorf("opus: unsupported bit depth in bytes: %d", bitDepthInBytes)
	}
	if err != nil {
		return nil, err
	}
	return &Stream{
		stream: ms,
	}, nil
}
