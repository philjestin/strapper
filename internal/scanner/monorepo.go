package scanner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/pmiddleton/repo-harness/internal/model"
	"gopkg.in/yaml.v3"
)

type monorepoDetector struct {
	tool       string
	configFile string
	detect     func(root string) ([]model.PackageInfo, error)
}

func detectMonorepo(root string, m *model.RepoModel) error {
	detectors := []monorepoDetector{
		{"pnpm", "pnpm-workspace.yaml", detectPnpmWorkspace},
		{"yarn", "package.json", detectYarnWorkspaces},
		{"nx", "nx.json", detectNxWorkspace},
		{"turbo", "turbo.json", detectTurboWorkspace},
		{"cargo", "Cargo.toml", detectCargoWorkspace},
		{"go", "go.work", detectGoWorkspace},
		{"bazel", "WORKSPACE", detectBazelWorkspace},
		{"bazel", "WORKSPACE.bazel", detectBazelWorkspace},
		{"pants", "pants.toml", detectPantsWorkspace},
		{"buck2", ".buckconfig", detectBuck2Workspace},
		{"lerna", "lerna.json", detectLernaWorkspace},
	}

	for _, d := range detectors {
		configPath := filepath.Join(root, d.configFile)
		if _, err := os.Stat(configPath); err == nil {
			// Special case: yarn workspaces are in package.json, need to verify
			if d.tool == "yarn" {
				pkgJSON, err := readPackageJSON(configPath)
				if err != nil || pkgJSON.Workspaces == nil {
					continue
				}
			}

			pkgs, err := d.detect(root)
			if err != nil {
				// Non-fatal: record the tool but no packages
				m.Monorepo = model.MonorepoInfo{
					Tool:       d.tool,
					ConfigFile: d.configFile,
				}
				return nil
			}

			m.Monorepo = model.MonorepoInfo{
				Tool:       d.tool,
				ConfigFile: d.configFile,
				Packages:   pkgs,
			}
			return nil
		}
	}

	return nil
}

// packageJSON represents the subset of package.json we care about.
type packageJSON struct {
	Name       string      `json:"name"`
	Version    string      `json:"version"`
	Private    bool        `json:"private"`
	Main       string      `json:"main"`
	Bin        interface{} `json:"bin"` // string or map
	Scripts    map[string]string `json:"scripts"`
	Workspaces interface{} `json:"workspaces"` // []string or {packages: []string}
}

func readPackageJSON(path string) (*packageJSON, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var pkg packageJSON
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil, err
	}
	return &pkg, nil
}

func workspaceGlobs(pkg *packageJSON) []string {
	if pkg.Workspaces == nil {
		return nil
	}
	switch w := pkg.Workspaces.(type) {
	case []interface{}:
		globs := make([]string, 0, len(w))
		for _, g := range w {
			if s, ok := g.(string); ok {
				globs = append(globs, s)
			}
		}
		return globs
	case map[string]interface{}:
		if packages, ok := w["packages"]; ok {
			if pkgList, ok := packages.([]interface{}); ok {
				globs := make([]string, 0, len(pkgList))
				for _, g := range pkgList {
					if s, ok := g.(string); ok {
						globs = append(globs, s)
					}
				}
				return globs
			}
		}
	}
	return nil
}

func resolveGlobPackages(root string, globs []string) []model.PackageInfo {
	var packages []model.PackageInfo
	seen := map[string]bool{}

	for _, g := range globs {
		pattern := filepath.Join(root, g)
		// If glob doesn't end with *, assume it's a directory pattern
		if !strings.HasSuffix(pattern, "*") && !strings.Contains(filepath.Base(pattern), "*") {
			pattern = filepath.Join(pattern, "package.json")
		} else {
			pattern = filepath.Join(pattern, "package.json")
		}

		matches, err := filepath.Glob(pattern)
		if err != nil {
			continue
		}

		for _, match := range matches {
			dir := filepath.Dir(match)
			rel, _ := filepath.Rel(root, dir)
			if seen[rel] {
				continue
			}
			seen[rel] = true

			pkg, err := readPackageJSON(match)
			if err != nil {
				packages = append(packages, model.PackageInfo{
					Name: filepath.Base(dir),
					Path: rel,
				})
				continue
			}

			name := pkg.Name
			if name == "" {
				name = filepath.Base(dir)
			}

			pi := model.PackageInfo{
				Name:     name,
				Path:     rel,
				Private:  pkg.Private,
				Language: "javascript", // default for package.json packages
			}
			pi.Type = inferPackageType(dir, pkg)
			packages = append(packages, pi)
		}
	}

	return packages
}

func inferPackageType(dir string, pkg *packageJSON) string {
	name := strings.ToLower(filepath.Base(dir))

	if pkg != nil && pkg.Bin != nil {
		return "cli"
	}
	if pkg != nil {
		if _, ok := pkg.Scripts["start"]; ok {
			if strings.Contains(name, "api") || strings.Contains(name, "server") || strings.Contains(name, "service") {
				return "service"
			}
			return "app"
		}
	}
	if strings.Contains(name, "lib") || strings.Contains(name, "util") || strings.Contains(name, "shared") || strings.Contains(name, "common") || strings.Contains(name, "core") {
		return "lib"
	}
	if strings.Contains(name, "infra") || strings.Contains(name, "deploy") || strings.Contains(name, "cdk") || strings.Contains(name, "terraform") {
		return "infra"
	}
	if strings.Contains(name, "e2e") || strings.Contains(name, "test") || strings.Contains(name, "spec") {
		return "test"
	}
	if strings.Contains(name, "app") || strings.Contains(name, "web") || strings.Contains(name, "frontend") || strings.Contains(name, "ui") {
		return "app"
	}
	if strings.Contains(name, "api") || strings.Contains(name, "server") || strings.Contains(name, "service") || strings.Contains(name, "backend") {
		return "service"
	}
	return "lib"
}

// --- Individual workspace detectors ---

func detectPnpmWorkspace(root string) ([]model.PackageInfo, error) {
	data, err := os.ReadFile(filepath.Join(root, "pnpm-workspace.yaml"))
	if err != nil {
		return nil, err
	}
	var ws struct {
		Packages []string `yaml:"packages"`
	}
	if err := yaml.Unmarshal(data, &ws); err != nil {
		return nil, err
	}
	return resolveGlobPackages(root, ws.Packages), nil
}

func detectYarnWorkspaces(root string) ([]model.PackageInfo, error) {
	pkg, err := readPackageJSON(filepath.Join(root, "package.json"))
	if err != nil {
		return nil, err
	}
	globs := workspaceGlobs(pkg)
	if len(globs) == 0 {
		return nil, nil
	}
	return resolveGlobPackages(root, globs), nil
}

func detectNxWorkspace(root string) ([]model.PackageInfo, error) {
	// Nx can use package.json workspaces or its own project detection
	pkg, _ := readPackageJSON(filepath.Join(root, "package.json"))
	if pkg != nil {
		globs := workspaceGlobs(pkg)
		if len(globs) > 0 {
			return resolveGlobPackages(root, globs), nil
		}
	}
	// Fall back to scanning for project.json files
	return scanForProjectFiles(root, "project.json")
}

func detectTurboWorkspace(root string) ([]model.PackageInfo, error) {
	// Turbo uses package.json workspaces
	pkg, err := readPackageJSON(filepath.Join(root, "package.json"))
	if err != nil {
		return nil, err
	}
	globs := workspaceGlobs(pkg)
	if len(globs) == 0 {
		return nil, nil
	}
	return resolveGlobPackages(root, globs), nil
}

func detectCargoWorkspace(root string) ([]model.PackageInfo, error) {
	data, err := os.ReadFile(filepath.Join(root, "Cargo.toml"))
	if err != nil {
		return nil, err
	}
	// Simple parsing: look for [workspace] members
	content := string(data)
	if !strings.Contains(content, "[workspace]") {
		return nil, nil
	}

	var packages []model.PackageInfo
	// Look for members = ["..."] pattern
	lines := strings.Split(content, "\n")
	inMembers := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "members") {
			inMembers = true
		}
		if inMembers {
			// Extract quoted strings
			for _, part := range strings.Split(trimmed, "\"") {
				if strings.Contains(part, "/") || (!strings.Contains(part, "=") && !strings.Contains(part, "[") && !strings.Contains(part, "]") && !strings.Contains(part, ",") && len(strings.TrimSpace(part)) > 0) {
					glob := strings.TrimSpace(part)
					if glob == "" {
						continue
					}
					pattern := filepath.Join(root, glob, "Cargo.toml")
					matches, _ := filepath.Glob(pattern)
					for _, match := range matches {
						dir := filepath.Dir(match)
						rel, _ := filepath.Rel(root, dir)
						packages = append(packages, model.PackageInfo{
							Name:     filepath.Base(dir),
							Path:     rel,
							Language: "rust",
						})
					}
				}
			}
			if strings.Contains(trimmed, "]") && !strings.Contains(trimmed, "members") {
				inMembers = false
			}
		}
	}
	return packages, nil
}

func detectGoWorkspace(root string) ([]model.PackageInfo, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.work"))
	if err != nil {
		return nil, err
	}
	var packages []model.PackageInfo
	lines := strings.Split(string(data), "\n")
	inUse := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "use (" {
			inUse = true
			continue
		}
		if trimmed == ")" {
			inUse = false
			continue
		}
		if inUse && trimmed != "" && !strings.HasPrefix(trimmed, "//") {
			modPath := strings.TrimSpace(trimmed)
			modPath = strings.Trim(modPath, "\"")
			packages = append(packages, model.PackageInfo{
				Name:     filepath.Base(modPath),
				Path:     modPath,
				Language: "go",
			})
		}
		// Also handle single-line: use ./path
		if strings.HasPrefix(trimmed, "use ") && !strings.Contains(trimmed, "(") {
			modPath := strings.TrimPrefix(trimmed, "use ")
			modPath = strings.TrimSpace(modPath)
			modPath = strings.Trim(modPath, "\"")
			packages = append(packages, model.PackageInfo{
				Name:     filepath.Base(modPath),
				Path:     modPath,
				Language: "go",
			})
		}
	}
	return packages, nil
}

func detectBazelWorkspace(root string) ([]model.PackageInfo, error) {
	return scanForProjectFiles(root, "BUILD")
}

func detectPantsWorkspace(root string) ([]model.PackageInfo, error) {
	return scanForProjectFiles(root, "BUILD")
}

func detectBuck2Workspace(root string) ([]model.PackageInfo, error) {
	return scanForProjectFiles(root, "BUCK")
}

func detectLernaWorkspace(root string) ([]model.PackageInfo, error) {
	data, err := os.ReadFile(filepath.Join(root, "lerna.json"))
	if err != nil {
		return nil, err
	}
	var lerna struct {
		Packages []string `json:"packages"`
	}
	if err := json.Unmarshal(data, &lerna); err != nil {
		return nil, err
	}
	if len(lerna.Packages) == 0 {
		lerna.Packages = []string{"packages/*"}
	}
	return resolveGlobPackages(root, lerna.Packages), nil
}

// scanForProjectFiles finds directories containing a specific build file, up to 2 levels deep.
func scanForProjectFiles(root string, buildFile string) ([]model.PackageInfo, error) {
	var packages []model.PackageInfo

	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules" || entry.Name() == "vendor" {
			continue
		}
		subdir := filepath.Join(root, entry.Name())
		if _, err := os.Stat(filepath.Join(subdir, buildFile)); err == nil {
			rel, _ := filepath.Rel(root, subdir)
			packages = append(packages, model.PackageInfo{
				Name: entry.Name(),
				Path: rel,
			})
		}
		// One level deeper
		subEntries, err := os.ReadDir(subdir)
		if err != nil {
			continue
		}
		for _, sub := range subEntries {
			if !sub.IsDir() || strings.HasPrefix(sub.Name(), ".") {
				continue
			}
			deepDir := filepath.Join(subdir, sub.Name())
			if _, err := os.Stat(filepath.Join(deepDir, buildFile)); err == nil {
				rel, _ := filepath.Rel(root, deepDir)
				packages = append(packages, model.PackageInfo{
					Name: sub.Name(),
					Path: rel,
				})
			}
		}
	}

	return packages, nil
}
