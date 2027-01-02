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

package atlas

import (
	"weak"

	"github.com/hajimehoshi/ebiten/v2/internal/graphicscommand"
	"github.com/hajimehoshi/ebiten/v2/internal/packing"
	"github.com/hajimehoshi/ebiten/v2/internal/shaderir"
)

const (
	BaseCountToPutOnSourceBackend = baseCountToPutOnSourceBackend
	MaxPageSizeOn32Bit            = maxPageSizeOn32Bit
)

func PutImagesOnSourceBackendForTesting() {
	putImagesOnSourceBackend()
}

var (
	oldMinSourceSize      int
	oldMinDestinationSize int
	oldMaxSize            int
)

func SetImageSizeForTesting(minSource, minDestination, max int) {
	oldMinSourceSize = minSourceSize
	oldMinDestinationSize = minDestinationSize
	oldMaxSize = maxSize

	minSourceSize = minSource
	minDestinationSize = minDestination
	maxSize = max
}

func ResetImageSizeForTesting() {
	minSourceSize = oldMinSourceSize
	minDestinationSize = oldMinDestinationSize
	maxSize = oldMaxSize
}

func (i *Image) PaddingSizeForTesting() int {
	return i.paddingSize()
}

func (i *Image) BackendSizeForTesting() (int, int) {
	theLocks.lockBackends()
	defer theLocks.unlockBackends()
	if i.backend == nil {
		return 0, 0
	}
	return i.backend.width, i.backend.height
}

func (i *Image) IsOnSourceBackendForTesting() bool {
	theLocks.lockBackends()
	defer theLocks.unlockBackends()
	return i.isOnSourceBackend()
}

func (i *Image) SharesBackendForTesting(other *Image) bool {
	theLocks.lockBackends()
	defer theLocks.unlockBackends()
	return i.backend != nil && i.backend == other.backend
}

func (i *Image) EnsureIsolatedFromSourceForTesting(backends []*backend) {
	theLocks.lockBackends()
	defer theLocks.unlockBackends()
	i.ensureIsolatedFromSource(backends)
}

func FlushDeferredForTesting() {
	theLocks.lockBackends()
	defer theLocks.unlockBackends()
	flushDeferred()
}

func (i *Image) IsDeallocatedFuncForTesting() func() bool {
	impl := i.imageImpl
	return func() bool {
		theLocks.lockBackends()
		defer theLocks.unlockBackends()
		return impl.backend == nil
	}
}

var FloorPowerOf2 = floorPowerOf2

func BackendCountForTesting() int {
	theLocks.lockBackends()
	defer theLocks.unlockBackends()
	return len(theBackends)
}

func ClearShaderForTesting() *Shader {
	return clearShader
}

func (s *Shader) SourceIDForTesting() shaderir.SourceID {
	return s.ir.SourceID
}

func (s *Shader) IsRegisteredFuncForTesting() func() bool {
	shader := weak.Make(s)
	return func() bool {
		theShadersWithInternalShader.m.Lock()
		defer theShadersWithInternalShader.m.Unlock()
		_, ok := theShadersWithInternalShader.shaders[shader]
		return ok
	}
}

type GPUResourcesState = gpuResourcesState

func (a *gpuResourcesState) RequestToSaveGPUResources() bool {
	return a.requestToSaveGPUResources()
}

func (a *gpuResourcesState) FinishSavingGPUResources(succeeded bool) bool {
	return a.finishSavingGPUResources(succeeded)
}

func (a *gpuResourcesState) AreGPUResourcesSaved() bool {
	return a.areGPUResourcesSaved()
}

func (a *gpuResourcesState) RequestToRestoreGPUResources() bool {
	return a.requestToRestoreGPUResources()
}

func (a *gpuResourcesState) StartRestoringGPUResourcesIfNeeded() bool {
	return a.startRestoringGPUResourcesIfNeeded()
}

// BackendForTesting exposes an isolated backend for allocation tests.
type BackendForTesting = backend
type BackendTypeForTesting = backendType

const (
	BackendTypeSourceForTesting      = backendTypeSource
	BackendTypeDestinationForTesting = backendTypeDestination
)

func NewBackendForTesting(w, h int, typ BackendTypeForTesting) *BackendForTesting {
	return &backend{width: w, height: h, typ: typ, page: packing.NewPage(w, h, 2048, 0), backendImage: graphicscommand.NewImage(w, h, false, "")}
}

func (b *backend) AllocForTesting(w, h int) *packing.Node { return b.page.Alloc(w, h) }
func (b *backend) PageSizeForTesting() (int, int)         { return b.page.Size() }
func (b *backend) DisposeForTesting()                     { b.backendImage.Dispose() }
func (b *backend) SetSourceInThisFrameForTesting(v bool)  { b.sourceInThisFrame = v }
func FindBackendForTesting(backends []*BackendForTesting, typ BackendTypeForTesting, width, height int, newPageArea int64, memoryAware bool) (*BackendForTesting, *packing.Node) {
	return findBackend(backends, typ, width, height, newPageArea, memoryAware)
}
