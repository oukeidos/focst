package pipeline

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/oukeidos/focst/internal/srt"
)

// preserveSubtitles is the last resort after a job has already incurred model
// calls. SRT also works when the requested format cannot encode the result.
// Always return an error so callers never treat this as the requested export.
func preserveSubtitles(destination string, segments []srt.Segment, cause error) (string, error) {
	name := "focst-recovered-" + uuid.NewString() + ".srt"
	var failures []error
	for _, dir := range []string{filepath.Dir(destination), os.TempDir()} {
		path := filepath.Join(dir, name)
		if err := srt.SaveNew(path, segments); err != nil {
			failures = append(failures, err)
			continue
		}
		return path, fmt.Errorf("%w. Subtitle copy saved to %s", cause, path)
	}
	return "", fmt.Errorf("%w. Could not save a subtitle copy: %v", cause, errors.Join(failures...))
}
