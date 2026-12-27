package cmd

import (
	"os"
	"path/filepath"
)

// privateFileMode and privateDirectoryMode are the permissions of a file the
// CLI keeps for its user alone, and of a directory it creates to hold one.
const (
	privateFileMode      os.FileMode = 0o600
	privateDirectoryMode os.FileMode = 0o700
)

// appendPrivateFile appends content to path as a file only its owner can
// read. The file is created with mode 0600, and one that already exists with
// a wider mode is narrowed to 0600 before anything is written. A missing
// directory is created with mode 0700; a directory that already exists keeps
// its mode, since it may be a shared one the path merely points into.
func appendPrivateFile(path string, content []byte) error {
	if makeError := os.MkdirAll(filepath.Dir(path), privateDirectoryMode); makeError != nil {
		return makeError
	}
	file, openError := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, privateFileMode)
	if openError != nil {
		return openError
	}
	if modeError := file.Chmod(privateFileMode); modeError != nil {
		_ = file.Close()
		return modeError
	}
	if _, writeError := file.Write(content); writeError != nil {
		_ = file.Close()
		return writeError
	}
	return file.Close()
}
