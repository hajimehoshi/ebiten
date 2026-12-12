// Copyright 2022 The Ebitengine Authors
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

package gl

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32              = windows.NewLazySystemDLL("kernel32")
	opengl32              = windows.NewLazySystemDLL("opengl32")
	procSetLastError      = kernel32.NewProc("SetLastError")
	procWglGetProcAddress = opengl32.NewProc("wglGetProcAddress")
)

// clearLastError clears the calling thread's last-error information. Some Win32
// functions return zero both for a legitimate value and on failure, and such
// functions do not clear the last error on success. The prescribed way to tell
// the two apart is to clear the last error before the call and read it after.
// The caller must pin its goroutine to the OS thread across the clear and the
// call, since the last-error slot is per-thread and a goroutine can move to
// another thread between the two Proc.Call invocations.
func clearLastError() {
	_, _, _ = procSetLastError.Call(0)
}

func (c *defaultContext) init() error {
	return nil
}

func (c *defaultContext) getProcAddress(namea string) (uintptr, error) {
	cname, err := windows.BytePtrFromString(namea)
	if err != nil {
		return 0, err
	}

	// wglGetProcAddress returns NULL both when the driver does not export the
	// function and on failure, and it does not clear the last error on success.
	// Clear the last error so that the ERROR_PROC_NOT_FOUND test below sees only
	// what this call set.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	clearLastError()
	r, _, err := procWglGetProcAddress.Call(uintptr(unsafe.Pointer(cname)))
	if r != 0 {
		return r, nil
	}
	if err != nil && err != windows.ERROR_SUCCESS && err != windows.ERROR_PROC_NOT_FOUND {
		return 0, fmt.Errorf("gl: wglGetProcAddress failed for %s: %w", namea, err)
	}

	p := opengl32.NewProc(namea)
	if err := p.Find(); err != nil {
		return 0, err
	}
	return p.Addr(), nil
}
