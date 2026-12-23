# Agent Guidelines

## Priorities

- **Stay within scope.** Solve only the requested problem. Preserve unrelated
  behavior, keep tests focused, and remove unnecessary changes. Fix unrelated
  issues only when they block the requested work. Never edit during read-only
  reviews or diagnoses.
- **Favor simplicity and maintainability.** Write readable, well-structured
  code. Reuse existing functionality and avoid unnecessary abstractions,
  overengineering, and speculative features.
- **Suggest follow-ups in chat.** For unrelated, non-blocking issues, propose
  separate PRs or tickets in chat. Do not implement or open them unless asked.

## Project Shape

- This repository is a single-package Go module, `github.com/linode/go-metadata`, for the Linode Metadata Service client.
- Keep public API work in the root `metadata` package; examples live under [examples/](examples/) and integration coverage lives in the separate module under [test/integration/](test/integration/).
- Link to existing docs instead of copying them: start with [README.md](README.md) for setup and usage, and [CONTRIBUTING.md](CONTRIBUTING.md) for contribution expectations.

## Commands Agents Should Use

- Unit tests: `make unit-test` or `go test -v ./`
- Vet: `go vet ./...`
- Lint: `make lint` (local `golangci-lint`)
- Format: `make fmt` (`gofumpt -w -l .`) or `make fix-lint` for formatter plus linter fixes
- Dependency hygiene: `go mod tidy` followed by checking for a clean diff

## Live E2E Tests

- Run only when requested. On an existing Linode, `make e2e-local` still makes live API calls. It requires [LINODE_TOKEN](test/integration/helper_test.go) and `go-junit-report` for the [JUnit report](test/integration/Makefile).
- Remote E2E requires `make test-deps`, `LINODE_TOKEN`, and an SSH public key. `make e2e` provisions or reuses a billable Linode. Cleanup controls deletion, not provisioning, and defaults to **false** in the [Makefile](Makefile).
- Before every remote run, check the cached runner ID, confirm ownership and permission to reuse any existing instance, and review which files will be copied. The [playbook](hack/run-e2e.yml) installs packages, syncs files, and writes a temporary token even when cleanup is off.
- Use `make e2e CLEANUP_TEST_LINODE_INSTANCE=true` only with separate approval to delete the runner. Verify temporary token removal and instance cleanup, and report any retained resources.

## Code Conventions

- Follow the existing functional-option pattern: `ClientOption`, `TokenOption`, and `WatcherOption` mutate private config structs.
- Public client methods should accept `context.Context`; tests and examples use `context.Background()` at call sites.
- Endpoint files are organized by resource: [instance.go](instance.go), [network.go](network.go), [token.go](token.go), [userdata.go](userdata.go), and [sshkeys.go](sshkeys.go).
- Watchers are thin resource-specific facades over the generic polling implementation in [watcher_generic.go](watcher_generic.go). Preserve channel semantics: `Updates` and `Errors` are exposed channels, `Start` blocks until cancellation, and `Close` signals the poller.
- The HTTP layer uses `resty`; keep client setup and token refresh behavior centralized in [client.go](client.go).
- Use the Go version and toolchain declared in [go.mod](go.mod) for development tasks.

## Testing Notes

- Unit tests are co-located with root package files and should not require live Linode infrastructure.
- Integration tests use their own module in [test/integration/go.mod](test/integration/go.mod) with a local replace back to this repo.
- Prefer `httpmock`/test helpers for API behavior in tests unless the change specifically targets live metadata behavior.

## CI And Review Gotchas

- CI runs lint, `go vet ./...`, `go mod tidy`, then fails if the working tree changes.
- PR titles are checked in [.github/workflows/validate-pr-title.yml](.github/workflows/validate-pr-title.yml); non-exempt PRs need a `TPT-1234:`-style prefix.
- The linter config in [.golangci.yml](.golangci.yml) enables `gosec` and formatters `gofumpt`/`goimports`, with examples excluded from formatter and linter paths.
