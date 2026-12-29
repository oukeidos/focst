package recovery

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/oukeidos/focst/internal/files"
	"github.com/oukeidos/focst/internal/srt"
)

const NoOutput = "absent"

// OutputPlan separates the partial file used for merging from the destination.
// Only a verified partial file may be replaced in place.
type OutputPlan struct {
	Source, Destination string
	ReuseHash           string
	replaceHash         string
}

func PlanOutput(logPath string, log *SessionLog, force bool) (OutputPlan, error) {
	path := ResolveOutputPath(logPath, log.OutputPath)
	p := OutputPlan{Source: path, Destination: path}
	if err := files.RejectSymlinkPath(path); err != nil {
		return p, err
	}
	existing, err := HashFileHex(path)
	needsPartial := !force && len(log.FailedChunks) < log.TotalChunks
	if os.IsNotExist(err) {
		if needsPartial {
			return p, fmt.Errorf("partial output is missing; restore it or use --force-repair to translate all chunks")
		}
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if existing == log.OutputHash {
		p.replaceHash = existing
		return p, nil
	}
	p.Destination, _, err = files.SafePath(path)
	if err != nil {
		return p, err
	}
	if needsPartial {
		p.ReuseHash = existing
	} else {
		// All chunks will be translated. Never merge unrelated output.
		p.Source = p.Destination
	}
	return p, nil
}

func (p OutputPlan) Save(segments []srt.Segment) error {
	if p.replaceHash == "" {
		return srt.SaveNew(p.Destination, segments)
	}
	current, err := HashFileHex(p.Destination)
	if err != nil || current != p.replaceHash {
		return fmt.Errorf("output changed during repair; existing file preserved")
	}
	return srt.Save(p.Destination, segments)
}

// Separate keeps a failed full retry from replacing the original partial file.
func (p OutputPlan) Separate() (OutputPlan, error) {
	path, _, err := files.SafePath(p.Destination)
	if err != nil {
		return OutputPlan{}, err
	}
	return OutputPlan{Destination: path}, nil
}

// ArtifactName keeps recovery writes inside the session directory.
func ArtifactName(logPath, path string) string {
	if path == "" {
		return ""
	}
	if rel, err := ToRelativeOutputPath(logPath, path); err == nil && filepath.IsLocal(rel) {
		return rel
	}
	return filepath.Base(path)
}

func ArtifactOutput(logPath, name string) (string, error) {
	if name == "" {
		return "", nil
	}
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("invalid recovery artifact name")
	}
	path := ResolveOutputPath(logPath, name)
	if err := files.RejectSymlinkPath(path); err != nil {
		return "", err
	}
	dest, _, err := files.SafePath(path)
	return dest, err
}
