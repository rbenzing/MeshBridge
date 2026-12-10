//go:build !meshbridge_native_smoke

package main

import "github.com/wailsapp/wails/v2/pkg/options"

// The production build has no injected smoke script or smoke-only behavior.
func configureNativeSmoke(_ *Desktop, _ *options.App) (func() error, error) {
	return func() error { return nil }, nil
}
