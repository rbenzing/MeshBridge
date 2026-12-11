//go:build !windows

package main

// The desktop ships for Windows only; elsewhere no monitor is known, so a saved position is never reused and the
// window is centred.
func monitorWorkAreas() []rect { return nil }
