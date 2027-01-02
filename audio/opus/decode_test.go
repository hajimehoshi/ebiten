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

package opus_test

import (
	"bytes"
	_ "embed"
	"errors"
	"io"
	"math"
	"os"
	"testing"

	"github.com/hajimehoshi/ebiten/v2/audio/opus"
)

var (
	//go:embed test_mono.opus
	testMonoOpus []byte

	//go:embed test_stereo.opus
	testStereoOpus []byte
)

type decoderCase struct {
	name      string
	frameSize int
	decode    func(io.Reader) (*opus.Stream, error)
}

var decoderCases = []decoderCase{
	{
		name:      "Decode",
		frameSize: 4,
		decode:    opus.Decode,
	},
	{
		name:      "DecodeF32",
		frameSize: 8,
		decode:    opus.DecodeF32,
	},
}

type fixtureCase struct {
	name string
	data []byte
	mono bool
}

var fixtureCases = []fixtureCase{
	{
		name: "Mono",
		data: testMonoOpus,
		mono: true,
	},
	{
		name: "Stereo",
		data: testStereoOpus,
		mono: false,
	},
}

type readerOnly struct {
	r io.Reader
}

func (r *readerOnly) Read(buf []byte) (int, error) {
	return r.r.Read(buf)
}

type countingReadSeeker struct {
	rs        io.ReadSeeker
	seekCalls int
}

func (c *countingReadSeeker) Read(buf []byte) (int, error) {
	return c.rs.Read(buf)
}

func (c *countingReadSeeker) Seek(offset int64, whence int) (int64, error) {
	c.seekCalls++
	return c.rs.Seek(offset, whence)
}

func TestDecodeFixtures(t *testing.T) {
	for _, fc := range fixtureCases {
		t.Run(fc.name, func(t *testing.T) {
			for _, dc := range decoderCases {
				t.Run(dc.name, func(t *testing.T) {
					s, err := dc.decode(bytes.NewReader(fc.data))
					if err != nil {
						t.Fatal(err)
					}

					if got, want := s.SampleRate(), 48000; got != want {
						t.Errorf("SampleRate(): got %d, want %d", got, want)
					}
					if s.Length() <= 0 {
						t.Errorf("Length(): got %d, want > 0", s.Length())
					}

					decoded, err := io.ReadAll(s)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := s.Length(), int64(len(decoded)); got != want {
						t.Errorf("Length(): got %d, want %d", got, want)
					}
					if len(decoded)%dc.frameSize != 0 {
						t.Errorf("len(decoded) %d is not a multiple of frame size %d", len(decoded), dc.frameSize)
					}

					if fc.mono {
						half := dc.frameSize / 2
						for off := 0; off+dc.frameSize <= len(decoded); off += dc.frameSize {
							left := decoded[off : off+half]
							right := decoded[off+half : off+dc.frameSize]
							if !bytes.Equal(left, right) {
								t.Errorf("mono frame at byte %d: left %x != right %x", off, left, right)
								break
							}
						}
					}
				})
			}
		})
	}
}

func TestNonSeekable(t *testing.T) {
	for _, fc := range fixtureCases {
		t.Run(fc.name, func(t *testing.T) {
			for _, dc := range decoderCases {
				t.Run(dc.name, func(t *testing.T) {
					seekableStream, err := dc.decode(bytes.NewReader(fc.data))
					if err != nil {
						t.Fatal(err)
					}
					want, err := io.ReadAll(seekableStream)
					if err != nil {
						t.Fatal(err)
					}

					s, err := dc.decode(&readerOnly{
						r: bytes.NewReader(fc.data),
					})
					if err != nil {
						t.Fatal(err)
					}

					if got, wantLen := s.Length(), int64(-1); got != wantLen {
						t.Errorf("Length(): got %d, want %d", got, wantLen)
					}
					for _, whence := range []int{io.SeekStart, io.SeekCurrent, io.SeekEnd} {
						if _, err := s.Seek(0, whence); !errors.Is(err, errors.ErrUnsupported) {
							t.Errorf("Seek(0, %d): got %v, want errors.ErrUnsupported", whence, err)
						}
					}

					got, err := io.ReadAll(s)
					if err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(got, want) {
						t.Errorf("non-seekable output differs from seekable output (got %d bytes, want %d bytes)", len(got), len(want))
					}
				})
			}
		})
	}
}

func TestRejectVorbisCodec(t *testing.T) {
	vorbisData, err := os.ReadFile("../vorbis/test_mono.ogg")
	if err != nil {
		t.Fatal(err)
	}

	for _, dc := range decoderCases {
		t.Run(dc.name, func(t *testing.T) {
			if _, err := dc.decode(bytes.NewReader(vorbisData)); err == nil {
				t.Errorf("%s(vorbis): got nil error, want non-nil error", dc.name)
			}
		})
	}
}

func TestShortBuffer(t *testing.T) {
	for _, fc := range fixtureCases {
		t.Run(fc.name, func(t *testing.T) {
			for _, dc := range decoderCases {
				t.Run(dc.name, func(t *testing.T) {
					s, err := dc.decode(bytes.NewReader(fc.data))
					if err != nil {
						t.Fatal(err)
					}

					if n, err := s.Read(nil); n != 0 || err != nil {
						t.Errorf("Read(nil): got (%d, %v), want (0, nil)", n, err)
					}
					for size := 1; size < dc.frameSize; size++ {
						if n, err := s.Read(make([]byte, size)); n != 0 || !errors.Is(err, io.ErrShortBuffer) {
							t.Errorf("Read(len=%d): got (%d, %v), want (0, %v)", size, n, err, io.ErrShortBuffer)
						}
					}

					n, err := io.Copy(io.Discard, s)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := n, s.Length(); got != want {
						t.Errorf("bytes delivered after short reads: got %d, want %d", got, want)
					}
				})
			}
		})
	}
}

func TestSeek(t *testing.T) {
	for _, fc := range fixtureCases {
		t.Run(fc.name, func(t *testing.T) {
			for _, dc := range decoderCases {
				t.Run(dc.name, func(t *testing.T) {
					src := &countingReadSeeker{
						rs: bytes.NewReader(fc.data),
					}
					s, err := dc.decode(src)
					if err != nil {
						t.Fatal(err)
					}
					frameSize := int64(dc.frameSize)
					length := s.Length()

					// Read the initial bytes as a reference for later verification.
					first := make([]byte, frameSize*16)
					if _, err := io.ReadFull(s, first); err != nil {
						t.Fatal(err)
					}

					// Seek(0, io.SeekCurrent) must report the current position without seeking the underlying source.
					seeksBefore := src.seekCalls
					pos, err := s.Seek(0, io.SeekCurrent)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := pos, int64(len(first)); got != want {
						t.Errorf("Seek(0, io.SeekCurrent): got %d, want %d", got, want)
					}
					if src.seekCalls != seeksBefore {
						t.Errorf("Seek(0, io.SeekCurrent) called underlying Seek %d times, want 0", src.seekCalls-seeksBefore)
					}

					// SeekStart, SeekCurrent, and SeekEnd.
					mid := length / 2 / frameSize * frameSize
					pos, err = s.Seek(mid, io.SeekStart)
					if err != nil {
						t.Fatal(err)
					}
					if pos != mid {
						t.Errorf("Seek(%d, io.SeekStart): got %d, want %d", mid, pos, mid)
					}

					delta := frameSize * 16
					pos, err = s.Seek(delta, io.SeekCurrent)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := pos, mid+delta; got != want {
						t.Errorf("Seek(%d, io.SeekCurrent): got %d, want %d", delta, got, want)
					}

					pos, err = s.Seek(-frameSize*4, io.SeekEnd)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := pos, length-frameSize*4; got != want {
						t.Errorf("Seek(%d, io.SeekEnd): got %d, want %d", -frameSize*4, got, want)
					}

					// Unaligned positions are rounded down to the frame boundary.
					pos, err = s.Seek(frameSize+1, io.SeekStart)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := pos, frameSize; got != want {
						t.Errorf("Seek(%d, io.SeekStart): got %d, want %d", frameSize+1, got, want)
					}

					pos, err = s.Seek(-(frameSize + 1), io.SeekEnd)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := pos, (length-frameSize-1)/frameSize*frameSize; got != want {
						t.Errorf("Seek(%d, io.SeekEnd): got %d, want %d", -(frameSize + 1), got, want)
					}

					// Past-end seek returns the aligned position, yields io.EOF on Read, and recovers on Seek back.
					pastEnd := length + frameSize*10 + 1
					wantPastEnd := pastEnd / frameSize * frameSize
					pos, err = s.Seek(pastEnd, io.SeekStart)
					if err != nil {
						t.Fatal(err)
					}
					if pos != wantPastEnd {
						t.Errorf("Seek(%d, io.SeekStart): got %d, want %d", pastEnd, pos, wantPastEnd)
					}
					if n, err := s.Read(make([]byte, dc.frameSize)); n != 0 || !errors.Is(err, io.EOF) {
						t.Errorf("Read after past-end seek: got (%d, %v), want (0, io.EOF)", n, err)
					}

					pos, err = s.Seek(0, io.SeekStart)
					if err != nil {
						t.Fatal(err)
					}
					if pos != 0 {
						t.Errorf("Seek(0, io.SeekStart) after past-end: got %d, want 0", pos)
					}
					gotFirst := make([]byte, len(first))
					if _, err := io.ReadFull(s, gotFirst); err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(gotFirst, first) {
						t.Errorf("Read after seeking back to 0 does not match initial stream bytes")
					}
				})
			}
		})
	}
}

func TestSeekErrors(t *testing.T) {
	for _, dc := range decoderCases {
		t.Run(dc.name, func(t *testing.T) {
			s, err := dc.decode(bytes.NewReader(testStereoOpus))
			if err != nil {
				t.Fatal(err)
			}
			frameSize := int64(dc.frameSize)
			length := s.Length()

			// Invalid whence.
			for _, whence := range []int{-1, 3, 100} {
				if _, err := s.Seek(0, whence); err == nil {
					t.Errorf("Seek(0, %d): got nil error, want non-nil error", whence)
				}
			}

			// Negative and small-negative offsets from all whences.
			for _, offset := range []int64{-100, -8, -7, -6, -5, -4, -3, -2, -1} {
				if _, err := s.Seek(offset, io.SeekStart); err == nil {
					t.Errorf("Seek(%d, io.SeekStart): got nil error, want non-nil error", offset)
				}
				if _, err := s.Seek(offset, io.SeekCurrent); err == nil {
					t.Errorf("Seek(%d, io.SeekCurrent) at 0: got nil error, want non-nil error", offset)
				}
				if _, err := s.Seek(-length+offset, io.SeekEnd); err == nil {
					t.Errorf("Seek(-length%+d, io.SeekEnd): got nil error, want non-nil error", offset)
				}
			}

			// Overflowing offsets from non-zero position.
			target := frameSize * 8
			if _, err := s.Seek(target, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			for _, whence := range []int{io.SeekCurrent, io.SeekEnd} {
				if _, err := s.Seek(math.MaxInt64, whence); err == nil {
					t.Errorf("Seek(MaxInt64, %d): got nil error, want non-nil error", whence)
				}
				if pos, err := s.Seek(0, io.SeekCurrent); err != nil || pos != target {
					t.Errorf("position after rejected overflow seek: got (%d, %v), want (%d, nil)", pos, err, target)
				}
			}

			// Stream must remain intact and readable after all rejected seeks.
			buf := make([]byte, dc.frameSize*8)
			if _, err := io.ReadFull(s, buf); err != nil {
				t.Fatalf("ReadFull after rejected seeks: %v", err)
			}
		})
	}
}
