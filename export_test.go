// Copyright 2019 The Ebiten Authors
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

package ebiten

import "github.com/hajimehoshi/ebiten/v2/internal/builtinshader"

var (
	ImageToBytes   = imageToBytes
	ToUIRunOptions = toUIRunOptions
)

func SetPanicOnErrorOnReadingPixelsForTesting(value bool) {
	panicOnErrorOnReadingPixels = value
}

func BuiltinShader(filter builtinshader.Filter, address builtinshader.Address, useColorM bool) *Shader {
	return builtinShader(filter, address, useColorM)
}

func ResetStencilBufferImagesForTesting() {
	stencilBufferM.Lock()
	defer stencilBufferM.Unlock()

	if stencilBufferImage != nil {
		stencilBufferImage.Deallocate()
		stencilBufferImage = nil
	}
	if offscreenImage1 != nil {
		offscreenImage1.Deallocate()
		offscreenImage1 = nil
	}
	if offscreenImage2 != nil {
		offscreenImage2.Deallocate()
		offscreenImage2 = nil
	}
}

const (
	MaxPixelsCacheSize = maxPixelsCacheSize
	DividedTileSize    = dividedTileSize
)

// ReadPixelsInterruptedForTesting reads the pixels like ReadPixels, calling interrupt after the
// read-backs start and before they are waited for.
func (i *Image) ReadPixelsInterruptedForTesting(pixels []byte, interrupt func()) {
	region := i.adjustedBounds()
	load := i.image.startReadPixels(pixels, region)
	interrupt()
	i.image.finishReadPixels(load, pixels, region)
}

// CachedPixelsSizeForTesting returns the total size in bytes of the cached tiles.
func (i *Image) CachedPixelsSizeForTesting() int {
	i.image.mu.Lock()
	defer i.image.mu.Unlock()

	var size int
	for _, t := range i.image.cache.tiles {
		size += len(t.pixels)
	}
	return size
}

// IsInternalShaderCreatedForTesting reports whether the graphics driver has created the shader.
func (s *Shader) IsInternalShaderCreatedForTesting() bool {
	return s.shader.IsInternalShaderCreatedForTesting()
}
