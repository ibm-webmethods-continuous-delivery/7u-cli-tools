# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased] - ibmdocs

### Added
- **`ibmdocs product` (alias `p`)** — IBM product discovery on `https://www.ibm.com/products` (PRD §5.11, §7.5, §10.5, §17.5):
  - `product search`, `suggest`, `ai-summary`, `get`, `catalog`; `search --json`/`--url-only`, `get --stdout`/`--json`/`--refresh`.
  - `product get <slug-or-url>` exports clean Markdown to `<data>/kb/products/<slug>.md` (slugs are validated; nested slugs supported) and caches the raw page under `cache/products/` (honours `--cache-ttl`).
  - DOM-based parsing with `golang.org/x/net/html` (now a direct dependency); shared pacing, 429 retry, `requests.log` (`command: "product"`), `--http-debug`, proxy and TLS options.
  - `--products-base-url` / `IBMDOCS_PRODUCTS_BASE_URL` to override the ibm.com base URL.
- **`ibmdocs community` (aliases `c`, `comm`)** — IBM Community peer discussions, Q&A and blogs on `https://community.ibm.com` (PRD §5.12, §7.6, §10.6, §17.6):
  - `community search <query>` (`--type`, `--page`, `--sort relevance|date`, `--json`, `--url-only`), `get <slug-or-url>` (discussion or question with all replies), `blog <url-or-path>`, `group <slug-or-key>` (`--limit`).
  - `get`/`blog` write Markdown to `<data>/kb/community/{discussions,blogs}/` and cache the raw page under `cache/community/` (honours `--cache-ttl`, `--refresh`; wrong-kind and error pages are never cached).
  - `--community-base-url` / `IBMDOCS_COMMUNITY_BASE_URL` to override the community.ibm.com base URL.
  - Shared HTTP core with `product` (`newHTTPClient`): pacing, 429 retry, `requests.log`, `--http-debug`, proxy and TLS options.
  - `community library <slug-or-url>` (`--download`, `--stdout`, `--json`, `--refresh`) fetches a library entry (`/viewdocument/`) to `<data>/kb/community/library/<slug>.md` with title, author, date, hashtags, description and the attachment list. `--download` saves the attachments to `<data>/kb/community/files/<slug>/` (PRD §5.12.5, §7.6).
  - `community search` gets `--require <text>` (repeatable), `--group <text>` and `--pages N` (1-10). Hits of the same URL are reported once, and every hit gets an absolute `addedDate` (`addedApprox` when calculated from "N days ago") (PRD §5.12.1).
  - `community get` and `community blog` name the right command when given a URL of another kind.
- `kb/INDEX.md` lists the fetched product overviews and community pages (including library entries); `kb/community/INDEX.md` is generated.
- `ibmdocs` agent skill: product discovery and community troubleshooting workflows.

### Fixed
- `build-kb` no longer fails with "walk cache" when `cache/content` does not exist yet.

### Notes
- `kb/products/` and `kb/community/` are skipped by `build-kb` index generation and by `trim`.
- IBM Community search cannot filter server-side, so `--type`, `--require` and `--group` filter the fetched pages (10 hits each).
- Library attachments are stored as downloaded; they are not converted to text and not indexed.
- IBM Community blogs are addressed by author and date; `community blog` needs the URL or `author/yyyy/mm/dd/slug`.
- Community content is user generated; cite author, date and link, and prefer official documentation on conflict.
- IBM serves only page sizes 10, 20 and 30 for `product search --size`.

## [Unreleased] - archictl

### Added
- **`archictl` commands** (`code/archictl`), ported from the `ArhiYamlFiles` Python spike and checked against its golden data:
  - Conversion: `split`, `join`, `roundtrip`.
  - Queries: `find`, `show`, `orphans`, `unused`, `validate` (all with `--json`).
  - Edits: `add`, `connect`, `rename`, `delete`, `add-to-view` (atomic, validated, advisory lock, `--out`).
  - Embedded Archi relationship legality tables; exact port of Python `difflib.get_close_matches` for "did you mean".
  - `ARCHICTL_VERBOSE`, `ARCHICTL_NO_COLOR`, `ARCHICTL_JSON` environment fallbacks; `--verbose` logging via `log/slog`.
- `make check-no-network` (scoped to `OFFLINE_TOOLS`, currently `archictl`).
- `code/archictl/PRODUCT_REQUIREMENTS.md` §20: requirements re-evaluated for the monorepo, status and remaining gaps.

### Changed
- `code/archictl` PRD, `docs/FORMAT.md` and `SKILL.md` normalised to LF and aligned with the monorepo layout.

## [ibmdocs/v0.0.7, archictl/v0.0.1] - 2026-11-04

### Added
- **Monorepo Architecture (`7u-cli-tools`)**:
  - Restructured repository to host multiple independent Go CLI tools under `code/<tool>/`.
  - Added universal `build/Dockerfile.tool` building scratch images containing static binaries, CA certificates, and `/SKILL.md`.
  - Added root `docker-compose.yml`, `Makefile`, and `go.work` managing multi-tool builds, tests, linting, and dev environments.
  - Added `.devcontainer` configuration.
- **`archictl` Tool (`code/archictl`)**:
  - Added Archi model CLI tool scaffold for deterministic, token-cheap editing of `.archimate` models by AI agents.
  - Implemented `version` command and test suite with golden dataset validation.
  - Added `SKILL.md` for AI agent consumption.

### Changed
- **`ibmdocs` Tool (`code/ibmdocs`)**:
  - Migrated `ibmdocs` into `code/ibmdocs/`.
  - Updated Go module path to `github.com/ibm-webmethods-continuous-delivery/7u-cli-tools/code/ibmdocs`.
  - Maintained full test suite and rate limiting / proxy capabilities.

---

## [v0.0.5] - 2026-10-14

### Security
- **stdlib CVE remediation**: Bumped minimum Go toolchain to `1.26.9` in `go.mod` and added `apk upgrade --no-cache` before `apk add go` in the builder stage of `Dockerfile`. This ensures the Alpine package index provides Go ≥ 1.26.9, resolving all 13 stdlib CVEs reported by Trivy (3× HIGH, 5× MEDIUM, 1× LOW, 4× UNKNOWN) present in the v0.0.4 image which was built with Go 1.26.8.

### Changed
- `go.mod`: `go 1.26.0` → `go 1.26.9`
- `Dockerfile`: builder `RUN apk add` now preceded by `apk upgrade --no-cache` to pull the latest patched Alpine packages at build time.

---

## [v0.0.4] - 2026-10-14

### Added
- **Deterministic Canonical URL Resolution (`source_url`)**:
  - Implemented `ResolveSourceURL` in `ibmdocs.Client` to resolve verified IBM Docs browser URLs via product-scoped Search API queries.
  - Added `source_url` to cache entries (`cache.ContentEntry`) and Markdown frontmatter.
  - Implemented `findBySlugExact` / `ResolveHrefBySlug` to map real browser `?topic=` slugs back to exact TOC nodes.
  - Added `BrowserURLFromFrontmatter` helper prioritizing verified `source_url`.
- **Adaptive HTTP 429 Rate Limiting & Backoff**:
  - Automatic retry loop for `HTTP 429 Too Many Requests` (up to 3 retries, exponential backoff starting at 2s up to 30s cap, honoring `Retry-After` headers).
  - **Adaptive Sticky Delay ("Ratchet" Effect)**: Ratchets active inter-request delay up to $\max(\text{current\_delay} \times 2, 1000\text{ms})$ for the entire session upon encountering a 429 response.
  - **Centralized Rate Pacing**: Moved rate pacing directly into `ibmdocs.Client.do()`, uniformly pacing all outbound HTTP calls (TOC, Content, Search, pagination) while keeping local cache hits instantaneous.
  - **Negative Search Caching**: Memoizes search misses in-memory during crawls to suppress duplicate Search API calls.
  - **Static Asset Skipping**: Added `IsStaticAsset` helper to skip Search API queries for specs (`.yaml`, `.yml`, `.json`), images, and binary files.
  - **Unsuppressed Rate Limit Diagnostics**: Structured `[RATE LIMIT]` stderr output reporting retried vs. throttled request counts (never suppressed by `--quiet` or `--json`).
- **Agent Skill Guidelines**:
  - Added rate limiting interrupt/pause protocol and canonical URL citation rules in `SKILL.md`.
- **Documentation**:
  - Added `docs/ToolComparison.md` comparing `ibmdocs` with generic doc scrapers.
  - Updated `PRODUCT_REQUIREMENTS.md` with rate limit backoff policies and deterministic URL requirements.

### Changed
- Refactored `fetcher.Walker` to delegate all network pacing to `ibmdocs.Client`.
- Updated `Makefile` `build-all` target to ensure `deps` are checked first.
- Cleaned and updated `go.mod` / `go.sum` dependencies.

### Deprecated
- Hand-constructed `?topic=` slug generation via `kb.BrowserURL` (IBM Docs slugs are non-derivable and redirect on mismatch; `source_url` must be used instead).

---

## [v0.0.3] - 2026-10-05

### Added
- Cross-platform release targets (`linux-amd64`, `linux-arm64`, `darwin-amd64`, `darwin-arm64`, `windows-amd64`).
- Noise reduction filters for HTML-to-Markdown conversion.
- `trim` subcommand for context budget management.
- Request logging to `requests.log`.

---

## [v0.0.2] - 2026-10-04

### Added
- Initial batch crawling via `fetch-file`.
- Search command (`ibmdocs search`) with version deduplication.
- Cache TTL management and index tracking.

---

## [v0.0.1] - 2026-10-02

### Added
- Initial release with basic `fetch` and `build-kb` commands.
