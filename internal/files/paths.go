package files

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// CheckPaths must run before opening any writer (including append-only logs).
// Inputs may alias each other. Each output must be distinct from every other
// path, even if the user authorized replacing an existing output.
func CheckPaths(inputs []string, outputs ...string) error {
	type entry struct {
		path string
		info os.FileInfo
	}
	seen := make([]entry, 0, len(inputs)+len(outputs))
	for i, path := range slices.Concat(inputs, outputs) {
		if path == "" {
			continue
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		writing := i >= len(inputs)
		if writing {
			if err := RejectSymlinkPath(path); err != nil {
				return err
			}
		}
		info, err := os.Stat(path)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if writing {
			for _, other := range seen {
				if abs == other.path || (runtime.GOOS == "windows" && strings.EqualFold(abs, other.path)) ||
					(info != nil && other.info != nil && os.SameFile(info, other.info)) {
					return fmt.Errorf("input and output files are the same or outputs overlap (%s and %s). Use distinct paths", other.path, abs)
				}
			}
			if info != nil && !info.Mode().IsRegular() {
				return fmt.Errorf("expected a regular output file: %s", path)
			}
		}
		seen = append(seen, entry{abs, info})
	}
	return nil
}

// CheckDestination exercises the same directory permissions used by atomic
// writes. It never opens or truncates the requested destination.
func CheckDestination(path string) error {
	if err := RejectSymlinkPath(path); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".focst-check-*")
	if err != nil {
		return fmt.Errorf("cannot save subtitles to %s: %w", path, err)
	}
	closeErr := f.Close()
	if err := os.Remove(f.Name()); err != nil {
		return err
	}
	return closeErr
}
