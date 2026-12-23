package version

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// maxFile caps what ReadFile reads - a version file is a few dozen bytes.
const maxFile = 4096

// ReadFile reads a version file: JSON with "release" and "commit", written by whatever deployed the build. A missing
// file, bad JSON or an empty release is an error, so a broken deploy shows at start-up instead of as a wrong version.
func ReadFile(path string) (Info, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Info{}, err
	}
	if len(b) > maxFile {
		return Info{}, fmt.Errorf("%s: larger than %d bytes", path, maxFile)
	}
	var i Info
	if err := json.Unmarshal(b, &i); err != nil {
		return Info{}, fmt.Errorf("%s: %w", path, err)
	}
	if i.Release == "" {
		return Info{}, errors.New(path + `: no "release"`)
	}
	if i.Commit == "" {
		i.Commit = "unknown"
	}
	return i, nil
}
