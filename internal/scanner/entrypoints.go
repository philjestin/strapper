package scanner

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pmiddleton/repo-harness/internal/model"
)

func detectEntrypoints(root string, m *model.RepoModel) error {
	// Go: cmd/**/main.go pattern
	detectGoCmdEntrypoints(root, m)

	// Node: package.json bin/main fields
	detectNodeEntrypoints(root, m)

	// General: Dockerfile, docker-compose
	detectDockerEntrypoints(root, m)

	// Serverless / Lambda
	detectServerlessEntrypoints(root, m)

	// Infra
	detectInfraEntrypoints(root, m)

	return nil
}

func detectGoCmdEntrypoints(root string, m *model.RepoModel) {
	cmdDir := filepath.Join(root, "cmd")
	if entries, err := os.ReadDir(cmdDir); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			mainFile := filepath.Join(cmdDir, entry.Name(), "main.go")
			if _, err := os.Stat(mainFile); err == nil {
				rel, _ := filepath.Rel(root, filepath.Join(cmdDir, entry.Name()))
				m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
					Name: entry.Name(),
					Type: "cli",
					Path: rel,
				})
			}
		}
	}

	// Single main.go at root
	if _, err := os.Stat(filepath.Join(root, "main.go")); err == nil {
		m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
			Name: filepath.Base(root),
			Type: "app",
			Path: ".",
		})
	}
}

func detectNodeEntrypoints(root string, m *model.RepoModel) {
	pkg, err := readPackageJSON(filepath.Join(root, "package.json"))
	if err != nil {
		return
	}

	if pkg.Bin != nil {
		switch b := pkg.Bin.(type) {
		case string:
			name := pkg.Name
			if name == "" {
				name = filepath.Base(root)
			}
			m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
				Name: name,
				Type: "cli",
				Path: b,
			})
		case map[string]interface{}:
			for name, path := range b {
				if pathStr, ok := path.(string); ok {
					m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
						Name: name,
						Type: "cli",
						Path: pathStr,
					})
				}
			}
		}
	}

	if pkg.Main != "" {
		m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
			Name: pkg.Name,
			Type: "app",
			Path: pkg.Main,
		})
	}

	// Check for Next.js, Nuxt, Remix, etc.
	if _, err := os.Stat(filepath.Join(root, "next.config.js")); err == nil {
		m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
			Name: "nextjs-app",
			Type: "app",
			Path: ".",
		})
	}
	if _, err := os.Stat(filepath.Join(root, "next.config.mjs")); err == nil {
		m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
			Name: "nextjs-app",
			Type: "app",
			Path: ".",
		})
	}
	if _, err := os.Stat(filepath.Join(root, "next.config.ts")); err == nil {
		m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
			Name: "nextjs-app",
			Type: "app",
			Path: ".",
		})
	}
}

func detectDockerEntrypoints(root string, m *model.RepoModel) {
	// Root Dockerfile
	if _, err := os.Stat(filepath.Join(root, "Dockerfile")); err == nil {
		m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
			Name: "docker",
			Type: "service",
			Path: "Dockerfile",
		})
	}

	// docker-compose
	for _, name := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
				Name: "docker-compose",
				Type: "service",
				Path: name,
			})
			break
		}
	}

	// Dockerfiles in subdirectories (one level)
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		df := filepath.Join(root, entry.Name(), "Dockerfile")
		if _, err := os.Stat(df); err == nil {
			m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
				Name: entry.Name(),
				Type: "service",
				Path: filepath.Join(entry.Name(), "Dockerfile"),
			})
		}
	}
}

func detectServerlessEntrypoints(root string, m *model.RepoModel) {
	configs := []struct {
		file string
		name string
	}{
		{"serverless.yml", "serverless"},
		{"serverless.yaml", "serverless"},
		{"serverless.ts", "serverless"},
		{"template.yaml", "sam"},
		{"template.yml", "sam"},
		{"cdk.json", "aws-cdk"},
		{"amplify.yml", "amplify"},
	}

	for _, c := range configs {
		if _, err := os.Stat(filepath.Join(root, c.file)); err == nil {
			m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
				Name: c.name,
				Type: "lambda",
				Path: c.file,
			})
		}
	}
}

func detectInfraEntrypoints(root string, m *model.RepoModel) {
	// Terraform
	tfFiles, _ := filepath.Glob(filepath.Join(root, "*.tf"))
	if len(tfFiles) > 0 {
		m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
			Name: "terraform",
			Type: "infra",
			Path: ".",
		})
	}

	// Terraform in subdirs
	for _, dir := range []string{"infra", "infrastructure", "terraform", "deploy", "iac"} {
		tfDir := filepath.Join(root, dir)
		if _, err := os.Stat(tfDir); err == nil {
			tfSub, _ := filepath.Glob(filepath.Join(tfDir, "*.tf"))
			if len(tfSub) > 0 {
				m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
					Name: "terraform",
					Type: "infra",
					Path: dir,
				})
			}
		}
	}

	// Pulumi
	if _, err := os.Stat(filepath.Join(root, "Pulumi.yaml")); err == nil {
		m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
			Name: "pulumi",
			Type: "infra",
			Path: "Pulumi.yaml",
		})
	}

	// Helm
	if _, err := os.Stat(filepath.Join(root, "Chart.yaml")); err == nil {
		m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
			Name: "helm",
			Type: "infra",
			Path: ".",
		})
	}

	// K8s manifests
	k8sDir := filepath.Join(root, "k8s")
	if _, err := os.Stat(k8sDir); err == nil {
		m.Entrypoints = append(m.Entrypoints, model.EntrypointInfo{
			Name: "kubernetes",
			Type: "infra",
			Path: "k8s",
		})
	}
}
