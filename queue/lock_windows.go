package queue

import (
	"os"
	"path/filepath"
)

// lockDir does not lock on Windows.
func lockDir(dir string) (*os.File, error) {
	return os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR|os.O_CREATE, 0600)
}
