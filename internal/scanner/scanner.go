package scanner

import (
	"path/filepath"
	"time"

	"github.com/pmiddleton/repo-harness/internal/model"
)

// Scan performs a full deterministic scan of the repository at root.
// No LLM calls are made — only file existence checks and light parsing.
func Scan(root string) (*model.RepoModel, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}

	m := &model.RepoModel{
		Root:      absRoot,
		ScannedAt: time.Now().UTC(),
	}

	// Run all detectors. Order matters slightly: monorepo detection
	// informs language/build detection for sub-packages.
	if err := detectMonorepo(absRoot, m); err != nil {
		return nil, err
	}

	if err := detectLanguages(absRoot, m); err != nil {
		return nil, err
	}

	if err := detectBuildSystems(absRoot, m); err != nil {
		return nil, err
	}

	if err := detectTestFrameworks(absRoot, m); err != nil {
		return nil, err
	}

	if err := detectCI(absRoot, m); err != nil {
		return nil, err
	}

	if err := detectConventions(absRoot, m); err != nil {
		return nil, err
	}

	if err := detectEntrypoints(absRoot, m); err != nil {
		return nil, err
	}

	detectAmbiguities(m)

	return m, nil
}
