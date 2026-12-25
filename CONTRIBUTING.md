# Contributing to escope

escope ships a Go CLI and an embedded web dashboard. Both use the same Elasticsearch services and diagnostic calculations.

## Table of Contents

- [Code of Conduct](#code-of-conduct)
- [Getting Started](#getting-started)
- [Development Workflow](#development-workflow)
- [Pull Request Process](#pull-request-process)
- [Coding Standards](#coding-standards)
- [Testing](#testing)
- [Documentation](#documentation)
- [Release Process](#release-process)
- [Getting Help](#getting-help)
- [Recognition](#recognition)

## Code of Conduct

Give specific, constructive feedback. Keep private data out of public discussions, logs and screenshots.

## Getting Started

### Prerequisites

- Git and Go 1.26 or later. The repository specifies Go 1.26.12.
- Node.js 24.15 or newer in the 24.x series and npm for dashboard tests. The first run installs the locked jsdom development dependencies in `internal/webui`.
- Make for the shortcuts below and golangci-lint v2 for `make lint`.
- Docker Compose with inline config support for the optional two-cluster environment. The automated end-to-end suite uses Compose's `!override` tag, Python 3.12, Playwright and Pexpect on Linux.

### Setting Up Development Environment

Fork the repository and replace `your-username` with your account.

```bash
git clone https://github.com/your-username/escope.git
cd escope
git remote add upstream https://github.com/mertbahardogan/escope.git
go mod download
make build
./escope --help
```

`make build` embeds the files in `internal/webui/static`. Rebuild and restart `./escope web` after editing those files. There is no separate frontend build.

## Development Workflow

### 1. Create a Feature Branch

Start from an up-to-date checkout. Common branch prefixes include `feat/`, `fix/`, `docs/`, `refactor/`, `test/` and `chore/`.

```bash
git switch -c feat/your-feature-name
```

### 2. Make Your Changes

Keep the change focused. Use existing constants, connection handling and output formatters. Add regression cases for any bugs you fix. For shared diagnostics, check the CLI and the dashboard against the same sample.

### 3. Test Your Changes

```bash
make fmt
make test
make test-commands
go vet ./...
make lint
```

`make test` runs the Go and JavaScript tests. `make test-commands` builds the binary and checks CLI help without contacting a cluster or changing local settings. See [Testing](#testing) for live checks.

### 4. Commit Your Changes

Review the diff and stage only the files relevant to the change. Use a short commit subject with a prefix such as `feat:`, `fix:`, `docs:`, `test:`, `refactor:`, `style:` or `chore:`.

```bash
git diff --check
git diff --cached
git commit -m "feat: group recurring searches by query pattern"
```

### 5. Push and Create Pull Request

```bash
git push -u origin feat/your-feature-name
```

Open a pull request against `main`.

## Pull Request Process

### Before Submitting

Run the checks above and exercise affected commands against a test cluster. Review any changes to saved settings, exported data and recording compatibility.

### Pull Request Template

Describe the problem, the change and the verification performed. Include screenshots for dashboard changes and migration steps for breaking changes. Remove credentials, private cluster details and search values from examples.

### PR Checklist

- [ ] Reviewed the diff and formatted the changed code.
- [ ] Ran `make test` and `make test-commands`.
- [ ] Checked the affected behavior against Elasticsearch.
- [ ] Updated CLI help, examples and the command reference.
- [ ] Included tests for the affected failure cases.

### Review Process

CI runs the build, tests and CLI help checks. Maintainers review behavior, tests and documentation before approving a merge.

## Coding Standards

### Go Code Style

Use short, focused functions and descriptive names. Follow [AGENTS.md](AGENTS.md) for project conventions. New user-facing Cobra commands include `Short`, `Long` and `Example`. Use `internal/ui` for tabular CLI output.

### Project Structure

| Location | Responsibility |
| --- | --- |
| `cmd/` | Cobra commands, flags and selection of output formats |
| `internal/config` and `internal/connection` | Saved hosts, per-URL sessions and shared connection handling |
| `internal/elastic` and `internal/services` | Elasticsearch requests and typed results |
| `internal/monitor` | Snapshots, history, query grouping, pressure and forecasts |
| `internal/calculator` | Shard allocation, vector sizing and capacity models |
| `internal/record` | Background sampling, log format and offline replay |
| `internal/ui` | CLI tables, charts and interactive calculator |
| `internal/webui` | HTTP handlers, embedded browser modules and frontend tests |
| `compose.yaml` and `scripts/sample_traffic.py` | Local test clusters and workload |

### Error Handling

Return actionable errors and preserve partial results when an endpoint fails. Keep unavailable measurements distinct from zero. Use Elasticsearch endpoints for cluster telemetry. Test missing permissions, restarts, counter resets and interrupted captures where relevant.

## Testing

### Command Testing

Run individual suites when working on one part of the application.

```bash
make test-go
make test-web
make test-coverage
./escope cluster history --help
./escope record recurring-queries --help
```

`make test-coverage` runs both coverage checks. Each suite must reach 80% independently. The Docker and Chromium tests run separately and do not contribute to either number.

- `make test-go-coverage` runs the offline Go suite with race detection. It instruments all project packages with `-coverpkg=./...` so command tests count the service and rendering code they exercise. Use `coverage.html` for source lines, `coverage.txt` for functions and `coverage.out` for Go tooling.
- `make test-web` measures line coverage in `internal/webui/static/*.js` with the Node test runner and writes `build/web-coverage.info` in LCOV format. DOM tests use jsdom and simulated API replies. The compiled dashboard has no npm runtime dependencies.

The command tests use the Elasticsearch responses in `testdata/cluster.json` and a temporary home directory. The upgrade test substitutes the release endpoint and installer to avoid network access and changes to the developer's Go installation.

Add command help checks to `make test-commands`. Keep interactive sessions, credential access, upgrades and changes to recorder or calculator state out of the smoke tests.

### End-to-End Testing

Start Docker and run these commands from the repository root. The Chromium installer can request administrator privileges for system libraries.

```bash
python3 -m venv build/e2e-venv
. build/e2e-venv/bin/activate
python3 -m pip install -r tests/e2e/requirements.txt
python3 -m playwright install --with-deps --only-shell chromium
make test-e2e
```

Each run builds escope and starts two Elasticsearch clusters with two nodes each. They use a unique Compose project and random loopback ports. Allow about 4.5 GiB of container memory plus room for Chromium and Docker. Each test uses a temporary home directory for aliases, sessions and recordings. Teardown removes the test containers, networks and volumes.

The suite exercises fleet navigation, incident drilldowns, metrics, history exports and all dashboard tools. It tests CLI diagnostics, index and shard commands, analyzer and term queries, recording and replay, connection management and shared calculator settings. Pexpect drives the interactive calculator and live index monitor.

One scenario requests an extra replica, follows the allocation warning to its index and verifies recovery. Another holds two real searches open until an index refresh so the CLI, recorder and dashboard can observe the same query pattern across nodes. A zero CPU threshold keeps this independent of runner load.

Check `build/e2e/` for Elasticsearch logs and, on browser failures, a screenshot and Playwright trace. Open a trace with `python3 -m playwright show-trace path/to/trace.zip`.

GitHub Actions runs the checks on pull requests to `main`, the merge queue and pushes to `main`. It also supports manual runs. CI verifies Go modules, runs unit tests, checks CLI help and runs static analysis. Separate `govulncheck` scans cover reachable code and the module dependency graph. CI also audits the dashboard test dependencies. The end-to-end suite starts after both unit jobs pass. Coverage reports and failure diagnostics are available as workflow artifacts for seven days.

### Manual Testing

The [dashboard setup](README.md#web-dashboard) describes the two local clusters. After starting them, use a direct connection to leave saved aliases unchanged.

```bash
docker compose up -d --wait
docker compose up -d traffic
./escope cluster ping --host http://localhost:19201
./escope cluster history --host http://localhost:19201 --metric recurring-queries --group-by pattern --min-cpu 0 --samples 30 --interval 1s
./escope web --host http://localhost:19201
```

Compare **Tools → Recurring queries** in **Exact query** and **Query pattern** modes. Set the CPU threshold to zero during a quiet test. Expand a group, open a node and timestamp, then reload. Verify that the URL restores the selected pattern and CPU sample. Check keyboard navigation and narrow screens.

Stop the local environment with `docker compose --profile sample down`. The named data volumes remain available.

### Test Data

The workload writes to dedicated sample indices. It checks cluster names, index metadata and free disk space before writing. Use test clusters only.

Use deterministic fixtures for frequency assertions. Live polling can miss short searches. Cover different search values, filters and dates, different main fields, a request spanning nodes, unavailable tasks and older recordings. Assert that raw search bodies and literal search terms are absent from stored query summaries.

## Documentation

### README Updates

Keep the command reference, examples and feature descriptions in [README.md](README.md) aligned with the binary. Document defaults, units, required permissions, data retention and the limits of estimates.

### Code Documentation

Keep user-facing help and project documentation in English. Describe persistence in the command’s long help, including the storage location and how sessions are keyed. Use examples that can be checked against the local clusters.

## Release Process

### Version Bumping

Use patch versions for fixes, minor versions for compatible features and major versions for breaking changes. A pushed tag runs the same CI workflow. Only the publishing job receives write access, and it runs GoReleaser after every check passes.

### Release Checklist

- [ ] Verify the build, tests, CLI help and documentation.
- [ ] Run `actionlint` and `goreleaser check` after workflow or release configuration changes.
- [ ] Review the release notes and any migration steps.
- [ ] Confirm the intended version and commit before publishing a tag.

## Getting Help

Use [GitHub Issues](https://github.com/mertbahardogan/escope/issues) for reproducible bugs and feature requests. Include versions, expected behavior and a sanitized reproduction. Contact maintainers privately about sensitive issues.

## Recognition

Release notes can credit contributors and link to their pull requests.
