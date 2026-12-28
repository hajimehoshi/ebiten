// Copyright 2026 The Ebitengine Authors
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

//go:generate go run gen.go
//go:generate gofmt -s -w .

package vectorpaintshader

type Coverage int

const (
	CoverageNonZero Coverage = iota
	CoverageEvenOdd
	CoverageClipped
	CoverageCount
)

// ShaderSource returns the image-paint shader source for the specified coverage and sampling.
func ShaderSource(coverage Coverage, antialias, linear bool) []byte {
	var antialiasIndex, filterIndex int
	if antialias {
		antialiasIndex = 1
	}
	if linear {
		filterIndex = 1
	}
	return []byte(sources[coverage][antialiasIndex][filterIndex])
}
