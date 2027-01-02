// Copyright 2018 The Ebiten Authors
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

package vorbis_test

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"testing"

	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/audio/vorbis"
)

var (
	// test_mono.ogg is in the public domain.
	// https://commons.wikimedia.org/wiki/File:Coins_dropped_on_wooden_floor.ogg
	//go:embed test_mono.ogg
	test_mono_ogg []byte

	// test_stereo.ogg is in the public domain.
	// https://commons.wikimedia.org/wiki/File:Example_sound_file_in_Ogg_Vorbis_format.ogg
	//go:embed test_stereo.ogg
	test_stereo_ogg []byte

	// test_tooshort.ogg is in the public domain.
	// https://opengameart.org/content/jumping-man-sounds
	//go:embed test_tooshort.ogg
	test_tooshort_ogg []byte
)

var audioContext = audio.NewContext(44100)

func TestMono(t *testing.T) {
	bs := test_mono_ogg

	s, err := vorbis.DecodeWithSampleRate(audioContext.SampleRate(), bytes.NewReader(bs))
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := io.ReadAll(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) == 0 {
		t.Fatalf("len(decoded): got 0, want > 0")
	}
	if got, want := s.Length(), int64(len(decoded)); got != want {
		t.Errorf("s.Length(): got: %d, want: %d", got, want)
	}

	if got, want := s.SampleRate(), audioContext.SampleRate(); got != want {
		t.Errorf("s.SampleRate(): got: %d, want: %d", got, want)
	}
}

func TestMonoF32(t *testing.T) {
	bs := test_mono_ogg

	s, err := vorbis.DecodeF32(bytes.NewReader(bs))
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := io.ReadAll(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded) == 0 {
		t.Fatalf("len(decoded): got 0, want > 0")
	}
	if got, want := s.Length(), int64(len(decoded)); got != want {
		t.Errorf("s.Length(): got: %d, want: %d", got, want)
	}
}

func TestStereoF32Seek(t *testing.T) {
	bs := test_stereo_ogg

	s, err := vorbis.DecodeF32(bytes.NewReader(bs))
	if err != nil {
		t.Fatal(err)
	}

	// A stream decoded by audio/vorbis.DecodeF32() is always 32bit float stereo.
	const sampleSize = 2 * 4

	pos, err := s.Seek(0, io.SeekEnd)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pos, s.Length(); got != want {
		t.Errorf("s.Seek(0, io.SeekEnd): got: %d, want: %d", got, want)
	}

	off := s.Length() / 2 / sampleSize * sampleSize
	pos, err = s.Seek(off, io.SeekStart)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pos, off; got != want {
		t.Errorf("s.Seek(%d, io.SeekStart): got: %d, want: %d", off, got, want)
	}

	const delta = sampleSize * 16
	pos, err = s.Seek(delta, io.SeekCurrent)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := pos, off+delta; got != want {
		t.Errorf("s.Seek(%d, io.SeekCurrent): got: %d, want: %d", int64(delta), got, want)
	}
}

func TestTooShort(t *testing.T) {
	bs := test_tooshort_ogg

	s, err := vorbis.DecodeWithSampleRate(audioContext.SampleRate(), bytes.NewReader(bs))
	if err != nil {
		t.Fatal(err)
	}

	if got, want := s.Length(), int64(79424); got != want {
		t.Errorf("s.Length(): got: %d, want: %d", got, want)
	}

	if got, want := s.SampleRate(), audioContext.SampleRate(); got != want {
		t.Errorf("s.SampleRate(): got: %d, want: %d", got, want)
	}
}

func TestTooShortF32(t *testing.T) {
	bs := test_tooshort_ogg

	s, err := vorbis.DecodeF32(bytes.NewReader(bs))
	if err != nil {
		t.Fatal(err)
	}

	if got, want := s.Length(), int64(158848); got != want {
		t.Errorf("s.Length(): got: %d, want: %d", got, want)
	}
}

type reader struct {
	r io.Reader
}

func (r *reader) Read(buf []byte) (int, error) {
	return r.r.Read(buf)
}

func TestNonSeeker(t *testing.T) {
	bs := test_tooshort_ogg

	s, err := vorbis.DecodeWithSampleRate(audioContext.SampleRate(), &reader{r: bytes.NewReader(bs)})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := s.Length(), int64(0); got != want {
		t.Errorf("s.Length(): got: %d, want: %d", got, want)
	}

	if got, want := s.SampleRate(), audioContext.SampleRate(); got != want {
		t.Errorf("s.SampleRate(): got: %d, want: %d", got, want)
	}

	buf, err := io.ReadAll(s)
	if err != nil {
		t.Errorf("io.ReadAll: %v", err)
	}
	if len(buf) == 0 {
		t.Errorf("len(buf): got: %d, want: > 0", len(buf))
	}
}

func TestNonSeekerF32(t *testing.T) {
	bs := test_tooshort_ogg

	s, err := vorbis.DecodeF32(&reader{r: bytes.NewReader(bs)})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := s.Length(), int64(0); got != want {
		t.Errorf("s.Length(): got: %d, want: %d", got, want)
	}

	buf, err := io.ReadAll(s)
	if err != nil {
		t.Errorf("io.ReadAll: %v", err)
	}
	if len(buf) == 0 {
		t.Errorf("len(buf): got: %d, want: > 0", len(buf))
	}
}

func TestMonoI16SeekEnd(t *testing.T) {
	bs := test_mono_ogg

	s, err := vorbis.DecodeWithoutResampling(bytes.NewReader(bs))
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.Seek(0, io.SeekEnd)
	if err != nil {
		t.Fatal(err)
	}
	if want := s.Length(); got != want {
		t.Errorf("Seek(0, io.SeekEnd): got %d, want %d (stream length)", got, want)
	}
}

func TestMonoF32Seek(t *testing.T) {
	bs := test_mono_ogg

	s, err := vorbis.DecodeF32(bytes.NewReader(bs))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("SeekEnd", func(t *testing.T) {
		got, err := s.Seek(0, io.SeekEnd)
		if err != nil {
			t.Fatal(err)
		}
		if want := s.Length(); got != want {
			t.Errorf("Seek(0, io.SeekEnd): got %d, want %d (stream length)", got, want)
		}
	})
	t.Run("SeekEndWithNegativeOffset", func(t *testing.T) {
		got, err := s.Seek(-8, io.SeekEnd)
		if err != nil {
			t.Fatal(err)
		}
		if want := s.Length() - 8; got != want {
			t.Errorf("Seek(-8, io.SeekEnd): got %d, want %d", got, want)
		}
	})
	t.Run("SeekStart", func(t *testing.T) {
		got, err := s.Seek(0, io.SeekStart)
		if err != nil {
			t.Fatal(err)
		}
		if want := int64(0); got != want {
			t.Errorf("Seek(0, io.SeekStart): got %d, want %d", got, want)
		}
		got, err = s.Seek(8, io.SeekStart)
		if err != nil {
			t.Fatal(err)
		}
		if want := int64(8); got != want {
			t.Errorf("Seek(8, io.SeekStart): got %d, want %d", got, want)
		}
	})
}

func TestSeekInvalidWhence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		decode func(src io.Reader) (*vorbis.Stream, error)
	}{
		{"I16", vorbis.DecodeWithoutResampling},
		{"F32", vorbis.DecodeF32},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := tc.decode(bytes.NewReader(test_mono_ogg))
			if err != nil {
				t.Fatal(err)
			}
			for _, whence := range []int{-1, 3, 100} {
				if _, err := s.Seek(0, whence); err == nil {
					t.Errorf("Seek(0, %d): got no error, want an error", whence)
				}
			}
		})
	}
}

func TestSeekNegativePosition(t *testing.T) {
	for _, file := range []struct {
		name string
		bs   []byte
	}{
		{
			name: "Mono",
			bs:   test_mono_ogg,
		},
		{
			name: "Stereo",
			bs:   test_stereo_ogg,
		},
	} {
		t.Run(file.name, func(t *testing.T) {
			for _, decode := range []struct {
				name string
				f    func(io.Reader) (*vorbis.Stream, error)
			}{
				{
					name: "I16",
					f: func(r io.Reader) (*vorbis.Stream, error) {
						return vorbis.DecodeWithoutResampling(r)
					},
				},
				{
					name: "F32",
					f: func(r io.Reader) (*vorbis.Stream, error) {
						return vorbis.DecodeF32(r)
					},
				},
				{
					name: "Resampling",
					f: func(r io.Reader) (*vorbis.Stream, error) {
						// The test files are 44100Hz, so this resamples the stream.
						return vorbis.DecodeWithSampleRate(48000, r)
					},
				},
			} {
				t.Run(decode.name, func(t *testing.T) {
					s, err := decode.f(bytes.NewReader(file.bs))
					if err != nil {
						t.Fatal(err)
					}

					if _, err := s.Seek(-100, io.SeekStart); err == nil {
						t.Error("Seek(-100, io.SeekStart): expected an error but got none")
					}
					if _, err := s.Seek(0, io.SeekStart); err != nil {
						t.Fatal(err)
					}
					if _, err := s.Seek(-1000, io.SeekCurrent); err == nil {
						t.Error("Seek(-1000, io.SeekCurrent): expected an error but got none")
					}
					// A negative result from io.SeekEnd must be rejected even from a non-zero position.
					if _, err := s.Seek(4096, io.SeekStart); err != nil {
						t.Fatal(err)
					}
					if _, err := s.Seek(-s.Length()-1024, io.SeekEnd); err == nil {
						t.Error("Seek(-Length()-1024, io.SeekEnd): expected an error but got none")
					}

					// The stream must not be broken by the failed seeks.
					pos, err := s.Seek(0, io.SeekStart)
					if err != nil {
						t.Fatalf("Seek(0, io.SeekStart) after failed seeks: %v", err)
					}
					if got, want := pos, int64(0); got != want {
						t.Errorf("Seek(0, io.SeekStart): got: %d, want: %d", got, want)
					}
					buf := make([]byte, 64)
					n, err := s.Read(buf)
					if err != nil {
						t.Fatalf("Read after Seek(0): %v", err)
					}
					if got, want := n, len(buf); got != want {
						t.Errorf("Read: got: %d, want: %d", got, want)
					}
				})
			}
		})
	}
}

func TestStereoI16SeekUnalignedPosition(t *testing.T) {
	bs := test_stereo_ogg

	s, err := vorbis.DecodeWithoutResampling(bytes.NewReader(bs))
	if err != nil {
		t.Fatal(err)
	}

	// A seek result must be the actual frame-aligned position in the stream.
	got, err := s.Seek(5, io.SeekStart)
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(4); got != want {
		t.Errorf("Seek(5, io.SeekStart): got: %d, want: %d", got, want)
	}

	buf := make([]byte, 8)
	n, err := s.Read(buf)
	if err != nil {
		t.Fatalf("Read after Seek(5, io.SeekStart): %v", err)
	}
	if got, want := n, len(buf); got != want {
		t.Errorf("Read: got: %d, want: %d", got, want)
	}
}

func TestStereoF32SeekUnalignedNegativeOffset(t *testing.T) {
	bs := test_stereo_ogg

	s, err := vorbis.DecodeF32(bytes.NewReader(bs))
	if err != nil {
		t.Fatal(err)
	}

	// A negative offset from io.SeekEnd must be aligned toward the start,
	// as well as the int16 stream does.
	got, err := s.Seek(-5, io.SeekEnd)
	if err != nil {
		t.Fatal(err)
	}
	const sampleSize = 2 * 4
	if want := (s.Length() - 5) / sampleSize * sampleSize; got != want {
		t.Errorf("Seek(-5, io.SeekEnd): got: %d, want: %d", got, want)
	}
}

func TestDecodeF32ShortBuffer(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{
			name: "mono",
			data: test_mono_ogg,
		},
		{
			name: "stereo",
			data: test_stereo_ogg,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, err := vorbis.DecodeF32(bytes.NewReader(c.data))
			if err != nil {
				t.Fatal(err)
			}

			if n, err := s.Read(nil); n != 0 || err != nil {
				t.Errorf("Read(nil): got (%d, %v), want (0, <nil>)", n, err)
			}
			for _, l := range []int{1, 2, 3, 4, 5, 6, 7} {
				if n, err := s.Read(make([]byte, l)); n != 0 || !errors.Is(err, io.ErrShortBuffer) {
					t.Errorf("Read(a buffer of %d bytes): got (%d, %v), want (0, %v)", l, n, err, io.ErrShortBuffer)
				}
			}
		})
	}
}

func TestDecodeI16ShortBuffer(t *testing.T) {
	for _, file := range []struct {
		name string
		bs   []byte
	}{
		{
			name: "Mono",
			bs:   test_mono_ogg,
		},
		{
			name: "Stereo",
			bs:   test_stereo_ogg,
		},
	} {
		t.Run(file.name, func(t *testing.T) {
			for _, decode := range []struct {
				name string
				f    func(io.Reader) (*vorbis.Stream, error)
			}{
				{
					name: "I16",
					f: func(r io.Reader) (*vorbis.Stream, error) {
						return vorbis.DecodeWithoutResampling(r)
					},
				},
				{
					name: "Resampling",
					f: func(r io.Reader) (*vorbis.Stream, error) {
						// The test files are 44100Hz, so this resamples the stream.
						return vorbis.DecodeWithSampleRate(48000, r)
					},
				},
			} {
				t.Run(decode.name, func(t *testing.T) {
					s, err := decode.f(bytes.NewReader(file.bs))
					if err != nil {
						t.Fatal(err)
					}

					if n, err := s.Read(nil); n != 0 || err != nil {
						t.Errorf("Read(nil): got (%d, %v), want (0, <nil>)", n, err)
					}
					for _, l := range []int{1, 2, 3} {
						if n, err := s.Read(make([]byte, l)); n != 0 || !errors.Is(err, io.ErrShortBuffer) {
							t.Errorf("Read(a buffer of %d bytes): got (%d, %v), want (0, %v)", l, n, err, io.ErrShortBuffer)
						}
					}

					// The rejected reads must not consume the stream.
					n, err := io.Copy(io.Discard, s)
					if err != nil {
						t.Fatal(err)
					}
					if want := s.Length(); n != want {
						t.Errorf("the stream delivered %d bytes, want %d", n, want)
					}
				})
			}
		})
	}
}

func TestSeekSmallNegativePosition(t *testing.T) {
	for _, file := range []struct {
		name string
		bs   []byte
	}{
		{
			name: "Mono",
			bs:   test_mono_ogg,
		},
		{
			name: "Stereo",
			bs:   test_stereo_ogg,
		},
	} {
		t.Run(file.name, func(t *testing.T) {
			for _, decode := range []struct {
				name string
				f    func(io.Reader) (*vorbis.Stream, error)
			}{
				{
					name: "I16",
					f: func(r io.Reader) (*vorbis.Stream, error) {
						return vorbis.DecodeWithoutResampling(r)
					},
				},
				{
					name: "F32",
					f: func(r io.Reader) (*vorbis.Stream, error) {
						return vorbis.DecodeF32(r)
					},
				},
				{
					name: "Resampling",
					f: func(r io.Reader) (*vorbis.Stream, error) {
						// The test files are 44100Hz, so this resamples the stream.
						return vorbis.DecodeWithSampleRate(48000, r)
					},
				},
			} {
				t.Run(decode.name, func(t *testing.T) {
					s, err := decode.f(bytes.NewReader(file.bs))
					if err != nil {
						t.Fatal(err)
					}

					// An offset in (-8, 0) is rounded toward the frame boundary before it
					// reaches the decoder, so the requested position must be resolved and
					// checked before the rounding, whichever whence it comes from.
					for _, offset := range []int64{-1, -2, -3, -4, -5, -6, -7, -8} {
						if _, err := s.Seek(offset, io.SeekStart); err == nil {
							t.Errorf("Seek(%d, io.SeekStart): got no error, want an error", offset)
						}
						if _, err := s.Seek(offset, io.SeekCurrent); err == nil {
							t.Errorf("Seek(%d, io.SeekCurrent) at 0: got no error, want an error", offset)
						}
						if _, err := s.Seek(-s.Length()+offset, io.SeekEnd); err == nil {
							t.Errorf("Seek(-Length()%+d, io.SeekEnd): got no error, want an error", offset)
						}
					}

					// The stream must not be broken by the rejected seeks.
					buf := make([]byte, 64)
					if _, err := io.ReadFull(s, buf); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}
}

var errSourceRead = errors.New("vorbis_test: source read failed")

// failOnceReadSeeker returns the bytes before failAt together with errSourceRead the first time a
// Read reaches failAt. A negative failAt disables the failure.
type failOnceReadSeeker struct {
	src    *bytes.Reader
	failAt int64
}

func (f *failOnceReadSeeker) Read(buf []byte) (int, error) {
	pos := f.src.Size() - int64(f.src.Len())
	if f.failAt <= pos || f.failAt > pos+int64(len(buf)) {
		return f.src.Read(buf)
	}
	n, err := f.src.Read(buf[:f.failAt-pos])
	f.failAt = -1
	if err != nil {
		return n, err
	}
	return n, errSourceRead
}

func (f *failOnceReadSeeker) Seek(offset int64, whence int) (int64, error) {
	return f.src.Seek(offset, whence)
}

func TestDecodeSourceErrorWithData(t *testing.T) {
	cases := []struct {
		name   string
		data   []byte
		decode func(src io.Reader) (*vorbis.Stream, error)
	}{
		{
			name:   "DecodeF32,mono",
			data:   test_mono_ogg,
			decode: vorbis.DecodeF32,
		},
		{
			name:   "DecodeF32,stereo",
			data:   test_stereo_ogg,
			decode: vorbis.DecodeF32,
		},
		{
			name:   "DecodeWithoutResampling,mono",
			data:   test_mono_ogg,
			decode: vorbis.DecodeWithoutResampling,
		},
		{
			name:   "DecodeWithoutResampling,stereo",
			data:   test_stereo_ogg,
			decode: vorbis.DecodeWithoutResampling,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, err := c.decode(bytes.NewReader(c.data))
			if err != nil {
				t.Fatal(err)
			}
			want, err := io.ReadAll(s)
			if err != nil {
				t.Fatal(err)
			}

			src := &failOnceReadSeeker{
				src:    bytes.NewReader(c.data),
				failAt: -1,
			}
			s, err = c.decode(src)
			if err != nil {
				t.Fatal(err)
			}
			src.failAt = int64(len(c.data) / 2)

			buf := make([]byte, len(want))
			var total int
			var readErr error
			for total < len(buf) {
				var n int
				n, readErr = s.Read(buf[total:])
				total += n
				if readErr != nil {
					break
				}
			}
			if !errors.Is(readErr, errSourceRead) {
				t.Errorf("Read: got error %v, want %v", readErr, errSourceRead)
			}
			if total <= 0 {
				t.Errorf("Read: got %d bytes, want a positive count delivered before the error", total)
			}
			if !bytes.Equal(buf[:total], want[:total]) {
				t.Errorf("Read: the %d bytes delivered before the error differ from a stream without the error", total)
			}

			pos, err := s.Seek(0, io.SeekCurrent)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := pos, int64(total); got != want {
				t.Errorf("Seek(0, io.SeekCurrent): got %d, want %d", got, want)
			}
		})
	}
}

func TestShortBufferEOFAndRecovery(t *testing.T) {
	for _, src := range [][]byte{test_mono_ogg, test_stereo_ogg} {
		for _, decode := range []struct {
			name string
			f    func(io.Reader) (*vorbis.Stream, error)
		}{
			{
				name: "Float32",
				f:    vorbis.DecodeF32,
			},
			{
				name: "Int16",
				f:    vorbis.DecodeWithoutResampling,
			},
		} {
			t.Run(decode.name, func(t *testing.T) {
				s, err := decode.f(bytes.NewReader(src))
				if err != nil {
					t.Fatal(err)
				}
				want := make([]byte, 64)
				if _, err := io.ReadFull(s, want); err != nil {
					t.Fatal(err)
				}
				for _, size := range []int{1, 2, 3} {
					if _, err := s.Seek(0, io.SeekEnd); err != nil {
						t.Fatal(err)
					}
					if n, err := s.Read(make([]byte, size)); n != 0 || !errors.Is(err, io.EOF) {
						t.Errorf("short Read at EOF = (%d, %v)", n, err)
					}
					if _, err := s.Seek(0, io.SeekStart); err != nil {
						t.Fatal(err)
					}
					for range 2 {
						if n, err := s.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.ErrShortBuffer) {
							t.Errorf("short Read with data = (%d, %v)", n, err)
						}
					}
					got := make([]byte, len(want))
					if _, err := io.ReadFull(s, got); err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(got, want) {
						t.Error("audio changed after short reads")
					}
				}
			})
		}
	}
}

func TestSeekOverflow(t *testing.T) {
	for idx, src := range [][]byte{test_mono_ogg, test_stereo_ogg} {
		for _, decode := range []struct {
			name string
			f    func(io.Reader) (*vorbis.Stream, error)
		}{
			{
				name: "Int16",
				f:    vorbis.DecodeWithoutResampling,
			},
			{
				name: "Float32",
				f:    vorbis.DecodeF32,
			},
			{
				name: "Resampled",
				f:    func(src io.Reader) (*vorbis.Stream, error) { return vorbis.DecodeWithSampleRate(32000, src) },
			},
		} {
			t.Run(fmt.Sprintf("%s/source=%d", decode.name, idx), func(t *testing.T) {
				s, err := decode.f(bytes.NewReader(src))
				if err != nil {
					t.Fatal(err)
				}
				checkSeekOverflow(t, s)
			})
		}
	}
}

func checkSeekOverflow(t *testing.T, r io.ReadSeeker) {
	t.Helper()
	want := make([]byte, 128)
	if _, err := io.ReadFull(r, want); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Seek(64, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	for _, whence := range []int{io.SeekCurrent, io.SeekEnd} {
		if _, err := r.Seek(math.MaxInt64, whence); err == nil {
			t.Errorf("Seek(MaxInt64, %d) succeeded", whence)
		}
		if pos, err := r.Seek(0, io.SeekCurrent); err != nil || pos != 64 {
			t.Errorf("position after rejected seek = (%d, %v), want 64", pos, err)
		}
	}
	got := make([]byte, 64)
	if _, err := io.ReadFull(r, got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want[64:]) {
		t.Error("audio changed after rejected seeks")
	}
}

func TestSeekEOF(t *testing.T) {
	for idx, src := range [][]byte{test_mono_ogg, test_stereo_ogg} {
		for _, decode := range []struct {
			name string
			f    func(io.Reader) (*vorbis.Stream, error)
		}{
			{
				name: "Int16",
				f:    vorbis.DecodeWithoutResampling,
			},
			{
				name: "Float32",
				f:    vorbis.DecodeF32,
			},
			{
				name: "Resampled",
				f:    func(src io.Reader) (*vorbis.Stream, error) { return vorbis.DecodeWithSampleRate(32000, src) },
			},
		} {
			t.Run(fmt.Sprintf("%s/source=%d", decode.name, idx), func(t *testing.T) {
				s, err := decode.f(bytes.NewReader(src))
				if err != nil {
					t.Fatal(err)
				}
				checkEOFSeeks(t, s)
			})
		}
	}
}

func checkEOFSeeks(t *testing.T, s interface {
	io.ReadSeeker
	Length() int64
}) {
	t.Helper()
	want := make([]byte, 64)
	if _, err := io.ReadFull(s, want); err != nil {
		t.Fatal(err)
	}
	for _, target := range []int64{s.Length(), s.Length() + 32, 1 << 40, math.MaxInt64/8*8 - 1024} {
		for _, whence := range []int{io.SeekStart, io.SeekCurrent, io.SeekEnd} {
			if _, err := s.Seek(0, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			offset := target
			if whence == io.SeekEnd {
				offset -= s.Length()
			}
			pos, err := s.Seek(offset, whence)
			if err != nil {
				t.Fatalf("Seek(%d, %d): %v", offset, whence, err)
			}
			if pos != target {
				t.Errorf("Seek(%d, %d) = %d, want %d", offset, whence, pos, target)
			}
			buf := make([]byte, 64)
			for _, size := range []int{1, 3, len(buf), len(buf)} {
				if n, err := s.Read(buf[:size]); n != 0 || !errors.Is(err, io.EOF) {
					t.Errorf("Read at %d = (%d, %v), want (0, EOF)", target, n, err)
				}
			}
			if pos, err := s.Seek(target+1, io.SeekStart); err != nil || pos != target {
				t.Errorf("unaligned seek beyond EOF = (%d, %v), want %d", pos, err, target)
			}
			if pos, err := s.Seek(0, io.SeekCurrent); err != nil || pos != target {
				t.Errorf("current = (%d, %v), want %d", pos, err, target)
			}
			if pos, err := s.Seek(8, io.SeekCurrent); err != nil || pos != target+8 {
				t.Errorf("advance = (%d, %v), want %d", pos, err, target+8)
			}
			if pos, err := s.Seek(-target-8, io.SeekCurrent); err != nil || pos != 0 {
				t.Fatalf("seek back = (%d, %v)", pos, err)
			}
			if _, err := io.ReadFull(s, buf); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(buf, want) {
				t.Error("reading after seeking back returned different bytes")
			}
		}
	}
}

func TestDecodeWithSampleRateInvalidSampleRate(t *testing.T) {
	for _, sampleRate := range []int{0, -1} {
		if _, err := vorbis.DecodeWithSampleRate(sampleRate, bytes.NewReader(test_stereo_ogg)); err == nil {
			t.Errorf("vorbis.DecodeWithSampleRate(%d): got no error, want an error", sampleRate)
		}
	}
}

func TestSeekRounding(t *testing.T) {
	for _, file := range []struct {
		name string
		bs   []byte
	}{
		{
			name: "Mono",
			bs:   test_mono_ogg,
		},
		{
			name: "Stereo",
			bs:   test_stereo_ogg,
		},
	} {
		for _, decode := range []struct {
			name           string
			f              func(io.Reader) (*vorbis.Stream, error)
			bytesPerSample int64
		}{
			{
				name:           "I16",
				f:              vorbis.DecodeWithoutResampling,
				bytesPerSample: 4,
			},
			{
				name:           "F32",
				f:              vorbis.DecodeF32,
				bytesPerSample: 8,
			},
			{
				name: "Resampled",
				f: func(r io.Reader) (*vorbis.Stream, error) {
					return vorbis.DecodeWithSampleRate(32000, r)
				},
				bytesPerSample: 4,
			},
		} {
			t.Run(file.name+"/"+decode.name, func(t *testing.T) {
				s, err := decode.f(bytes.NewReader(file.bs))
				if err != nil {
					t.Fatal(err)
				}
				size := decode.bytesPerSample
				base := s.Length() / 2 / size * size
				want := make([]byte, 4*size)
				if _, err := s.Seek(base, io.SeekStart); err != nil {
					t.Fatal(err)
				}
				if _, err := io.ReadFull(s, want); err != nil {
					t.Fatal(err)
				}

				for r := int64(1); r < size; r++ {
					for _, tc := range []struct {
						name   string
						from   int64
						offset int64
						whence int
					}{
						{
							name:   "SeekStart",
							from:   0,
							offset: base + r,
							whence: io.SeekStart,
						},
						{
							name:   "SeekCurrent",
							from:   0,
							offset: base + r,
							whence: io.SeekCurrent,
						},
						{
							name:   "SeekCurrentBackward",
							from:   base + size,
							offset: r - size,
							whence: io.SeekCurrent,
						},
						{
							name:   "SeekEnd",
							from:   0,
							offset: base + r - s.Length(),
							whence: io.SeekEnd,
						},
					} {
						if _, err := s.Seek(tc.from, io.SeekStart); err != nil {
							t.Fatal(err)
						}
						pos, err := s.Seek(tc.offset, tc.whence)
						if err != nil {
							t.Fatal(err)
						}
						if got, want := pos, base; got != want {
							t.Errorf("%s to %d: got %d, want %d", tc.name, base+r, got, want)
						}
						got := make([]byte, len(want))
						if _, err := io.ReadFull(s, got); err != nil {
							t.Fatal(err)
						}
						if !bytes.Equal(got, want) {
							t.Errorf("%s to %d: the data read differs from the data at %d", tc.name, base+r, base)
						}
					}

					pos, err := s.Seek(s.Length()+r, io.SeekStart)
					if err != nil {
						t.Fatal(err)
					}
					if got, want := pos, s.Length(); got != want {
						t.Errorf("Seek(Length()+%d, io.SeekStart): got %d, want %d", r, got, want)
					}
				}
			})
		}
	}
}

func TestReadAfterSeek(t *testing.T) {
	for _, file := range []struct {
		name string
		bs   []byte
	}{
		{
			name: "Mono",
			bs:   test_mono_ogg,
		},
		{
			name: "Stereo",
			bs:   test_stereo_ogg,
		},
	} {
		for _, decode := range []struct {
			name           string
			f              func(io.Reader) (*vorbis.Stream, error)
			bytesPerSample int64
		}{
			{
				name:           "I16",
				f:              vorbis.DecodeWithoutResampling,
				bytesPerSample: 4,
			},
			{
				name:           "F32",
				f:              vorbis.DecodeF32,
				bytesPerSample: 8,
			},
		} {
			t.Run(file.name+"/"+decode.name, func(t *testing.T) {
				s, err := decode.f(bytes.NewReader(file.bs))
				if err != nil {
					t.Fatal(err)
				}
				want, err := io.ReadAll(s)
				if err != nil {
					t.Fatal(err)
				}
				size := decode.bytesPerSample
				for pos := int64(0); pos < int64(len(want)); pos += 10000 * size {
					if _, err := s.Seek(pos, io.SeekStart); err != nil {
						t.Fatal(err)
					}
					got := make([]byte, min(1024*size, int64(len(want))-pos))
					if _, err := io.ReadFull(s, got); err != nil {
						t.Fatal(err)
					}
					if !bytes.Equal(got, want[pos:pos+int64(len(got))]) {
						t.Errorf("Read after Seek(%d, io.SeekStart): the data differs from a continuous read at the same position", pos)
					}
				}
			})
		}
	}
}

// seekCountingReader is an io.ReadSeeker that counts its seeks.
type seekCountingReader struct {
	r     io.ReadSeeker
	seeks int
}

func (s *seekCountingReader) Read(buf []byte) (int, error) {
	return s.r.Read(buf)
}

func (s *seekCountingReader) Seek(offset int64, whence int) (int64, error) {
	s.seeks++
	return s.r.Seek(offset, whence)
}

func TestSeekCurrentDoesNotSeekSource(t *testing.T) {
	for _, file := range []struct {
		name string
		bs   []byte
	}{
		{
			name: "Mono",
			bs:   test_mono_ogg,
		},
		{
			name: "Stereo",
			bs:   test_stereo_ogg,
		},
	} {
		for _, decode := range []struct {
			name           string
			f              func(io.Reader) (*vorbis.Stream, error)
			bytesPerSample int64
		}{
			{
				name:           "I16",
				f:              vorbis.DecodeWithoutResampling,
				bytesPerSample: 4,
			},
			{
				name:           "F32",
				f:              vorbis.DecodeF32,
				bytesPerSample: 8,
			},
		} {
			t.Run(file.name+"/"+decode.name, func(t *testing.T) {
				ref, err := decode.f(bytes.NewReader(file.bs))
				if err != nil {
					t.Fatal(err)
				}
				want, err := io.ReadAll(ref)
				if err != nil {
					t.Fatal(err)
				}

				r := &seekCountingReader{
					r: bytes.NewReader(file.bs),
				}
				s, err := decode.f(r)
				if err != nil {
					t.Fatal(err)
				}
				got := make([]byte, 1024*decode.bytesPerSample)
				if _, err := io.ReadFull(s, got); err != nil {
					t.Fatal(err)
				}
				if _, err := s.Read(make([]byte, 1)); !errors.Is(err, io.ErrShortBuffer) {
					t.Fatalf("Read(a buffer of 1 byte): got %v, want %v", err, io.ErrShortBuffer)
				}

				seeks := r.seeks
				pos, err := s.Seek(0, io.SeekCurrent)
				if err != nil {
					t.Fatal(err)
				}
				if pos != int64(len(got)) {
					t.Errorf("Seek(0, io.SeekCurrent): got %d, want %d", pos, len(got))
				}
				if r.seeks != seeks {
					t.Errorf("Seek(0, io.SeekCurrent) sought the source %d times, want 0", r.seeks-seeks)
				}
				rest, err := io.ReadAll(s)
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, rest...)
				if !bytes.Equal(got, want) {
					t.Error("reading after Seek(0, io.SeekCurrent): the data differs from reading without the query")
				}

				seeks = r.seeks
				pos, err = s.Seek(0, io.SeekCurrent)
				if err != nil {
					t.Fatal(err)
				}
				if pos != int64(len(want)) {
					t.Errorf("Seek(0, io.SeekCurrent) at the end: got %d, want %d", pos, len(want))
				}
				if n, err := s.Read(make([]byte, 64)); n != 0 || !errors.Is(err, io.EOF) {
					t.Errorf("Read after Seek(0, io.SeekCurrent) at the end: got (%d, %v), want (0, %v)", n, err, io.EOF)
				}
				if r.seeks != seeks {
					t.Errorf("Seek(0, io.SeekCurrent) at the end sought the source %d times, want 0", r.seeks-seeks)
				}
			})
		}
	}
}

// clearGranulePositions returns a copy of bs with every complete Ogg page's granule
// position set to -1 (and its page CRC updated), so a seekable decoder reports an unknown length.
func clearGranulePositions(bs []byte) []byte {
	out := append([]byte(nil), bs...)
	for off := 0; off+27 <= len(out); {
		if string(out[off:off+4]) != "OggS" {
			break
		}
		numSegs := int(out[off+26])
		if off+27+numSegs > len(out) {
			break
		}
		var bodyLen int
		for _, l := range out[off+27 : off+27+numSegs] {
			bodyLen += int(l)
		}
		pageLen := 27 + numSegs + bodyLen
		if off+pageLen > len(out) {
			break
		}
		page := out[off : off+pageLen]
		binary.LittleEndian.PutUint64(page[6:14], ^uint64(0))
		binary.LittleEndian.PutUint32(page[22:26], 0)
		binary.LittleEndian.PutUint32(page[22:26], oggCRC32(page))
		off += pageLen
	}
	return out
}

// truncateLastPage returns a stream whose last Ogg page is cut in its header and whose
// remaining pages have unknown granule positions, so the decoder reports an unknown length
// and encounters io.ErrUnexpectedEOF at the end.
func truncateLastPage(bs []byte) []byte {
	i := bytes.LastIndex(bs, []byte("OggS"))
	if i < 0 {
		panic("vorbis_test: no Ogg page is found")
	}
	return clearGranulePositions(bs[:i+3])
}

func TestSeekEndWithUnknownLength(t *testing.T) {
	for idx, src := range [][]byte{test_mono_ogg, test_stereo_ogg} {
		src := truncateLastPage(src)
		for _, decode := range []struct {
			name string
			f    func(io.Reader) (*vorbis.Stream, error)
		}{
			{
				name: "Int16",
				f:    vorbis.DecodeWithoutResampling,
			},
			{
				name: "Float32",
				f:    vorbis.DecodeF32,
			},
			{
				name: "Resampled",
				f:    func(src io.Reader) (*vorbis.Stream, error) { return vorbis.DecodeWithSampleRate(32000, src) },
			},
		} {
			t.Run(fmt.Sprintf("%s/source=%d", decode.name, idx), func(t *testing.T) {
				s, err := decode.f(bytes.NewReader(src))
				if err != nil {
					t.Fatal(err)
				}
				if got, want := s.Length(), int64(0); got != want {
					t.Fatalf("Length: got %d, want %d", got, want)
				}

				if _, err := s.Seek(64, io.SeekStart); err != nil {
					t.Fatal(err)
				}

				// The unknown length must not be mistaken for the length of an empty stream,
				// which would make a seek from the end land on the start and succeed.
				for _, offset := range []int64{0, -8} {
					if _, err := s.Seek(offset, io.SeekEnd); !errors.Is(err, errors.ErrUnsupported) {
						t.Errorf("Seek(%d, io.SeekEnd): got error %v, want an error matching errors.ErrUnsupported", offset, err)
					}
					if pos, err := s.Seek(0, io.SeekCurrent); err != nil || pos != 64 {
						t.Errorf("position after the rejected seek = (%d, %v), want 64", pos, err)
					}
				}
			})
		}
	}
}

func TestReadWithUnknownLength(t *testing.T) {
	for idx, src := range [][]byte{test_mono_ogg, test_stereo_ogg} {
		src := truncateLastPage(src)
		for _, decode := range []struct {
			name string
			f    func(io.Reader) (*vorbis.Stream, error)
		}{
			{
				name: "Int16",
				f:    vorbis.DecodeWithoutResampling,
			},
			{
				name: "Float32",
				f:    vorbis.DecodeF32,
			},
			{
				name: "Resampled",
				f:    func(src io.Reader) (*vorbis.Stream, error) { return vorbis.DecodeWithSampleRate(32000, src) },
			},
		} {
			t.Run(fmt.Sprintf("%s/source=%d", decode.name, idx), func(t *testing.T) {
				sequential, err := decode.f(bytes.NewBuffer(src))
				if err != nil {
					t.Fatal(err)
				}
				want, err := io.ReadAll(sequential)
				if len(want) == 0 || !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("sequential read: got (%d bytes, %v), want decoded data and io.ErrUnexpectedEOF", len(want), err)
				}
				s, err := decode.f(bytes.NewReader(src))
				if err != nil {
					t.Fatal(err)
				}
				got, err := io.ReadAll(s)
				if !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Errorf("ReadAll: got %v, want io.ErrUnexpectedEOF", err)
				}
				if !bytes.Equal(got, want) {
					t.Errorf("decoded data differs: got %d bytes, want %d bytes", len(got), len(want))
				}
			})
		}
	}
}

func TestResampledNonSeeker(t *testing.T) {
	data := test_mono_ogg
	decode := func() *vorbis.Stream {
		t.Helper()
		s, err := vorbis.DecodeWithSampleRate(48000, bytes.NewBuffer(data))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	control := decode()
	want, err := io.ReadAll(control)
	if err != nil {
		t.Fatal(err)
	}
	s := decode()
	prefix := make([]byte, 4)
	if _, err := io.ReadFull(s, prefix); err != nil {
		t.Fatal(err)
	}
	for _, whence := range []int{io.SeekStart, io.SeekCurrent, io.SeekEnd} {
		if _, err := s.Seek(0, whence); !errors.Is(err, errors.ErrUnsupported) {
			t.Errorf("Seek(0, %d): got %v, want errors.ErrUnsupported", whence, err)
		}
	}
	rest, err := io.ReadAll(s)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(prefix, rest...), want) {
		t.Error("failed seeks changed the decoded stream")
	}
}

func oggCRC32(data []byte) uint32 {
	var crc uint32
	for _, b := range data {
		crc ^= uint32(b) << 24
		for range 8 {
			if crc&0x80000000 != 0 {
				crc = (crc << 1) ^ 0x04c11db7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

func buildOggPage(headerType byte, granule uint64, serial, seq uint32, payload []byte) []byte {
	page := make([]byte, 27+1+len(payload))
	copy(page[0:4], "OggS")
	page[4] = 0
	page[5] = headerType
	binary.LittleEndian.PutUint64(page[6:14], granule)
	binary.LittleEndian.PutUint32(page[14:18], serial)
	binary.LittleEndian.PutUint32(page[18:22], seq)
	page[26] = 1
	page[27] = byte(len(payload))
	copy(page[28:], payload)
	binary.LittleEndian.PutUint32(page[22:26], oggCRC32(page))
	return page
}

func minimalOggOpus() []byte {
	opusHead := make([]byte, 19)
	copy(opusHead[0:8], "OpusHead")
	opusHead[8] = 1 // version
	opusHead[9] = 2 // channels
	binary.LittleEndian.PutUint16(opusHead[10:12], 312)
	binary.LittleEndian.PutUint32(opusHead[12:16], 48000)

	opusTags := make([]byte, 16)
	copy(opusTags[0:8], "OpusTags")

	var buf []byte
	buf = append(buf, buildOggPage(0x02, 0, 1, 0, opusHead)...)
	buf = append(buf, buildOggPage(0x04, 0, 1, 1, opusTags)...)
	return buf
}

func TestRejectOggOpus(t *testing.T) {
	opusData := minimalOggOpus()
	for _, tc := range []struct {
		name   string
		decode func(io.Reader) (*vorbis.Stream, error)
	}{
		{
			name:   "DecodeF32",
			decode: vorbis.DecodeF32,
		},
		{
			name:   "DecodeWithoutResampling",
			decode: vorbis.DecodeWithoutResampling,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.decode(bytes.NewReader(opusData)); err == nil {
				t.Errorf("%s(Ogg/Opus): got nil error, want non-nil error", tc.name)
			}
		})
	}
}
