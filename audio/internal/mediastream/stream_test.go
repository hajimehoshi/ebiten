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

package mediastream_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"testing"
	"time"

	"github.com/ebitengine/media"

	"github.com/hajimehoshi/ebiten/v2/audio/internal/mediastream"
)

type mockDecoder struct {
	streams   []media.StreamInfo
	frames    []media.Frame
	index     int
	nextErr   error
	seekErr   error
	seekCalls int
	lastSeek  time.Duration
	onSeek    func(ts time.Duration) error
}

func (m *mockDecoder) Streams() []media.StreamInfo {
	return m.streams
}

func (m *mockDecoder) NextFrame() (media.Frame, error) {
	if m.nextErr != nil {
		return media.Frame{}, m.nextErr
	}
	if m.index >= len(m.frames) {
		return media.Frame{}, io.EOF
	}
	f := m.frames[m.index]
	m.index++
	return f, nil
}

func (m *mockDecoder) Seek(ts time.Duration) error {
	m.seekCalls++
	m.lastSeek = ts
	if m.onSeek != nil {
		return m.onSeek(ts)
	}
	if m.seekErr != nil {
		return m.seekErr
	}
	m.index = 0
	return nil
}

func TestNewValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		dec     media.Decoder
		wantErr bool
	}{
		{
			name:    "NilDecoder",
			dec:     nil,
			wantErr: true,
		},
		{
			name: "NoAudioStream",
			dec: &mockDecoder{
				streams: []media.StreamInfo{
					{
						Index: 0,
						Type:  media.MediaTypeVideo,
					},
				},
			},
			wantErr: true,
		},
		{
			name: "ZeroSampleRate",
			dec: &mockDecoder{
				streams: []media.StreamInfo{
					{
						Index:      0,
						Type:       media.MediaTypeAudio,
						SampleRate: 0,
						Channels:   2,
					},
				},
			},
			wantErr: true,
		},
		{
			name: "ZeroChannels",
			dec: &mockDecoder{
				streams: []media.StreamInfo{
					{
						Index:      0,
						Type:       media.MediaTypeAudio,
						SampleRate: 44100,
						Channels:   0,
					},
				},
			},
			wantErr: true,
		},
		{
			name: "ThreeChannels",
			dec: &mockDecoder{
				streams: []media.StreamInfo{
					{
						Index:      0,
						Type:       media.MediaTypeAudio,
						SampleRate: 44100,
						Channels:   3,
					},
				},
			},
			wantErr: true,
		},
		{
			name: "LengthOverflow",
			dec: &mockDecoder{
				streams: []media.StreamInfo{
					{
						Index:      0,
						Type:       media.MediaTypeAudio,
						SampleRate: 44100,
						Channels:   2,
						Samples:    math.MaxInt64 / 2,
					},
				},
			},
			wantErr: true,
		},
		{
			name: "NegativeSamplesUnknownLength",
			dec: &mockDecoder{
				streams: []media.StreamInfo{
					{
						Index:      0,
						Type:       media.MediaTypeAudio,
						SampleRate: 44100,
						Channels:   2,
						Samples:    -1,
						Duration:   -1,
					},
				},
			},
			wantErr: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := mediastream.NewI16(tc.dec, true)
			if (err != nil) != tc.wantErr {
				t.Errorf("NewI16: err = %v, wantErr = %t", err, tc.wantErr)
			}
			if !tc.wantErr && s.Length() != -1 {
				t.Errorf("NewI16 Length() = %d, want -1", s.Length())
			}
			sf, err := mediastream.NewF32(tc.dec, true)
			if (err != nil) != tc.wantErr {
				t.Errorf("NewF32: err = %v, wantErr = %t", err, tc.wantErr)
			}
			if !tc.wantErr && sf.Length() != -1 {
				t.Errorf("NewF32 Length() = %d, want -1", sf.Length())
			}
		})
	}
}

func TestReadF32AndI16Stereo(t *testing.T) {
	int16Samples := []int16{-32768, -1, 0, 1, 12345, 32767}
	floatSamples := make([]float32, len(int16Samples))
	for i, v := range int16Samples {
		floatSamples[i] = float32(v) / 32768.0
	}

	newDec := func() *mockDecoder {
		return &mockDecoder{
			streams: []media.StreamInfo{
				{
					Index:      0,
					Type:       media.MediaTypeAudio,
					SampleRate: 48000,
					Channels:   2,
					Samples:    int64(len(floatSamples) / 2),
				},
			},
			frames: []media.Frame{
				{
					StreamIndex: 0,
					Type:        media.MediaTypeAudio,
					Samples:     floatSamples,
					SampleRate:  48000,
					Channels:    2,
				},
			},
		}
	}

	t.Run("Int16ExactRoundTrip", func(t *testing.T) {
		s, err := mediastream.NewI16(newDec(), true)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := s.SampleRate(), 48000; got != want {
			t.Errorf("SampleRate() = %d, want %d", got, want)
		}
		if got, want := s.Length(), int64(len(int16Samples)*2); got != want {
			t.Errorf("Length() = %d, want %d", got, want)
		}
		got, err := io.ReadAll(s)
		if err != nil {
			t.Fatal(err)
		}
		var want []byte
		for _, v := range int16Samples {
			want = binary.LittleEndian.AppendUint16(want, uint16(v))
		}
		if !bytes.Equal(got, want) {
			t.Errorf("ReadAll = %x, want %x", got, want)
		}
	})

	t.Run("Int16Clamping", func(t *testing.T) {
		dec := &mockDecoder{
			streams: []media.StreamInfo{
				{
					Index:      0,
					Type:       media.MediaTypeAudio,
					SampleRate: 48000,
					Channels:   2,
					Samples:    2,
				},
			},
			frames: []media.Frame{
				{
					StreamIndex: 0,
					Type:        media.MediaTypeAudio,
					Samples:     []float32{-2.0, 1.0, 1.5, float32(math.NaN())},
					SampleRate:  48000,
					Channels:    2,
				},
			},
		}
		s, err := mediastream.NewI16(dec, false)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(s)
		if err != nil {
			t.Fatal(err)
		}
		wantVals := []int16{-32768, 32767, 32767, 0}
		var want []byte
		for _, v := range wantVals {
			want = binary.LittleEndian.AppendUint16(want, uint16(v))
		}
		if !bytes.Equal(got, want) {
			t.Errorf("ReadAll = %x, want %x", got, want)
		}
	})

	t.Run("F32", func(t *testing.T) {
		s, err := mediastream.NewF32(newDec(), true)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := s.Length(), int64(len(floatSamples)*4); got != want {
			t.Errorf("Length() = %d, want %d", got, want)
		}
		got, err := io.ReadAll(s)
		if err != nil {
			t.Fatal(err)
		}
		var want []byte
		for _, v := range floatSamples {
			want = binary.LittleEndian.AppendUint32(want, math.Float32bits(v))
		}
		if !bytes.Equal(got, want) {
			t.Errorf("ReadAll = %x, want %x", got, want)
		}
	})
}

func TestReadMonoDuplication(t *testing.T) {
	mono := []float32{-0.5, 0.25}
	newDec := func() *mockDecoder {
		return &mockDecoder{
			streams: []media.StreamInfo{
				{
					Index:      0,
					Type:       media.MediaTypeAudio,
					SampleRate: 44100,
					Channels:   1,
					Samples:    int64(len(mono)),
				},
			},
			frames: []media.Frame{
				{
					StreamIndex: 0,
					Type:        media.MediaTypeAudio,
					Samples:     mono,
					SampleRate:  44100,
					Channels:    1,
				},
			},
		}
	}

	t.Run("F32", func(t *testing.T) {
		s, err := mediastream.NewF32(newDec(), false)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(s)
		if err != nil {
			t.Fatal(err)
		}
		var want []byte
		for _, v := range mono {
			want = binary.LittleEndian.AppendUint32(want, math.Float32bits(v))
			want = binary.LittleEndian.AppendUint32(want, math.Float32bits(v))
		}
		if !bytes.Equal(got, want) {
			t.Errorf("F32 mono = %x, want %x", got, want)
		}
	})

	t.Run("I16", func(t *testing.T) {
		s, err := mediastream.NewI16(newDec(), false)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(s)
		if err != nil {
			t.Fatal(err)
		}
		wantVals := []int16{-16384, -16384, 8192, 8192}
		var want []byte
		for _, v := range wantVals {
			want = binary.LittleEndian.AppendUint16(want, uint16(v))
		}
		if !bytes.Equal(got, want) {
			t.Errorf("I16 mono = %x, want %x", got, want)
		}
	})
}

func TestReadSkipsNonMatchingFramesAndRejectsParameterChanges(t *testing.T) {
	t.Run("SkipNonAudioAndOtherStreams", func(t *testing.T) {
		dec := &mockDecoder{
			streams: []media.StreamInfo{
				{
					Index: 0,
					Type:  media.MediaTypeVideo,
				},
				{
					Index:      1,
					Type:       media.MediaTypeAudio,
					SampleRate: 44100,
					Channels:   2,
					Samples:    1,
				},
			},
			frames: []media.Frame{
				{
					StreamIndex: 0,
					Type:        media.MediaTypeVideo,
				},
				{
					StreamIndex: 2,
					Type:        media.MediaTypeAudio,
					Samples:     []float32{0.5, 0.5},
					SampleRate:  44100,
					Channels:    2,
				},
				{
					StreamIndex: 1,
					Type:        media.MediaTypeAudio,
					Samples:     nil,
					SampleRate:  44100,
					Channels:    2,
				},
				{
					StreamIndex: 1,
					Type:        media.MediaTypeAudio,
					Samples:     []float32{0.25, -0.25},
					SampleRate:  44100,
					Channels:    2,
				},
			},
		}
		s, err := mediastream.NewF32(dec, false)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(s)
		if err != nil {
			t.Fatal(err)
		}
		var want []byte
		want = binary.LittleEndian.AppendUint32(want, math.Float32bits(0.25))
		want = binary.LittleEndian.AppendUint32(want, math.Float32bits(-0.25))
		if !bytes.Equal(got, want) {
			t.Errorf("ReadAll = %x, want %x", got, want)
		}
	})

	for _, tc := range []struct {
		name  string
		frame media.Frame
	}{
		{
			name: "SampleRateChanged",
			frame: media.Frame{
				StreamIndex: 0,
				Type:        media.MediaTypeAudio,
				Samples:     []float32{0, 0},
				SampleRate:  48000,
				Channels:    2,
			},
		},
		{
			name: "ChannelsChanged",
			frame: media.Frame{
				StreamIndex: 0,
				Type:        media.MediaTypeAudio,
				Samples:     []float32{0},
				SampleRate:  44100,
				Channels:    1,
			},
		},
		{
			name: "MalformedSampleCount",
			frame: media.Frame{
				StreamIndex: 0,
				Type:        media.MediaTypeAudio,
				Samples:     []float32{0, 0, 0},
				SampleRate:  44100,
				Channels:    2,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dec := &mockDecoder{
				streams: []media.StreamInfo{
					{
						Index:      0,
						Type:       media.MediaTypeAudio,
						SampleRate: 44100,
						Channels:   2,
					},
				},
				frames: []media.Frame{tc.frame},
			}
			s, err := mediastream.NewI16(dec, false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Read(make([]byte, 16)); err == nil {
				t.Error("Read: got nil error, want error")
			}
		})
	}
}

func TestReadBufferEdgeCases(t *testing.T) {
	dec := &mockDecoder{
		streams: []media.StreamInfo{
			{
				Index:      0,
				Type:       media.MediaTypeAudio,
				SampleRate: 44100,
				Channels:   2,
				Samples:    2,
			},
		},
		frames: []media.Frame{
			{
				StreamIndex: 0,
				Type:        media.MediaTypeAudio,
				Samples:     []float32{0.5, -0.5, 0.25, -0.25},
				SampleRate:  44100,
				Channels:    2,
			},
		},
	}
	s, err := mediastream.NewF32(dec, false)
	if err != nil {
		t.Fatal(err)
	}

	if n, err := s.Read(nil); n != 0 || err != nil {
		t.Errorf("Read(nil) = (%d, %v), want (0, nil)", n, err)
	}
	if n, err := s.Read(make([]byte, 7)); n != 0 || !errors.Is(err, io.ErrShortBuffer) {
		t.Errorf("Read(7 bytes) = (%d, %v), want (0, io.ErrShortBuffer)", n, err)
	}
	// Stream must not have been consumed by short buffer reads.
	buf := make([]byte, 10)
	n, err := s.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != 8 {
		t.Errorf("Read(10 bytes) = %d, want 8", n)
	}
	n, err = s.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != 8 {
		t.Errorf("second Read(10 bytes) = %d, want 8", n)
	}
	if n, err := s.Read(buf); n != 0 || !errors.Is(err, io.EOF) {
		t.Errorf("Read at EOF = (%d, %v), want (0, io.EOF)", n, err)
	}
	if n, err := s.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
		t.Errorf("Read(1 byte) after EOF = (%d, %v), want (0, io.EOF)", n, err)
	}
}

func TestSeekBehavior(t *testing.T) {
	t.Run("NonSeekable", func(t *testing.T) {
		dec := &mockDecoder{
			streams: []media.StreamInfo{
				{
					Index:      0,
					Type:       media.MediaTypeAudio,
					SampleRate: 44100,
					Channels:   2,
					Samples:    10,
				},
			},
		}
		s, err := mediastream.NewI16(dec, false)
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Seek(0, io.SeekStart)
		if !errors.Is(err, errors.ErrUnsupported) {
			t.Errorf("Seek: err = %v, want wrapping errors.ErrUnsupported", err)
		}
		if !errors.Is(err, media.ErrSeekNotSupported) {
			t.Errorf("Seek: err = %v, want wrapping media.ErrSeekNotSupported", err)
		}
	})

	t.Run("PositionQueryDoesNotCallDecoderSeek", func(t *testing.T) {
		dec := &mockDecoder{
			streams: []media.StreamInfo{
				{
					Index:      0,
					Type:       media.MediaTypeAudio,
					SampleRate: 44100,
					Channels:   2,
					Samples:    2,
				},
			},
			frames: []media.Frame{
				{
					StreamIndex: 0,
					Type:        media.MediaTypeAudio,
					Samples:     []float32{0.5, -0.5, 0.25, -0.25},
					SampleRate:  44100,
					Channels:    2,
				},
			},
		}
		s, err := mediastream.NewI16(dec, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Read(make([]byte, 4)); err != nil {
			t.Fatal(err)
		}
		pos, err := s.Seek(0, io.SeekCurrent)
		if err != nil {
			t.Fatal(err)
		}
		if pos != 4 {
			t.Errorf("Seek(0, SeekCurrent) = %d, want 4", pos)
		}
		if dec.seekCalls != 0 {
			t.Errorf("decoder.Seek called %d times, want 0", dec.seekCalls)
		}
	})

	t.Run("InvalidSeeksLeaveStreamIntact", func(t *testing.T) {
		dec := &mockDecoder{
			streams: []media.StreamInfo{
				{
					Index:      0,
					Type:       media.MediaTypeAudio,
					SampleRate: 44100,
					Channels:   2,
					Samples:    4,
				},
			},
			frames: []media.Frame{
				{
					StreamIndex: 0,
					Type:        media.MediaTypeAudio,
					Samples:     []float32{0, 0, 0.5, -0.5, 0.25, -0.25, 0, 0},
					SampleRate:  44100,
					Channels:    2,
				},
			},
		}
		s, err := mediastream.NewF32(dec, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Read(make([]byte, 8)); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name   string
			offset int64
			whence int
		}{
			{
				name:   "SmallNegativeStart",
				offset: -1,
				whence: io.SeekStart,
			},
			{
				name:   "NegativeCurrent",
				offset: -16,
				whence: io.SeekCurrent,
			},
			{
				name:   "Overflow",
				offset: math.MaxInt64,
				whence: io.SeekCurrent,
			},
			{
				name:   "InvalidWhence",
				offset: 0,
				whence: 99,
			},
		} {
			if _, err := s.Seek(tc.offset, tc.whence); err == nil {
				t.Errorf("%s: got nil error, want error", tc.name)
			}
		}
		if pos, err := s.Seek(0, io.SeekCurrent); err != nil || pos != 8 {
			t.Errorf("position after invalid seeks = (%d, %v), want (8, nil)", pos, err)
		}
		buf := make([]byte, 8)
		if _, err := s.Read(buf); err != nil {
			t.Fatal(err)
		}
		if got := math.Float32frombits(binary.LittleEndian.Uint32(buf[:4])); got != 0.5 {
			t.Errorf("first float after invalid seeks = %v, want 0.5", got)
		}
	})

	t.Run("SeekToAndPastEndAndBack", func(t *testing.T) {
		dec := &mockDecoder{
			streams: []media.StreamInfo{
				{
					Index:      0,
					Type:       media.MediaTypeAudio,
					SampleRate: 44100,
					Channels:   2,
					Samples:    2,
				},
			},
			frames: []media.Frame{
				{
					StreamIndex: 0,
					Type:        media.MediaTypeAudio,
					Samples:     []float32{0.5, -0.5, 0.25, -0.25},
					SampleRate:  44100,
					Channels:    2,
				},
			},
		}
		s, err := mediastream.NewI16(dec, true)
		if err != nil {
			t.Fatal(err)
		}
		pos, err := s.Seek(s.Length()+10, io.SeekStart)
		if err != nil {
			t.Fatal(err)
		}
		if want := (s.Length() + 10) / 4 * 4; pos != want {
			t.Errorf("Seek past end = %d, want %d", pos, want)
		}
		if n, err := s.Read(make([]byte, 8)); n != 0 || !errors.Is(err, io.EOF) {
			t.Errorf("Read past end = (%d, %v), want (0, io.EOF)", n, err)
		}
		pos, err = s.Seek(0, io.SeekStart)
		if err != nil {
			t.Fatal(err)
		}
		if pos != 0 {
			t.Errorf("Seek(0, SeekStart) = %d, want 0", pos)
		}
		buf := make([]byte, 4)
		if n, err := s.Read(buf); err != nil || n != 4 {
			t.Errorf("Read after seek back = (%d, %v), want (4, nil)", n, err)
		}
	})

	t.Run("UnknownLengthSeekEnd", func(t *testing.T) {
		dec := &mockDecoder{
			streams: []media.StreamInfo{
				{
					Index:      0,
					Type:       media.MediaTypeAudio,
					SampleRate: 44100,
					Channels:   2,
					Samples:    -1,
					Duration:   -1,
				},
			},
		}
		s, err := mediastream.NewF32(dec, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Length(); got != -1 {
			t.Errorf("Length() = %d, want -1", got)
		}
		if _, err := s.Seek(0, io.SeekEnd); err == nil {
			t.Error("Seek(0, io.SeekEnd): got nil error, want error")
		}
	})

	t.Run("EmptyStream", func(t *testing.T) {
		dec := &mockDecoder{
			streams: []media.StreamInfo{
				{
					Index:      0,
					Type:       media.MediaTypeAudio,
					SampleRate: 44100,
					Channels:   2,
					Samples:    0,
					Duration:   0,
				},
			},
		}
		s, err := mediastream.NewF32(dec, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Length(); got != 0 {
			t.Errorf("Length() = %d, want 0", got)
		}
		if n, err := s.Read(make([]byte, 8)); n != 0 || !errors.Is(err, io.EOF) {
			t.Errorf("Read at 0 = (%d, %v), want (0, io.EOF)", n, err)
		}
		if pos, err := s.Seek(0, io.SeekEnd); err != nil || pos != 0 {
			t.Errorf("Seek(0, io.SeekEnd) = (%d, %v), want (0, nil)", pos, err)
		}
		if pos, err := s.Seek(8, io.SeekStart); err != nil || pos != 8 {
			t.Errorf("Seek(8, io.SeekStart) = (%d, %v), want (8, nil)", pos, err)
		}
		if n, err := s.Read(make([]byte, 8)); n != 0 || !errors.Is(err, io.EOF) {
			t.Errorf("Read at 8 = (%d, %v), want (0, io.EOF)", n, err)
		}
	})
}

func TestReadZeroAllocsSteadyState(t *testing.T) {
	samples := make([]float32, 1024*2)
	for i := range samples {
		samples[i] = 0.25
	}
	frame := media.Frame{
		StreamIndex: 0,
		Type:        media.MediaTypeAudio,
		Samples:     samples,
		SampleRate:  44100,
		Channels:    2,
	}

	for _, tc := range []struct {
		name string
		newS func(media.Decoder) (*mediastream.Stream, error)
	}{
		{
			name: "F32",
			newS: func(d media.Decoder) (*mediastream.Stream, error) {
				return mediastream.NewF32(d, false)
			},
		},
		{
			name: "I16",
			newS: func(d media.Decoder) (*mediastream.Stream, error) {
				return mediastream.NewI16(d, false)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dec := &repeatingDecoder{
				stream: media.StreamInfo{
					Index:      0,
					Type:       media.MediaTypeAudio,
					SampleRate: 44100,
					Channels:   2,
				},
				frame: frame,
			}
			s, err := tc.newS(dec)
			if err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 4096)
			// Warm up the internal buffer.
			if _, err := s.Read(buf); err != nil {
				t.Fatal(err)
			}
			allocs := testing.AllocsPerRun(100, func() {
				if _, err := s.Read(buf); err != nil {
					t.Fatal(err)
				}
			})
			if allocs != 0 {
				t.Errorf("Read allocs/op = %v, want 0", allocs)
			}
		})
	}
}

type repeatingDecoder struct {
	stream media.StreamInfo
	frame  media.Frame
}

func (r *repeatingDecoder) Streams() []media.StreamInfo {
	return []media.StreamInfo{r.stream}
}

func (r *repeatingDecoder) NextFrame() (media.Frame, error) {
	return r.frame, nil
}

func (r *repeatingDecoder) Seek(ts time.Duration) error {
	return nil
}
