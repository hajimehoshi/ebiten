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

//go:build !android && !ios && !js && !nintendosdk && !playstation5

package ui

import (
	"image"

	"github.com/hajimehoshi/ebiten/v2/internal/glfw"
)

func NewMonitorForTest(boundsInGLFWPixels image.Rectangle, deviceScaleFactor float64) *Monitor {
	return &Monitor{
		boundsInGLFWPixels: boundsInGLFWPixels,
		contentScale:       deviceScaleFactor,
	}
}

func OutsideSizeInDIPForTest(windowWidth, windowHeight int, requestedWidthInDIP, requestedHeightInDIP int, fullscreen bool, deviceScaleFactor float64) (float64, float64) {
	return outsideSizeInDIP(windowWidth, windowHeight, requestedWidthInDIP, requestedHeightInDIP, fullscreen, deviceScaleFactor)
}

func WindowSizeInGLFWPixelsForTest(widthInDIP, heightInDIP int, deviceScaleFactor float64) (int, int) {
	return windowSizeInGLFWPixels(widthInDIP, heightInDIP, deviceScaleFactor)
}

func DIPFromGLFWPixelForTest(x float64, deviceScaleFactor float64) float64 {
	return dipFromGLFWPixel(x, deviceScaleFactor)
}

func DIPToGLFWPixelForTest(x float64, deviceScaleFactor float64) float64 {
	return dipToGLFWPixel(x, deviceScaleFactor)
}

const InvalidSizeForTest = invalidSize

func WindowSizeToRestoreForTest(capturedWidth, capturedHeight int, capturedMonitor *Monitor, widthInDIP, heightInDIP int, monitor *Monitor) (int, int) {
	return windowSizeToRestore(capturedWidth, capturedHeight, capturedMonitor, widthInDIP, heightInDIP, monitor)
}

func WindowPositionInGLFWPixelsForTest(xInDIP, yInDIP int, monitor *Monitor) (int, int) {
	return windowPositionInGLFWPixels(xInDIP, yInDIP, monitor)
}

func WindowPositionInDIPForTest(windowX, windowY int, xInDIP, yInDIP int, monitor *Monitor) (int, int) {
	return windowPositionInDIP(windowX, windowY, xInDIP, yInDIP, monitor)
}

func NewGLFWInputForTest() *glfwInput {
	return &glfwInput{}
}

func (i *glfwInput) HandleScrollForTest(wheelX, wheelY, scrollDeltaX, scrollDeltaY float64, unit glfw.ScrollUnit) {
	i.handleScroll(wheelX, wheelY, scrollDeltaX, scrollDeltaY, unit)
}

func (i *glfwInput) HandlePinchForTest(delta float64) {
	i.handlePinch(delta)
}

func (i *glfwInput) SetContentSizeForTest(width, height float64) {
	i.setContentSize(width, height)
}

func (i *glfwInput) ReadForTest(dst *InputState) {
	i.read(dst)
}

func (i *glfwInput) SyncModKeysForTest(mods glfw.ModifierKey) {
	i.syncModKeys(mods)
}

type WindowSettingForTest[T comparable] struct {
	windowSetting[T]
}

func (s *WindowSettingForTest[T]) ApplyForTest(f func(T) error) error {
	return s.apply(f)
}

func (s *WindowSettingForTest[T]) ObserveForTest(value T) {
	s.observe(value)
}

func (s *CustomCursorShape) ImageForScaleForTest(scale float64) (*image.NRGBA, image.Point) {
	return s.imageForScale(scale)
}

// CustomCursorUpdater determines the native cursor updates without a window.
type CustomCursorUpdater struct {
	b glfwBackend
}

func NewCustomCursorUpdater(shape *CustomCursorShape) *CustomCursorUpdater {
	u := &CustomCursorUpdater{
		b: glfwBackend{
			UserInterface:         &UserInterface{},
			customCursorSupported: true,
		},
	}
	u.b.SetCustomCursorShape(shape)
	return u
}

func (u *CustomCursorUpdater) SetWindowContentScale(scale float32) {
	u.b.windowContentScale.Store(&scale)
}

// Update returns false if the native cursor does not have to be updated.
func (u *CustomCursorUpdater) Update(monitorScale float64) (*image.NRGBA, image.Point, bool) {
	c := u.b.prepareCustomCursor(monitorScale)
	if c == nil {
		return nil, image.Point{}, false
	}
	return c.img, c.hotspot, true
}
