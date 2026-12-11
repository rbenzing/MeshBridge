package application

import (
	"errors"
	"strings"

	"github.com/rbenzing/meshbridge/internal/vault"
)

// KeyFile is the key file of one encrypted store.
type KeyFile struct {
	Purpose string `json:"purpose"`
	Path    string `json:"path"`
}

// KeyFiles is the single registry of encrypted stores and their key files,
// used by the key backup CLI. It must name every vault purpose exactly once
// and every key file Open creates (enforced by TestKeyRegistryCoversEveryStore).
// Map packages are not encrypted and have no key.
func KeyFiles(historyFile, profileFile string) ([]KeyFile, error) {
	hp, pp, err := Paths(historyFile, profileFile)
	if err != nil {
		return nil, err
	}
	op, _ := observationPaths(hp)
	return []KeyFile{
		{Purpose: "chat", Path: hp + ".sqlite3.key"},
		{Purpose: "profiles", Path: pp + ".sqlite3.key"},
		{Purpose: "observations", Path: op + ".key"},
		{Purpose: "audit", Path: auditPath(hp) + ".key"},
	}, nil
}

// KeyFileFor returns the default key file for purpose.
func KeyFileFor(purpose, historyFile, profileFile string) (string, error) {
	files, err := KeyFiles(historyFile, profileFile)
	if err != nil {
		return "", err
	}
	for _, f := range files {
		if f.Purpose == purpose {
			return f.Path, nil
		}
	}
	return "", errors.New("key purpose must be one of " + strings.Join(vault.Purposes(), ", "))
}
