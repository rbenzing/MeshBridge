//go:build !windows && !unix

package storage

import "errors"

var errNoProcessInfo = errors.New("process information is not available on this platform")

func osProcessStart(int) (string, error) { return "", errNoProcessInfo }

// osProcessAlive cannot tell, so an owner is assumed to be running (fail closed).
func osProcessAlive(int, string) (bool, error) { return true, nil }

func osLiveMeshBridge() (bool, error) { return false, errNoProcessInfo }
