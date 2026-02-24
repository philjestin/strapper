# repo-harness

A CLI tool that scans repositories, infers their structure, and generates agent harness artifacts — `AGENTS.md` files, wrapper scripts, and tracking state — so AI coding agents can work effectively in any codebase.

## How it works

repo-harness operates in two phases:

**Bootstrap** (one-shot): Scans a repo, optionally runs LLM-assisted architecture inference, asks a few clarifying questions, and writes initial harness artifacts.

**Maintain** (recurring): Re-scans the repo, detects drift from the stored model, and updates artifacts to stay in sync. Failures from agent runs can be recorded and used to improve documentation over time.

## Install

```
go install github.com/pmiddleton/repo-harness/cmd/repo-harness@latest
```

Or build from source:

```
git clone https://github.com/pmiddleton/repo-harness.git
cd repo-harness
go build -o repo-harness ./cmd/repo-harness
```

## Quick start

```sh
# Scan a repo and generate all artifacts (deterministic, no API key needed)
repo-harness bootstrap --skip-inference --non-interactive /path/to/repo

# Full bootstrap with Vertex AI (Google Cloud auth)
gcloud auth application-default login
repo-harness bootstrap --vertex --gcp-project my-project --gcp-region us-east5 /path/to/repo

# Full bootstrap with Anthropic API key
export ANTHROPIC_API_KEY=sk-ant-...
repo-harness bootstrap /path/to/repo

# Just scan — see what the tool detects without writing anything
repo-harness scan /path/to/repo
repo-harness scan --json /path/to/repo
```

## Commands

| Command | Description |
|---------|-------------|
| `scan [path]` | Deterministic scan — outputs the repo's structural model |
| `infer [path]` | LLM-assisted inference — architecture summary, command matrix, risks, constraints |
| `bootstrap [path]` | Full pipeline: scan → infer → interview → generate → validate |
| `refresh [path]` | Re-scan and update artifacts if drift is detected |
| `check [path]` | CI-friendly drift check — exits non-zero if artifacts are stale |
| `learn [path]` | Record a failure from stdin JSON for future remediation |

### Bootstrap flags

```
--skip-inference       Skip LLM inference (deterministic output only, no auth needed)
--non-interactive      Skip the clarifying interview, use defaults
--skip-validation      Skip post-generation validation
--vertex               Use Vertex AI with Google Cloud auth
--gcp-project string   GCP project ID (required with --vertex, or set GOOGLE_CLOUD_PROJECT / ANTHROPIC_VERTEX_PROJECT_ID)
--gcp-region string    GCP region (required with --vertex, or set GOOGLE_CLOUD_REGION / CLOUD_ML_REGION)
--api-key string       Anthropic API key (defaults to ANTHROPIC_API_KEY env)
--model string         Claude model for inference (defaults to claude-sonnet-4-5)
```

## What it detects

The scanner is deterministic — no LLM calls, just file existence checks and light parsing.

**Monorepo tools**: pnpm, yarn workspaces, npm workspaces, nx, turborepo, cargo workspaces, go workspaces, bazel, pants, buck2, lerna

**Languages**: TypeScript, JavaScript, Go, Rust, Python, Ruby, Java, Kotlin, Zig, Elixir, Swift, C#, PHP

**Build systems**: npm/yarn/pnpm/bun, go, cargo, make, gradle, maven, zig, mix, bundler, pip, cmake, swift

**Test frameworks**: jest, vitest, mocha, pytest, rspec, minitest, go test, cargo test, zig test, playwright, cypress

**CI providers**: GitHub Actions, GitLab CI, CircleCI, Jenkins, Buildkite, Travis CI

**Conventions**: eslint, prettier, biome, golangci-lint, clippy, rubocop, ruff, flake8, dep-cruiser, editorconfig, and more

**Entry points**: Go `cmd/` pattern, Node.js bin/main, Dockerfile, docker-compose, serverless/SAM/CDK, Terraform, Pulumi, Helm, Kubernetes manifests

## What it generates

```
AGENTS.md                         # Root: commands, constraints, repo map, sources of truth
packages/*/AGENTS.md              # Scoped: per-package commands and notes (monorepos)
scripts/agent-test                # Wrapper: runs tests with deterministic output
scripts/agent-lint                # Wrapper: runs linter
scripts/agent-build               # Wrapper: runs build
agent/feature_status.json         # Tracking: feature/task status across sessions
agent/progress.md                 # Tracking: append-only progress log
.repo-harness/repo_model.json     # Internal: stored scan for drift detection
.repo-harness/interview_answers.json  # Internal: cached interview answers
```

## LLM inference

The inference engine enhances generated artifacts with:

- **Architecture summary** — systems, domains, data flow described for agent consumption
- **Command matrix** — verified build/test/lint/format/dev commands per scope
- **Risk list** — ambiguities, conflicts, and potential issues with severity ratings
- **Inferred constraints** — architectural rules with enforceability analysis

The inference call sends the structural model JSON plus a curated selection of representative files (README, build configs, CI workflows, key source modules) to Claude via tool_use for structured output. Total context is capped at ~20k tokens.

### Authentication

Two authentication methods are supported:

**Vertex AI (Google Cloud)** — uses Application Default Credentials from `gcloud auth`:

```sh
gcloud auth login --update-adc
repo-harness infer --vertex --gcp-project my-project --gcp-region us-east5 /path/to/repo

# Or use environment variables (also picks up ANTHROPIC_VERTEX_PROJECT_ID and CLOUD_ML_REGION)
export GOOGLE_CLOUD_PROJECT=my-project
export GOOGLE_CLOUD_REGION=us-east5
repo-harness infer --vertex /path/to/repo
```

If you already have `ANTHROPIC_VERTEX_PROJECT_ID` and `CLOUD_ML_REGION` set (e.g. for Claude Code), just pass `--vertex`:

```sh
repo-harness bootstrap --vertex /path/to/repo
```

**Anthropic API** — uses an API key directly:

```sh
export ANTHROPIC_API_KEY=sk-ant-...
repo-harness infer /path/to/repo

# Or pass inline
repo-harness infer --api-key sk-ant-... /path/to/repo
```

### Examples

```sh
# Standalone inference with JSON output
repo-harness infer --json /path/to/repo

# Override model
repo-harness infer --model claude-sonnet-4-5 /path/to/repo

# Full bootstrap with Vertex AI
repo-harness bootstrap --vertex --gcp-project my-project --gcp-region us-east5 /path/to/repo
```

## Drift detection

After an initial bootstrap, `refresh` and `check` compare the current repo state against the stored model:

```sh
# Re-scan and update artifacts
repo-harness refresh /path/to/repo

# CI check — exits non-zero on drift
repo-harness check /path/to/repo
```

Detected drift categories: added/removed packages, changed commands, CI changes, toolchain changes.

## Failure learning

When an agent run fails, pipe the failure details to `learn` so the harness can improve over time:

```sh
echo '{"command":"go test ./...", "exit_code":1, "stderr":"missing import", "context":"ran during feature X"}' \
  | repo-harness learn /path/to/repo
```

Failures are appended to `.repo-harness/failure_log.jsonl` and can inform future doc updates.

## Project structure

```
cmd/repo-harness/          CLI entrypoint (cobra)
internal/
  model/                   Core data types (RepoModel, FeatureStatus, etc.)
  scanner/                 Deterministic repo scanner (7 detector modules)
  inference/               LLM-assisted architecture inference (Claude tool_use)
  interview/               Interactive clarifying interview
  generator/               Artifact generation (AGENTS.md, scripts, tracking files)
  validator/               Post-generation validation (commands, refs, secrets, constraints)
  maintainer/              Drift detection and failure learning
```

## Design principles

- **Deterministic first**: The scanner and generator work without any LLM. Inference is additive.
- **Pointers over prose**: AGENTS.md links to source-of-truth files (CI configs, linter configs) rather than duplicating their content.
- **Executable instructions**: If a command can't be wrapped in a script and validated, it will rot. Wrapper scripts make commands testable.
- **Structured state for continuity**: JSON for machine-readable status, Markdown for human-readable progress.
- **Mechanical guardrails**: Where possible, constraints map to enforceable checks rather than prose-only rules.
- **Don't overwrite**: Existing scoped `AGENTS.md` files are never overwritten. The tool respects human edits.

## License

MIT
