package residue

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/oukeidos/focst/internal/files"
)

func SaveArtifact(path string, artifact Artifact, overwrite bool) error {
	data, err := json.MarshalIndent(artifact, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to encode residue artifact: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("failed to create residue artifact directory: %w", err)
	}
	return writeOutput(path, data, overwrite)
}

func LoadArtifact(path string) (Artifact, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Artifact{}, fmt.Errorf("failed to read residue artifact %s: %w", path, err)
	}
	var artifact Artifact
	if err := json.Unmarshal(data, &artifact); err != nil {
		return Artifact{}, fmt.Errorf("failed to parse residue artifact %s: %w", path, err)
	}
	if artifact.Version != ArtifactVersion {
		return Artifact{}, fmt.Errorf("unsupported residue artifact version: %d", artifact.Version)
	}
	return artifact, nil
}

// CheckOutputs protects user-selected files before any requests. Automatic
// report names are allocated separately and always written exclusively.
func CheckOutputs(candidates, report string, overwrite, automaticReport bool) error {
	if overwrite {
		return nil
	}
	if automaticReport {
		report = ""
	}
	for _, path := range []string{candidates, report} {
		if path == "" {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("residue output %s already exists; choose a different path or use --yes", path)
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func writeOutput(path string, data []byte, overwrite bool) error {
	if overwrite {
		return files.AtomicWrite(path, data, 0600)
	}
	return files.CreateNew(path, data, 0600)
}
