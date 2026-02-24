package scanner

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pmiddleton/repo-harness/internal/model"
)

type buildDetector struct {
	tool       string
	configFile string
	detect     func(root string) (map[string]string, float64)
}

func detectBuildSystems(root string, m *model.RepoModel) error {
	detectors := []buildDetector{
		{"make", "Makefile", detectMakeBuild},
		{"npm", "package.json", detectNpmBuild},
		{"go", "go.mod", detectGoBuild},
		{"cargo", "Cargo.toml", detectCargoBuild},
		{"gradle", "build.gradle", detectGradleBuild},
		{"gradle", "build.gradle.kts", detectGradleBuild},
		{"maven", "pom.xml", detectMavenBuild},
		{"zig", "build.zig", detectZigBuild},
		{"mix", "mix.exs", detectMixBuild},
		{"bundler", "Gemfile", detectBundlerBuild},
		{"pip", "pyproject.toml", detectPythonBuild},
		{"pip", "setup.py", detectPythonBuild},
		{"cmake", "CMakeLists.txt", detectCMakeBuild},
		{"swift", "Package.swift", detectSwiftBuild},
	}

	seen := map[string]bool{}
	for _, d := range detectors {
		configPath := filepath.Join(root, d.configFile)
		if _, err := os.Stat(configPath); err == nil {
			if seen[d.tool] {
				continue
			}
			seen[d.tool] = true

			commands, confidence := d.detect(root)
			m.BuildSystems = append(m.BuildSystems, model.BuildSystemInfo{
				Tool:       d.tool,
				ConfigFile: d.configFile,
				Commands:   commands,
				Confidence: confidence,
			})
		}
	}

	// Detect pnpm/yarn as build tool if workspace detected
	if m.Monorepo.Tool == "pnpm" && !seen["pnpm"] {
		m.BuildSystems = append(m.BuildSystems, model.BuildSystemInfo{
			Tool:       "pnpm",
			ConfigFile: "pnpm-workspace.yaml",
			Commands: map[string]string{
				"build":   "pnpm run build",
				"test":    "pnpm run test",
				"lint":    "pnpm run lint",
				"install": "pnpm install",
			},
			Confidence: 0.8,
		})
	}

	return nil
}

func detectNpmBuild(root string) (map[string]string, float64) {
	commands := map[string]string{}
	confidence := 0.7

	pkg, err := readPackageJSON(filepath.Join(root, "package.json"))
	if err != nil {
		return commands, 0.3
	}

	// Detect which package manager
	pm := "npm"
	if _, err := os.Stat(filepath.Join(root, "pnpm-lock.yaml")); err == nil {
		pm = "pnpm"
	} else if _, err := os.Stat(filepath.Join(root, "yarn.lock")); err == nil {
		pm = "yarn"
	} else if _, err := os.Stat(filepath.Join(root, "bun.lockb")); err == nil {
		pm = "bun"
	} else if _, err := os.Stat(filepath.Join(root, "bun.lock")); err == nil {
		pm = "bun"
	}

	for _, script := range []string{"build", "test", "lint", "format", "dev", "start", "typecheck", "check"} {
		if _, ok := pkg.Scripts[script]; ok {
			commands[script] = pm + " run " + script
			confidence = 0.9
		}
	}

	commands["install"] = pm + " install"

	return commands, confidence
}

func detectGoBuild(root string) (map[string]string, float64) {
	commands := map[string]string{
		"build": "go build ./...",
		"test":  "go test ./...",
	}

	// Check for golangci-lint
	if _, err := os.Stat(filepath.Join(root, ".golangci.yml")); err == nil {
		commands["lint"] = "golangci-lint run"
	} else if _, err := os.Stat(filepath.Join(root, ".golangci.yaml")); err == nil {
		commands["lint"] = "golangci-lint run"
	} else if _, err := os.Stat(filepath.Join(root, ".golangci.toml")); err == nil {
		commands["lint"] = "golangci-lint run"
	}

	commands["format"] = "gofmt -w ."

	return commands, 0.95
}

func detectCargoBuild(root string) (map[string]string, float64) {
	return map[string]string{
		"build":  "cargo build",
		"test":   "cargo test",
		"lint":   "cargo clippy",
		"format": "cargo fmt",
	}, 0.95
}

func detectMakeBuild(root string) (map[string]string, float64) {
	commands := map[string]string{}
	confidence := 0.6

	data, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		return commands, 0.3
	}

	content := string(data)
	targets := []string{"build", "test", "lint", "format", "dev", "run", "clean", "install"}
	for _, target := range targets {
		// Look for "target:" at start of line
		if strings.Contains(content, "\n"+target+":") || strings.HasPrefix(content, target+":") {
			commands[target] = "make " + target
			confidence = 0.8
		}
	}

	return commands, confidence
}

func detectGradleBuild(root string) (map[string]string, float64) {
	wrapper := "gradle"
	if _, err := os.Stat(filepath.Join(root, "gradlew")); err == nil {
		wrapper = "./gradlew"
	}
	return map[string]string{
		"build": wrapper + " build",
		"test":  wrapper + " test",
		"lint":  wrapper + " check",
	}, 0.85
}

func detectMavenBuild(root string) (map[string]string, float64) {
	wrapper := "mvn"
	if _, err := os.Stat(filepath.Join(root, "mvnw")); err == nil {
		wrapper = "./mvnw"
	}
	return map[string]string{
		"build": wrapper + " package",
		"test":  wrapper + " test",
	}, 0.85
}

func detectZigBuild(root string) (map[string]string, float64) {
	return map[string]string{
		"build": "zig build",
		"test":  "zig build test",
	}, 0.9
}

func detectMixBuild(root string) (map[string]string, float64) {
	return map[string]string{
		"build":  "mix compile",
		"test":   "mix test",
		"format": "mix format",
	}, 0.9
}

func detectBundlerBuild(root string) (map[string]string, float64) {
	commands := map[string]string{
		"install": "bundle install",
	}

	// Check for Rakefile
	if _, err := os.Stat(filepath.Join(root, "Rakefile")); err == nil {
		commands["test"] = "bundle exec rake test"
	}

	// Check for rspec
	if _, err := os.Stat(filepath.Join(root, ".rspec")); err == nil {
		commands["test"] = "bundle exec rspec"
	}

	// Check for rubocop
	if _, err := os.Stat(filepath.Join(root, ".rubocop.yml")); err == nil {
		commands["lint"] = "bundle exec rubocop"
	}

	return commands, 0.75
}

func detectPythonBuild(root string) (map[string]string, float64) {
	commands := map[string]string{}
	confidence := 0.7

	// Detect test runner
	if _, err := os.Stat(filepath.Join(root, "pytest.ini")); err == nil {
		commands["test"] = "pytest"
	} else if _, err := os.Stat(filepath.Join(root, "pyproject.toml")); err == nil {
		commands["test"] = "pytest" // default assumption
	}

	// Detect linter
	if _, err := os.Stat(filepath.Join(root, ".flake8")); err == nil {
		commands["lint"] = "flake8"
	} else if _, err := os.Stat(filepath.Join(root, "ruff.toml")); err == nil {
		commands["lint"] = "ruff check ."
	}

	// Detect formatter
	if _, err := os.Stat(filepath.Join(root, "ruff.toml")); err == nil {
		commands["format"] = "ruff format ."
	}

	return commands, confidence
}

func detectCMakeBuild(root string) (map[string]string, float64) {
	return map[string]string{
		"build": "cmake --build build",
		"test":  "ctest --test-dir build",
	}, 0.7
}

func detectSwiftBuild(root string) (map[string]string, float64) {
	return map[string]string{
		"build": "swift build",
		"test":  "swift test",
	}, 0.9
}
