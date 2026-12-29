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

//go:build freebsd || linux || netbsd

package glfw

import "time"

// WaitForUnmappedVisibilityForTest waits for the visibility of a window that is
// never mapped, with an unrelated event queued, and reports how long it took.
func WaitForUnmappedVisibilityForTest() (bool, time.Duration, error) {
	if err := Init(); err != nil {
		return false, 0, err
	}
	defer func() { _ = Terminate() }()
	if err := WindowHint(Visible, 0); err != nil {
		return false, 0, err
	}
	w, err := CreateWindow(100, 100, "visibility", nil, nil)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = w.Destroy() }()
	// The resize queues a ConfigureNotify, which is not the awaited event.
	xResizeWindow(_glfw.platformWindow.display, w.platform.handle, 120, 120)
	xSync(_glfw.platformWindow.display, false)

	start := time.Now()
	visible := waitForVisibilityNotify(w)
	return visible, time.Since(start), nil
}
