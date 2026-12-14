# Product Requirements — IBM Documentation, Products & Community Fetcher CLI (`ibmdocs`)

**Version:** 0.3.0
**Status:** Requirements (Incremented with IBM Community Discussion, Q&A & Blog Fetching)
**Source spikes:** `1c-spike-ibm-doc-fetcher`, `spike-ibm-products-info-fetching`, `spike-ibm-community-fetching`

---

## 1. Purpose

`ibmdocs` is a portable, statically-linked command-line tool that fetches IBM technical documentation, IBM product catalog information, and IBM Community peer discussions/blogs from public IBM endpoints, caches it locally, and exports it as agent-ready Markdown. It is designed to be used directly by human operators and by AI agents as a deterministic, dependency-free knowledge retrieval tool.

In addition to deep technical documentation (`ibm.com/docs`) and product discovery (`ibm.com/products`), `ibmdocs` supports searching and extracting real-world troubleshooting advice, practitioner discussions, Q&A solutions, and expert blogs from IBM Community (`https://community.ibm.com`).

The tool is **not** an MCP server and has no runtime service component. It is a batch CLI — run it, get files, done.

---

## 2. Non-Goals (Explicit Out of Scope)

- **Raw URL fetching** is out of scope. Fetching arbitrary non-IBM-Docs URLs (e.g., GitHub READMEs, OpenAPI specs) is excluded. Operators can use `curl` for those.
- No MCP protocol, no HTTP server, no daemon mode.
- No authentication against IBM APIs (all target endpoints are public, no-auth).
- No vector embedding or indexing (that belongs to the downstream RAG layer).

---

## 3. Platform and Deployment Requirements

### 3.1 Cross-Platform Binary

| Platform | Architecture | Required |
|---|---|---|
| Linux | x86_64 (amd64) | ✅ |
| Linux | ARM64 (aarch64) | ✅ |
| macOS | Apple Silicon (arm64) | ✅ |
| macOS | Intel (amd64) | ✅ |
| Windows | x86_64 | ✅ |

The binary MUST be **fully statically linked**:
- No dependency on OS-provided `libc`, `libssl`, `libxml`, or any shared library.
- On Linux: compile against `musl` libc (via `CGO_ENABLED=0`) to produce a binary that runs on any Linux kernel ≥ 4.x regardless of distro.
- TLS MUST be handled by Go's built-in TLS stack. No OpenSSL linkage.

### 3.2 Container Delivery (Preferred)

The preferred production delivery form is a `FROM scratch` container image:

- Base: `scratch` (no OS layer, no shell, no distro).
- Contents: the `ibmdocs` binary + `/etc/ssl/certs/ca-certificates.crt` (required for HTTPS).
- Multi-arch image: a single manifest MUST support both `linux/amd64` and `linux/arm64`.
- The image is built via a two-stage Dockerfile: `golang:*-alpine` builder → `scratch` final.
- No Alpine shell or package manager is present in the final image.

### 3.3 Binary Release via GitHub Releases

Pre-built binaries for all supported platform/architecture combinations (§3.1) are published to **GitHub Releases** on every tagged version. This is the primary distribution channel for direct binary use on macOS, Windows, and Linux.

- Each release MUST include binaries for all five targets (see §3.1), named `ibmdocs-<os>-<arch>[.exe]`.
- Each release MUST include a `checksums.txt` (SHA-256) so users can verify downloads.
- The container image and the GitHub Release binaries are produced by the same CI pipeline from the same commit.
- The data folder (see §4) is the only external dependency at runtime — no installer is required.

---

## 4. Data Folder

The CLI MUST accept a `--data` flag (or `-d` shorthand) pointing to a local directory. This is the single root for all persistent state.

**Required sub-structure:**

```
<data>/
  cache/          # Raw API responses, keyed by product + topic, catalog queries, or community content
    toc/          # TOC responses, one per product key
    content/      # Content responses ({href, product_key, source_url, html}), one per topic href
    products/     # Raw Product catalog responses (model.json, search HTML, product HTML)
    community/    # Raw Higher Logic community responses (search HTML/JSON, thread HTML, blog HTML)
  kb/             # Agent-ready Markdown exports
    <product-key>/# Technical documentation topics
      <topic>/
        en.md
      INDEX.md
    products/     # Product overview and specification Markdown exports
      <slug>.md   # Clean Markdown for a product (e.g. webmethods-integration.md)
    community/    # Community discussions, Q&A, and blog Markdown exports
      discussions/# Threaded discussion and Q&A Markdown files
        <slug>.md # Discussion/question with questioner & chronological replies
      blogs/      # Community blog Markdown files
        <slug>.md # Standalone blog post
      INDEX.md    # Index of fetched community topics and discussions
    INDEX.md      # Top-level index across all products, documentation, and community knowledge
  index.json      # Fetch index: URL → { fetched_at, depth, topics_count, status }
  debug/          # HTTP traffic dumps (written only when --http-debug is active)
    <YYYYMMDD-HHMMSS>-<method>-<sanitised-url>.req.txt
    <YYYYMMDD-HHMMSS>-<method>-<sanitised-url>.res.txt
  requests.log    # Append-only JSON Lines log of every outbound HTTP request URL
```

- **Data folder resolution.** If `--data` is supplied it always wins. Otherwise the tool MUST resolve the data folder with the first matching rule below:
  1. `$IWCD_IBMDOCS_DATA_FOLDER` is set and non-empty → use its value as is.
  2. `$XDG_CACHE_HOME` is set and non-empty → `$XDG_CACHE_HOME/ibmdocs-data`.
  3. `~/.cache/ibmdocs-data` exists as a directory, or can be created (`mkdir -p`) → use it.
  4. Otherwise (no resolvable home directory, or creation failed) → `./ibmdocs-data` in the current working directory.
- The resolved folder is created if it does not exist. Resolution happens only when a command that uses the data folder executes (not at process start), so `version`, `help` and shell completion have no filesystem side effects. Rule 3 is the only rule that touches the filesystem during resolution.
- **Debug logging.** Whenever there is a risk of operational confusion, the tool MUST log it at debug level (`--verbose`) on stderr: the resolved folder and the rule that selected it, an ignored non-absolute `$XDG_CACHE_HOME`, an unavailable home directory, a failed creation of `~/.cache/ibmdocs-data`, and the final fallback to `./ibmdocs-data`.
- **Discoverability.** `ibmdocs data-dir` (§5.10) prints the resolved folder, so callers (notably agents) that do not pass `--data` can locate `<data>/kb/`.
- **Version control.** The default locations are per-user caches and are NOT meant to be committed. A project that wants its knowledge base in version control MUST set `IWCD_IBMDOCS_DATA_FOLDER` (or pass `--data`) to a folder inside the repository.
- **Containers:** the `FROM scratch` image (§3.2) has no shell, no `$HOME` and no writable `~/.cache`, so rules 2–4 are not usable there. The image therefore MUST set `ENV IWCD_IBMDOCS_DATA_FOLDER=/data`, and running the container SHOULD mount a volume on it (e.g. `-v "$PWD/ibmdocs-data:/data"`); without a mount the data is lost with the container. Override with `-e IWCD_IBMDOCS_DATA_FOLDER=<path>` or `--data`, which still takes precedence.
- The `cache/`, `kb/`, and `debug/` subdirectories are created automatically on first use.
- The data folder content is designed to be committable to version control if desired (JSON + Markdown, no binary blobs), subject to the note above.
- The `requests.log` file is **NOT** committed to git by default (add `<data>/requests.log` to `.gitignore` in project scaffolding).

---

## 5. Command Reference

All commands follow the Cobra subcommand pattern:

```
ibmdocs [global flags] <command> [flags] [args]
```

### 5.1 Global Flags

| Flag | Default | Description |
|---|---|---|
| `--data`, `-d` | resolved per §4 (env `IWCD_IBMDOCS_DATA_FOLDER` → `$XDG_CACHE_HOME/ibmdocs-data` → `~/.cache/ibmdocs-data` → `./ibmdocs-data`) | Path to the data folder (§4) |
| `--lang` | `en` | Language code for IBM Docs API requests (see §17 for supported values) |
| `--verbose`, `-v` | false | Enable debug-level logging to stderr |
| `--no-color` | false | Disable ANSI colour in terminal output |
| `--http-debug` | false | Dump every HTTP request and response to `<data>/debug/` (see §18) |

---

### 5.2 `fetch` — Fetch a single IBM Docs URL

```
ibmdocs fetch <URL> [flags]
```

Fetches the IBM documentation topic identified by a standard IBM Docs browser URL.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--recursive`, `-r` | false | Follow child topics in the TOC |
| `--depth`, `-D` | `3` | Maximum recursion depth (ignored when `--recursive` is not set) |
| `--refresh` | false | Ignore cache and re-fetch even if a valid cached entry exists |
| `--json` | false | Print a JSON summary of fetched topics to stdout |
| `--quiet`, `-q` | false | Suppress progress output; only print errors |

**Behaviour without `--recursive`:** fetches the single topic identified by the URL. Writes content to cache and exports Markdown to `kb/`. Prints the extracted Markdown to stdout unless `--quiet` is set.

**Behaviour with `--recursive`:** fetches the root topic, then walks the TOC tree depth-first up to `--depth` levels. At each level, at most `MAX_TOPICS_PER_LEVEL` children are followed (see §8.1).

**Rate limiting behaviour:** when the CDN or Search API returns HTTP 429, the client retries with exponential backoff (up to 3 retries, respecting `Retry-After`). If requests remain throttled after retries, a `[RATE LIMIT]` notice is printed to stderr, the failed count increments, and the fetch status is marked as partial in `index.json`.

**Exit codes:**
- `0` — all requested topics fetched successfully
- `1` — one or more topics failed (or throttled via 429); partial results may exist in cache
- `2` — fatal error (URL parse failure, network unreachable, bad flags)

---

### 5.3 `fetch-file` — Batch fetch from a URL manifest file

```
ibmdocs fetch-file <manifest-file> [flags]
```

Reads a plain-text file of IBM Docs URLs (one per line) and fetches each with recursion.

**Manifest file format:**

```
# IBM Integration SaaS — platform administration
https://www.ibm.com/docs/en/integration-saas-lib/integration-saas/saas?topic=ipaas-admin

# webMethods Integration public APIs
https://www.ibm.com/docs/en/wm-integration-ipaas?topic=references-public-apis
```

- Lines beginning with `#` (with optional leading whitespace) are comments and are skipped.
- Blank lines are skipped.
- Inline comments (after a URL on the same line) are NOT supported; the full line after trimming is treated as a URL.

**Flags:** same as `fetch` except `--recursive` is always enabled and cannot be disabled (batch mode always recurses).

| Flag | Default | Description |
|---|---|---|
| `--depth`, `-D` | `3` | Recursion depth applied to all URLs in the file |
| `--refresh` | false | Ignore cache for all URLs |
| `--json` | false | Print a JSON summary of all fetches to stdout |
| `--quiet`, `-q` | false | Suppress per-URL progress; print only the final summary |
| `--fail-fast` | false | Stop on the first fetch failure instead of continuing |

---

### 5.4 `refresh` — Refresh stale cache entries

```
ibmdocs refresh [flags]
```

Scans `index.json` and re-fetches all entries whose `fetched_at` timestamp is older than the given threshold.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--older-than`, `-o` | `7` | Re-fetch entries older than this many days |
| `--depth`, `-D` | (stored depth) | Override the recursion depth used during the original fetch |
| `--dry-run` | false | Print what would be re-fetched without making any network requests |
| `--json` | false | Print a JSON summary of refresh results |

**Behaviour:** uses the stored `depth` from `index.json` for each entry unless `--depth` overrides it. Processes entries in the order they appear in `index.json` (i.e., insertion order — most recently added last).

---

### 5.5 `build-kb` — Export cache to agent-ready Markdown

```
ibmdocs build-kb [flags]
```

Transforms all entries in `cache/content/` into structured Markdown files under `kb/`, applying YAML frontmatter and updating the product INDEX files. Idempotent — safe to re-run.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--index-only` | false | Skip Markdown export; only rebuild INDEX.md files from existing `kb/` content |
| `--dry-run` | false | Print what would be written without writing any files |
| `--product` | (all) | Limit processing to a specific product key (e.g. `wm-integration-ipaas`) |

**Frontmatter fields extracted per topic** (when detectable):

```yaml
---
product: "wm-integration-ipaas"
topic: "wmint_public_apis"
source_url: "https://www.ibm.com/docs/en/wm-integration-ipaas?topic=wmint-public-apis"
last_updated: "2024-11-01"
http_methods:
  - "GET"
  - "POST"
api_paths:
  - "/apis/v1/rest/workflows"
auth:
  - "x-instance-api-key"
  - "Bearer"
requires_admin: true
stub: false
---
```

Thin topics (content below `MIN_CONTENT_CHARS` threshold, see §8.1) are flagged with `stub: true` and merged into a `_stubs_merged.md` file per product.

---

### 5.6 `list` — List cached entries

```
ibmdocs list [flags]
```

Prints a human-readable or JSON table of all entries in `index.json`.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--json` | false | Output as JSON array |
| `--stale` | false | Show only entries older than `--older-than` days |
| `--older-than` | `7` | Age threshold in days used with `--stale` |
| `--product` | (all) | Filter by product key |

---

### 5.7 `trim` — Trim KB to fit agent context constraints

```
ibmdocs trim [flags]
```

Removes low-value content from the `kb/` directory to keep total Markdown size within a target budget. Operates on the **KB only** — the `cache/` directory is never modified by `trim`, so the KB can be rebuilt in full at any time via `build-kb`.

**Trim criteria (applied in order, stopping when the budget is met):**

1. **Stubs** — topics flagged `stub: true` in frontmatter (below `MIN_CONTENT_CHARS`). These are always the first to go; they add noise without content.
2. **Oldest entries** — topics whose cache entry is oldest by `fetched_at`, on the assumption that stale content is less relevant.
3. **Smallest substantive topics** — topics above the stub threshold but still the smallest by character count. Removed last as they may still carry useful content.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--max-kb-size` | `0` | Target maximum total size of `kb/` in kilobytes. `0` means no size budget; use with `--stubs-only` or `--product` instead. |
| `--stubs-only` | false | Remove only stub topics, regardless of size budget |
| `--product` | (all) | Restrict trimming to a single product key |
| `--dry-run` | false | Print what would be removed without deleting anything |
| `--json` | false | Output a JSON summary of removed files and bytes freed |

**Safety constraints:**
- `trim` never removes `INDEX.md` files.
- `trim` never touches `cache/`.
- `trim` requires `--dry-run` to be explicitly passed before any destructive run where `--max-kb-size` would remove non-stub content (i.e., it always suggests `--dry-run` first in its output).
- Running `build-kb` after `trim` fully restores the KB from cache.

> **Design rationale:** The primary agent use case is feeding the `kb/` tree to an LLM context window or a RAG loader. Both have hard size ceilings. `trim` provides a deterministic, reproducible way to fit the KB into those ceilings without touching the authoritative cache. The operator or agent can always `build-kb` to restore.

---

### 5.8 `search` — Search IBM Docs by keyword

```
ibmdocs search <query> [flags]
```

Performs a full-text search across all IBM product documentation using the IBM Docs Search API, returning ranked topics with their product keys and direct IBM Docs URLs. This is a **network operation** (no local index required).

**⚠️ Authentication constraint (discovered during spike exercise):** The primary search endpoint `https://www.ibm.com/docs/api/v1/search` is the browser-facing proxy. HAR analysis confirms it requires active browser session cookies — specifically `cf_clearance` (Cloudflare bot challenge), `connect.sid` (IBM Docs session), `SESSION_COLLATE_COOKIE`, and `_abck` — to return results from a headless HTTP client. A statically-linked CLI binary cannot satisfy these cookie requirements without a browser.

The CDN-direct endpoint `https://1.www.s81c.com/docs/api/v1/search` was confirmed to respond without cookies in spike testing and returns the same response schema. **The `search` command MUST use `1.www.s81c.com` as its search host**, not `www.ibm.com`.

**API used:** `GET https://1.www.s81c.com/docs/api/v1/search?query={query}&lang={lang}&limit={limit}&start={start}` — same CDN host as TOC/Content, same no-auth, same User-Agent/Referer headers.

**Pagination:** `next` = `start + limit`; `previous` = `start - limit` (-1 when on page 0). Both are integer offsets, not cursors. Iterate by setting `start=next` until `next >= hits`.

**Version noise (critical UX finding):** IBM Docs indexes every supported version of a product separately. A search for "Kubecost" returns the same topic (e.g. "Kubecost Metrics") three times — once for v1.x, v2.x, and v3.x — consuming result slots with duplicate content. Measured: 20 results → only 12 unique titles, 8 cross-version duplicates. The `--latest-only` flag addresses this by keeping only the highest-versioned result per unique title per product family.

**⚠️ `product.key` is an internal ID, not the TOC key:** The `product.key` field in search results is the IBM internal product identifier (e.g. `SSXAAZY`, `SSW0JQG_3.0.x`) — **not** the friendly product key used in the TOC API (e.g. `wm-apigateway-ipaas`). Confirmed by testing: every search result shows a mismatch between `product.key` and the path segment in `fullurl`. The `fullurl` field contains the correct IBM Docs browser URL from which the TOC-compatible product key can be extracted (path after `/docs/en/`). The `search` command output and `--url-only` flag MUST be based on `fullurl`, not `product.key`.

**Response fields used per hit:**

| Field | Use |
|---|---|
| `title` | Display title (may contain `<b>` highlight tags — strip before output) |
| `fullurl` | Complete IBM Docs browser URL — use this as the authoritative product URL; extract TOC product key from its path |
| `product.key` | IBM internal identifier — **do not use as TOC API key**; display only |
| `product.label` | Human-readable product name |
| `snippet` | Short excerpt with `<b>` highlights — strip tags before output |
| `productBreadCrumb` | Navigation path showing product family and version |
| `readTime` | Estimated read time in minutes |
| `date` | Last-updated date |

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--limit`, `-n` | `10` | Maximum number of results to return per page |
| `--all` | false | Paginate through all results automatically (up to `hits` total) |
| `--latest-only` | false | Deduplicate cross-version results, keeping only the most recent version per unique title per product |
| `--json` | false | Output as JSON array of result objects |
| `--product` | (none) | Filter results to a specific product key |
| `--url-only` | false | Print only the `fullurl` of each result, one per line (convenient for piping into `ibmdocs fetch-file`) |

---

### 5.9 `version` — Print version information

```
ibmdocs version
```

Prints tool name, version, commit SHA, and build date. No flags.

---

### 5.10 `data-dir` — Print the resolved data folder

```
ibmdocs [--data <path>] data-dir
```

Prints, on stdout and on a single line, the data folder that every other command would use given the same flags and environment (§4). No other output on stdout; with `--verbose` the selecting rule is logged on stderr. No flags of its own.

Like all commands that use the data folder, it may create `~/.cache/ibmdocs-data` (§4 rule 3), so the printed folder is guaranteed to exist unless the resolution fell through to `./ibmdocs-data` or came from `--data` / `$IWCD_IBMDOCS_DATA_FOLDER` (those are printed as given and not created by this command).

---

### 5.11 `product` — IBM Products Catalog and Information Subcommands

The `product` (alias `p`) command group provides direct access to the public IBM product catalog on `https://www.ibm.com/products`, bypassing the heavy browser SPA, tracking scripts, and chat widgets.

#### 5.11.1 `product search` — Search the IBM product catalog

```
ibmdocs product search <query> [flags]
```

Performs a catalog search against the AEM search resource `.search-full.html` selector, returning matching product cards with title, product slug, full URL, summary description, and availability tags (e.g. Free trial, Buy now).

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--page`, `-p` | `1` | Page number |
| `--size`, `-s` | `30` | Number of items per page |
| `--sort` | (none) | Sort key (e.g. `pageviews`, `title.keyword`) |
| `--sort-order` | `asc` | Sort order (`asc` or `desc`) |
| `--json` | false | Output as structured JSON |
| `--url-only` | false | Print only the product URLs |

#### 5.11.2 `product suggest` — Autocomplete search suggestions

```
ibmdocs product suggest <prefix> [flags]
```

Queries the `.search-autocomplete.html` JSON endpoint to return instant keyword suggestions matching the prefix.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--json` | false | Output as JSON string array |

#### 5.11.3 `product ai-summary` — watsonx AI synthesis & product comparison

```
ibmdocs product ai-summary <query> [flags]
```

Fetches the server-side AI synthesis from the `.ai-overview.html` endpoint generated by IBM watsonx. Returns high-level product grouping, "How They Compare" breakdown, and direct links to recommended products.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--json` | false | Output structured JSON with extracted markdown and recommended product links |

#### 5.11.4 `product get` — Fetch product page and export clean Markdown

```
ibmdocs product get <slug-or-url> [flags]
```

Fetches the specified product detail page (e.g. `webmethods-integration` or `https://www.ibm.com/products/webmethods-integration`), extracts Schema.org JSON-LD metadata, leadspace overview, feature sections, client stories, and embedded documentation links, and writes agent-ready clean Markdown to `<data>/kb/products/<slug>.md`.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--stdout` | false | Print Markdown to stdout instead of only writing to `<data>/kb/products/` |
| `--json` | false | Output structured JSON (metadata, sections, docLinks) |
| `--refresh` | false | Force re-fetching even if cached within TTL |

#### 5.11.5 `product catalog` — Fetch catalog metadata and facet taxonomy

```
ibmdocs product catalog [flags]
```

Fetches `.model.json` to inspect total product count, page definitions, facet taxonomies (Categories, Types, Deployment, Industries, Brands), and available sort orders.

---

### 5.12 `community` — IBM Community Subcommands (community.ibm.com)

The `community` (aliases `c`, `comm`) command group provides direct access to peer troubleshooting discussions, practitioner questions and answers, technical blogs, and user group resources on `https://community.ibm.com` (Higher Logic platform).

#### 5.12.1 `community search` — Search community discussions, Q&A, and blogs

```
ibmdocs community search <query> [flags]
```

Performs a full-text search across IBM Community content (discussions, questions, blogs, library entries, and topic groups).

IBM matches loosely (any word, or a related meaning), so a query such as `ActiveTransfer docker` also returns unrelated posts. IBM offers no server-side filters either. `--type`, `--require` and `--group` therefore filter the fetched pages on the client side, and `--pages` walks several result pages in one call.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--type`, `-t` | `all` | Keep only one content type of the fetched pages: `all`, `discussion`, `question`, `blog`, `library` |
| `--require` | none | Keep only hits whose title or snippet contains the text, case-insensitive. Repeatable: all given texts must match |
| `--group` | none | Keep only hits of groups whose name contains the text, case-insensitive (e.g. `integration`) |
| `--page`, `-p` | `1` | First page number (10 hits per page, before filtering) |
| `--pages` | `1` | Number of pages to walk from `--page` (1-10). Stops early after the last page. Results are merged |
| `--sort` | `relevance` | Sort order: `relevance`, `date` (most recent first) |
| `--json` | false | Output structured JSON object (query, total, page, pages, results) |
| `--url-only` | false | Print only matching community URLs |

**Result handling:**
- **De-duplication:** hits with the same URL (fragment removed) are reported once, the first occurrence wins. IBM reports a thread once per matching reply, so the same question could otherwise fill most of a page.
- **Absolute dates:** every hit keeps IBM's text in `added` (e.g. `16 days ago` or `08/12/25`) and gets `addedDate` (`yyyy-mm-dd`). When IBM shows a relative text, `addedDate` is calculated from the current date and `addedApprox` is `true`. The text output prefixes such dates with `~` and keeps the relative text in brackets. Texts in an unknown format get no `addedDate`.

#### 5.12.2 `community get` — Fetch discussion or Q&A thread with all replies

```
ibmdocs community get <slug-or-url> [flags]
```

Fetches the specified discussion or Q&A thread (e.g. `running-into-a-transferd-failure-on-a-particular-system...` or `https://community.ibm.com/community/user/question/...`), extracts the original poster's inquiry, attached logs/metadata, and all chronological replies/answers, and writes agent-ready clean Markdown to `<data>/kb/community/discussions/`. Discussions are written as `<slug>.md` and questions as `question-<slug>.md`, because the same slug can exist as both. A bare slug is tried as a discussion first, then as a question; a URL selects the kind from its path.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--stdout` | false | Print extracted thread Markdown to stdout instead of only writing to `<data>/kb/community/discussions/` |
| `--json` | false | Output structured JSON (metadata, original post, replies array) |
| `--refresh` | false | Force re-fetching even if cached within TTL |

#### 5.12.3 `community blog` — Fetch a community blog post

```
ibmdocs community blog <url-or-path> [flags]
```

Fetches the specified community blog article, extracts the author, publication date and formatted body, and writes agent-ready clean Markdown to `<data>/kb/community/blogs/<yyyy>-<mm>-<dd>-<slug>.md`. IBM addresses blogs by author and date, so a bare slug cannot be resolved: pass the blog URL (`https://community.ibm.com/community/user/blogs/...`) or the path `author/yyyy/mm/dd/slug`, both of which `community search` and `community group` print.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--stdout` | false | Print extracted blog Markdown to stdout instead of only writing to `<data>/kb/community/blogs/` |
| `--json` | false | Output structured JSON |
| `--refresh` | false | Force re-fetching even if cached within TTL |

#### 5.12.4 `community group` — List recent threads in a topic group

```
ibmdocs community group <group-slug-or-key> [flags]
```

Lists recent discussions, questions, and blogs published inside a specific topic group or community hub (e.g. `power-open-source-development`, `aspera`, `informix`). The group is given as a slug, a community key (UUID) or a group URL; the threads and the blogs are listed separately, each limited to `--limit`.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--limit`, `-n` | `15` | Maximum number of recent threads, and of recent blogs, to list (1-100) |
| `--json` | false | Output structured JSON |

#### 5.12.5 `community library` — Fetch a library entry and its attachments

```
ibmdocs community library <slug-or-url> [flags]
```

Fetches a library entry, i.e. a document of a group's Library tab (`https://community.ibm.com/community/user/viewdocument/<slug>`, as listed by `community search --type library`). The argument is the slug or the full URL; a query string such as `?CommunityKey=...&tab=librarydocuments` is ignored. The title, group, author, date, hashtags and description are written as Markdown to `<data>/kb/community/library/<slug>.md`, followed by an `## Attachments` list with name, size, version count, upload date and download link. Preview images of the description are omitted.

Library entries range from full articles (the text is the document) to short descriptions of an attached file (PDF, slides, archive). The tool does not convert attachments to text.

**Flags:**

| Flag | Default | Description |
|---|---|---|
| `--download` | false | Also save the attachments to `<data>/kb/community/files/<slug>/<file>`. A file that already exists is kept (use `--refresh` to replace it) |
| `--stdout` | false | Print extracted Markdown to stdout instead of only writing to `<data>/kb/community/library/` |
| `--json` | false | Output structured JSON (metadata, tags, body, attachments with the local path when downloaded) |
| `--refresh` | false | Force re-fetching the page even if cached within TTL, and re-downloading attachments |

**Rules:**
- **File names:** an attachment name is reduced to one safe path element (path separators, `:` and control characters become `_`, leading dots are removed, at most 120 characters). A name that is empty after that aborts the command.
- **Download URLs:** only links to `/HigherLogic/System/DownloadDocumentFile.ashx` of the configured community site are downloaded.
- **Failures:** the first failed download aborts the command with an error, so that a partial set is never presented as complete. The Markdown file is then not written.
- **Listing without download:** attachments that were downloaded earlier are shown with their local path (`downloaded:`), others are only listed.
- **Wrong command:** `community get` and `community blog` answer a library URL with a message that names `community library`, and the reverse.

---

## 6. Fetch Index (`index.json`)

The `index.json` file in the data root is the canonical record of all fetch operations. It serves as the input for `refresh` and `list`.

**Schema (one entry per originally requested URL):**

```json
{
  "version": 1,
  "entries": [
    {
      "url": "https://www.ibm.com/docs/en/wm-integration-ipaas?topic=references-public-apis",
      "product_key": "wm-integration-ipaas",
      "fetched_at": "2025-07-27T14:32:00Z",
      "depth": 3,
      "topics_fetched": 12,
      "topics_failed": 0,
      "status": "ok"
    }
  ]
}
```

> The timestamp format is RFC 3339 UTC (`2006-01-02T15:04:05Z`). The `fetched_at` field in `index.json` is the authoritative staleness source used by `refresh` and `list --stale`, independent of filesystem mtime.

- `status` values: `"ok"` | `"partial"` (some topics failed) | `"failed"` (root topic failed)
- The file is read/written atomically (write to a temp file, then rename).
- Entries are keyed by `url`; re-fetching the same URL updates the existing entry in place.

---

## 7. IBM Docs API Contract

### 7.1 Endpoints

The tool relies on three public, unauthenticated endpoints. All three were validated against live IBM CDN during spike exploration, including HAR analysis of the IBM Docs browser SPA.

| Endpoint | Base URL | Path pattern |
|---|---|---|
| TOC | `https://1.www.s81c.com` | `/docs/api/v1/toc/{product_key}?lang={lang}` |
| Content | `https://1.www.s81c.com` | `/docs/api/v1/content/{href}?parsebody=true&lang={lang}` |
| Search | `https://1.www.s81c.com` | `/docs/api/v1/search?query={query}&lang={lang}&limit={n}&start={s}` |

All three require no authentication. The browser-facing proxy at `www.ibm.com/docs/api/v1/*` requires session cookies and is explicitly disallowed in `www.ibm.com/robots.txt` (`Disallow: /docs/api`). The CDN-direct host is used instead.

### 7.2 CDN URL Stability Risk and Mitigation

**The `1.www.s81c.com` hostname is not a publicly documented or contractually stable API.** It is IBM's own CDN origin, hardcoded in the IBM Docs browser SPA (`index_bundle.js`) and visible in DevTools on any docs page. It has been used for IBM's static/CDN assets since at least 2016, but:

- There is no IBM-published SLA or versioning contract for it.
- The `v1` path segment implies a version that IBM could supersede with `v2` without announcement.
- IBM could migrate to a different CDN vendor or restructure the origin path at any time.
- No deprecation notice mechanism exists for undocumented internal APIs.

**Risk level: medium.** The hostname is load-bearing for the IBM Docs SPA itself — any change would break IBM's own documentation site for all users until the SPA bundle is updated. This provides strong practical stability, but no formal guarantee.

**Mitigation — runtime-overridable base URL (required):**

The CDN base URL MUST be isolated into a single configuration constant and exposed as a global flag and environment variable so users can adapt without a code change or new release:

| Mechanism | Name | Default |
|---|---|---|
| Global flag | `--cdn-base-url` | `https://1.www.s81c.com` |
| Environment variable | `IBMDOCS_CDN_BASE_URL` | `https://1.www.s81c.com` |

All three API paths (TOC, Content, Search) are constructed relative to this base. Changing `--cdn-base-url` redirects all requests.

**Operational monitoring:** The tool MUST detect and surface CDN base URL failures distinctly from content-not-found errors. When the CDN host returns a non-404 HTTP error (e.g. 301 redirect to a new host, 502/503) on a TOC or Search request, the error message MUST include the full URL attempted and suggest checking `--cdn-base-url`, so operators immediately know what to override rather than diagnosing a generic network failure.

### 7.3 Crawling Policy

Verified via standard crawling-policy discovery mechanisms:

| Check | Finding |
|---|---|
| `1.www.s81c.com/robots.txt` | `User-agent: * / Allow: /common/` — no Disallow rules; docs API paths unrestricted |
| `www.ibm.com/robots.txt` | `Disallow: /docs/api` — explicitly disallows the browser-proxy host; irrelevant to our CDN-direct approach |
| Response `X-Robots-Tag` header | Not present on any CDN response |
| Response rate-limit headers (`X-RateLimit-*`, `Retry-After`) | `HTTP 429 Too Many Requests` returned when burst thresholds are exceeded; `Retry-After` header honored when provided |
| `cache-control` on CDN responses | `max-age=3600` — IBM caches responses for 1 hour; our default local cache TTL is much longer (30 days) since published docs change infrequently — override with `--cache-ttl` or `--refresh` when fresher content is needed |
| `ETag` / `Last-Modified` | Present on all responses — enables conditional `GET` optimisation (post-v0.1) |
| CORS | `access-control-allow-origin: https://www.ibm.com` — browser-only restriction; irrelevant to a CLI |

**Polite crawling & Centralized Pacing:** The tool implements centralized inter-request delay pacing directly inside the HTTP client (`ibmdocs.Client.do`), ensuring all outbound requests (TOC, Content, Search, pagination loops) respect the rate ceiling uniformly without delaying local cache hits.

| Constant | Default | Flag |
|---|---|---|
| `REQUEST_DELAY_MS` | `200` | `--delay` (milliseconds between sequential HTTP requests) |

A delay of 200ms means a 16-topic fetch completes in ~3 seconds, which is imperceptible to a user and well within reasonable limits. For deep recursive walks or large batch manifests, larger delays (e.g. `--delay 1000` / `1s`) are recommended to avoid triggering rate limits.

**Adaptive Rate Limiting & Backoff Policy (HTTP 429):**
When IBM Docs answers with HTTP 429:
1. **Adaptive Sticky Delay ("Ratchet" Effect):** Upon the first 429 response, the client immediately ratchets up its active inter-request delay for the entire session to $\max(\text{current\_delay} \times 2, 1000\text{ms})$. This prevents subsequent requests from immediately colliding with the edge rate limiter.
2. **Automatic Retry with Backoff:** The HTTP client retries up to `MAX_RATE_LIMIT_RETRIES` (3) times per request. The wait duration uses the `Retry-After` header (seconds) when supplied by the server; otherwise, it applies exponential backoff starting at `DEFAULT_RETRY_BASE` (2s), doubling each attempt (`2s`, `4s`, `8s`), capped at `MAX_RETRY_WAIT` (30s).
3. **Negative Caching & Static Asset Skipping:** Search misses during `source_url` or slug resolution are memoized in-memory during the crawl so duplicate unresolvable queries never trigger repeated network searches. Static assets (`.yaml`, `.yml`, `.json`, images, `.pdf`, `.zip`) skip search lookups entirely.
4. **Rate Limit Tracking:** Atomic counters track retried requests and requests that remained failed/throttled after exhausting all retries.
5. **Unsuppressed Diagnostic Alerting:** A `[RATE LIMIT]` banner is emitted to stderr (even under `--quiet` or `--json`) summarizing retried and still-throttled counts.
6. **Partial Failure & Remediation:** If any request remains throttled after retries, the operation is flagged as a partial failure (exit code 1), missing items are logged, and operators/agents are advised to wait a few minutes before re-running with a larger `--delay`.

### 7.4 Request Contract

**Product key format:** Product keys are **multi-segment path strings**, not simple identifiers. Examples validated in the spike:

| Browser URL | Product key used in TOC API |
|---|---|
| `ibm.com/docs/en/wm-integration-ipaas` | `wm-integration-ipaas` |
| `ibm.com/docs/en/integration-saas-lib/integration-saas/saas` | `integration-saas-lib/integration-saas/saas` |
| `ibm.com/docs/en/kubecost/self-hosted/3.x` | `kubecost/self-hosted/3.x` |

The product key is the path after `/docs/en/` with no transformation. The TOC API accepts the full slash-separated path verbatim.

**Cross-version content pointers (`?cp=` parameter):** TOC `href` fields for content sourced from an older version carry a `?cp=SSW0JQG_3.0.x` query parameter (internal content pointer). The Content API accepts and requires this parameter when present — it must be URL-encoded and passed as-is.

**URL parsing:** Input URLs follow the IBM Docs browser format:
```
https://www.ibm.com/docs/en/<product-key>[/<sub>/<sub>]?topic=<topic-slug>
```

**Topic slug resolution:** The slug in the browser URL is matched against TOC `href` filenames and topic labels using the three-strategy algorithm from the spike (label-derived, exact filename, progressive suffix). This logic must be ported exactly and covered by unit tests with real TOC fixture data.

**Required request headers:** Every request to the CDN MUST include:
```
User-Agent: Mozilla/5.0 (compatible; ibmdocs/{version})
Referer:    https://www.ibm.com/docs/
Accept:     */*
```
The `User-Agent` header should identify the tool by name and version (not impersonate a browser, now that we know the CDN does not enforce a specific UA pattern — the Referer header is the relevant gate).

---

### 7.5 IBM Products AEM / JCR API Contract

Discovered and validated in spike `spike-ibm-products-info-fetching`. The product catalog search and detail system on `https://www.ibm.com/products` is backed by an Adobe Experience Manager (AEM) JCR search resource.

**Resource Base URL:**
```text
https://www.ibm.com/content/adobe-cms/us/en/products/jcr:content/root/table_of_contents/product_search_1183165654
```

| Endpoint Selector | Method | Content Type | Headers | Purpose |
|---|---|---|---|---|
| `.search-autocomplete.html?query={q}&language={lang}&country={country}` | `GET` | `application/json` | `X-Requested-With: XMLHttpRequest` | Returns JSON `{"suggestions": [...]}` keyword completions |
| `.search-full.html?query={q}&page={p}&size={s}&sort={sort}` | `GET` | `text/html` fragment | `X-Requested-With: XMLHttpRequest` | Returns semantic Carbon Design cards (`.bx--card__heading`, `href`, `.bx--card__copy`, `.ibm--card-tags`) |
| `.ai-overview.html?query={q}` | `GET` | `text/html` fragment | `X-Requested-With: XMLHttpRequest` | Returns IBM watsonx AI synthesis and product comparison |
| `.model.json` | `GET` | `application/json` | Standard headers | Returns catalog schema, total count (656+), facets, and sort keys |
| `https://www.ibm.com/products/{slug}` | `GET` | `text/html` | Standard headers | Product page with Schema.org JSON-LD and semantic feature sections |

**Request Headers for Products APIs:**
- `User-Agent`: Modern browser User-Agent string.
- `X-Requested-With`: `XMLHttpRequest` (required for AEM AJAX selectors).

---

### 7.6 IBM Community (Higher Logic) Contract

Discovered and validated in spike `spike-ibm-community-fetching`. IBM Community (`https://community.ibm.com`) runs on the Higher Logic Connected Community platform.

**Base URL:**
```text
https://community.ibm.com
```

**Resource Endpoints & URL Shapes:**

| Target | URL / Path Pattern | Method | Content Type | Purpose |
|---|---|---|---|---|
| **Search** | `/higherlogic/ui/mvc/common/facetedsearch/searchpartial?executesearch=True&SearchTerm={q}&p={page}&st={Relevance\|MostRecent\|LeastRecent}` | `GET` | `text/html` (partial) | Full-text search, 10 hits per page. Needs `X-Requested-With: XMLHttpRequest` and `Referer: {base}/community/user/search`; without that Referer the list is empty. The result page `/community/user/search?...` cannot be paged server-side and `type` is ignored by IBM. The hit type comes from the URL path (`question`, `discussion`, `blogs`, `viewdocument`, `groups`) |
| **Discussion Thread** | `/community/user/discussion/{slug}` | `GET` | `text/html` (SSR) | Complete discussion thread with original post, code snippets, and all replies |
| **Q&A Question** | `/community/user/question/{slug}` | `GET` | `text/html` (SSR) | Question thread with marked answers and practitioner responses |
| **Blog Post** | `/community/user/blogs/{author}/{year}/{month}/{day}/{slug}` | `GET` | `text/html` (SSR) | Technical blog article with author metadata and formatted markdown-ready body |
| **Library entry** | `/community/user/viewdocument/{slug}` | `GET` | `text/html` (SSR) | Library document: title in `#..._EntryTitlePanel h2`, date in `.timeAgoFormat`, author in `..._ProfileImage_NameLink`, description in the `col-md-12` of `..._DetailPanel`, attachments in `.file-container`. The `<title>` is only the group name. The `CommunityKey` query parameter is optional and not needed |
| **Library attachment** | `/HigherLogic/System/DownloadDocumentFile.ashx?DocumentFileKey={uuid}&forceDialog=0` | `GET` | file | Attachment download, no login. Answers the file itself (e.g. `application/pdf`) |
| **Topic Group Home** | `/community/user/groups/{slug}` | `GET` | `text/html` (SSR) | Carries the community key in `#DefaultMasterHdnCommunityKey`; an unknown slug yields an all-zero key |
| **Group thread list** | `/community/user/groups/community-home/digestviewer?communitykey={uuid}&ResultsPerPage={10\|25\|50\|100}` | `GET` | `text/html` (partial) | Recent discussions and questions of a group |
| **Group blog list** | `/community/user/groups/community-home/recent-community-blogs?communitykey={uuid}` | `GET` | `text/html` (partial) | Recent blogs of a group |

Requesting a thread, blog or library entry with the wrong kind or an unknown slug returns HTTP 200 with an error or empty page, so a missing page is detected by parsing (not by status code) and is never cached. The Higher Logic OCAPI feed endpoint (`/higherlogic/ocapi/oc/feed/feed/getdata`) is not used.

**Authentication & Anti-Bot Policy:**
- All public discussion threads, questions, blogs, and search results are **unauthenticated**.
- Content is server-side rendered (SSR), allowing deterministic retrieval via standard HTTP `GET`.
- Requests MUST include a modern browser `User-Agent` (e.g. `Mozilla/5.0 (compatible; ibmdocs/{version})`).
- Rate limiting follows standard exponential backoff and polite delay pacing (§7.3).

---

## 8. Configuration Constants

### 8.1 Defaults (tunable at compile time via ldflags or at runtime via flags)

| Constant | Default | Flag / Env var | Description |
|---|---|---|---|
| `MAX_TOPICS_PER_LEVEL` | `10` | `--max-topics` | Maximum child topics followed per TOC node during recursion; `0` = unlimited |
| `DEFAULT_DEPTH` | `3` | `--depth` / `-D` | Default recursion depth for `fetch --recursive` and `fetch-file` |
| `CACHE_TTL` | `720h` (30 days) | `--cache-ttl` (env `IBMDOCS_CACHE_TTL`) | Duration before a cached entry is considered stale and a plain fetch re-hits the network; `--refresh` bypasses it unconditionally, `0` always treats the cache as stale |
| `MIN_CONTENT_CHARS` | `350` | — | Below this character count (after stripping metadata), a topic is a stub |
| `REQUEST_TIMEOUT_S` | `15` | — | HTTP request timeout in seconds |
| `REQUEST_DELAY_MS` | `200` | `--delay` | Milliseconds to wait between sequential HTTP requests (polite crawling) |
| `MAX_RATE_LIMIT_RETRIES` | `3` | — | Maximum retries when encountering HTTP 429 |
| `DEFAULT_RETRY_BASE` | `2s` | — | Initial exponential backoff base for HTTP 429 retries |
| `MAX_RETRY_WAIT` | `30s` | — | Maximum duration cap for any individual HTTP 429 retry backoff |
| `DEFAULT_LANG` | `en` | `--lang` | Default language for IBM Docs API |
| `CDN_BASE_URL` | `https://1.www.s81c.com` | `--cdn-base-url` / `IBMDOCS_CDN_BASE_URL` | Base URL for all IBM Docs CDN API requests |
| `COMMUNITY_BASE_URL` | `https://community.ibm.com` | `--community-base-url` / `IBMDOCS_COMMUNITY_BASE_URL` | Base URL for IBM Community requests |
| `DATA_FOLDER` | resolved per §4 (final fallback `./ibmdocs-data`) | `--data` / `IWCD_IBMDOCS_DATA_FOLDER` | Root of all persistent state; flag overrides env, env overrides XDG/home/CWD fallbacks |

> **`MAX_TOPICS_PER_LEVEL` rationale:** The webMethods API Gateway Administration APIs TOC node has 16 children — all substantive REST API family references. A value of 5 caused topics 6-16 to be silently dropped, including Policy Management, Service Management, User Management, and Subscription Management (each 1,800–3,800 chars of API reference content). Raising to 10 captures the vast majority of real-world product trees while remaining bounded. Pass `--max-topics 0` to disable the cap entirely.

---

## 9. Output Formats

### 9.1 Human output (default)

Progress is written to **stderr** so that stdout can be piped without contamination.  
Extracted Markdown content is written to **stdout** for single-URL `fetch` without `--quiet`.  
Errors are written to **stderr** with a clear `[ERROR]` prefix.

### 9.2 JSON output (`--json`)

When `--json` is set, a single JSON object is written to stdout at the end of the operation. No progress lines are written to stdout. Stderr logging is unaffected.

### 9.3 Exit codes

| Code | Meaning |
|---|---|
| `0` | Complete success |
| `1` | Partial failure (at least one topic failed, others succeeded) |
| `2` | Fatal / configuration error (bad flags, unparseable URL, etc.) |

---

## 10. HTML-to-Markdown Conversion

The IBM Docs Content API returns a pre-extracted HTML body fragment (`parsebody=true`). The tool converts this fragment to Markdown using a **pure-Go, CGO-free** HTML-to-Markdown library (e.g., `github.com/JohannesKaufmann/html-to-markdown`). No external binaries or native libraries are permitted.

### 10.1 Fragment structure (observed from raw Content API responses)

The raw HTML returned by the Content API is not a full HTML document for concept and task topics — it is an `<article>` fragment starting directly with the topic content. REST API reference topics are wrapped in a plain `<div>`. Two structural patterns were confirmed:

| Pattern | Example products | Outer wrapper |
|---|---|---|
| Fragment (no `<html>`) | IBM Integration SaaS REST APIs | `<div><div><article ...>` |
| Full mini-document | Kubecost, API Gateway | `<html><head></head><body><div><article ...>` |

Both patterns MUST be handled. The HTML-to-Markdown library receives the raw response body directly; the wrapper does not affect conversion.

### 10.2 Content present in every fragment (must be preserved)

- `<h1 class="topictitle1">` — page title
- `<div id="lastModifiedDate"><span>Last Updated</span>: YYYY-MM-DD</div>` — always present, always at top; **strip this line from Markdown output** (it is metadata, not content; kept in the JSON cache for frontmatter `last_updated`)
- `<p class="shortdesc">` — one-sentence summary; preserve as first paragraph
- `<section>`, `<h2>`, `<h3>` — semantic structure; convert to `##` / `###`
- `<pre class="codeblock">` + `<code>` — code blocks; always paired, convert to fenced ` ``` ` blocks
- `<dl>` / `<dt>` / `<dd>` — definition lists used heavily in REST API reference (parameter tables); convert to bold-term + indented definition or a Markdown table

### 10.3 Noise present in every fragment (must be stripped)

| Element / pattern | Location | Action |
|---|---|---|
| `<div id="lastModifiedDate">...</div>` | Top of body | Strip entirely; capture date value for `last_updated` frontmatter field |
| `<nav>` / `<aside>` with class `related-links` or `bottom-section-parent` | Tail of every document | Strip entirely — these are "Related topics" and "Parent topic" navigation blocks with no content value |
| `<svg>` arrow icons inside nav links | Inside stripped `<nav>` | Stripped with parent |
| `<span class="ph">` product name placeholders | Inline throughout | Unwrap — keep text content, discard span |
| IBM redirect links `ibm.com/links?url=...` | `<a href>` attributes | Decode the `url=` query parameter and use as the actual href |
| Internal `/docs/en/SSC74RW_saas/...` links | `<a href>` attributes | Preserve as-is (they are valid IBM Docs browser URLs) |

### 10.4 Conversion settings

- Strip HTML comments.
- Unwrap `<strong>` and `<em>` inline spans — do not strip, convert to `**` and `_`.
- `<img>` tags: strip entirely. The Content API occasionally returns diagrams as `<img>` references; these are not useful in a text-only knowledge base.
- `<table>`: convert to GFM pipe tables. IBM Docs REST API reference rarely uses HTML `<table>` (they use `<dl>` lists instead) but it does occur in configuration reference pages.
- Minimum usable content threshold: `MIN_CONTENT_CHARS` characters **after stripping the `lastModifiedDate` line and all nav blocks** (see §8.1).

### 10.5 Product Detail Page Extraction & Noise Stripping

When converting product detail pages (`https://www.ibm.com/products/<slug>`) to clean Markdown for `<data>/kb/products/<slug>.md`:

1. **Structured Metadata Extraction:** Parse `<script type="application/ld+json">` for Schema.org `@type: Product` and `@type: WebPage` objects (name, description, brand, `datePublished`, `dateModified`).
2. **Leadspace / Overview:** Extract product title, subtitle, and primary value proposition.
3. **Features & Capabilities:** Extract semantic section headings (`<h2>`, `<h3>`) and their descriptive copy paragraphs or bullet items.
4. **Documentation Cross-Links:** Extract all outbound links pointing to `https://www.ibm.com/docs/...` and list them in a dedicated `## Related Documentation` section.
5. **Noise Stripped:**
   - TrustArc cookie consent banners and overlays.
   - Analytics and telemetry scripts (Tealium, Google Analytics, Reddit pixel).
   - Live chat widgets (Netomi, Watson Assistant).
   - Carbon Design System dynamic loader wrappers and SVG background decoration.
   - Dynamic Media adaptive servlet JSON blobs (`{"widths": [...], "urls": ...}`).
   - Global masthead and footer link trees.

### 10.6 Community Discussion, Q&A & Blog Extraction & Noise Stripping

When converting IBM Community pages (`https://community.ibm.com/community/user/...`) to clean Markdown:

1. **Structured Metadata Extraction:**
   - OpenGraph & schema properties (`og:title`, `article:author`, `article:published_time`, `og:url`).
   - Community group name (e.g. `IBM Aspera`, `webMethods`, `IBM MQ`).
   - Thread metrics (reply count, recommendation/like count, accepted answer flag).
2. **Discussion & Question Content:**
   - Extract title as `# <Title>`.
   - Extract original author, post timestamp, and question body with code blocks (`<pre><code>`) and attachments.
   - Extract each response in chronological order under `## Replies` as `### Reply <N> by <Author> (<Date>)`.
3. **Blog Post Content:**
   - Extract article title, subtitle, author, publication date, and body paragraphs/headings.
4. **Noise Stripped:**
   - Higher Logic masthead, navigation tabs, user login buttons, and sidebar widgets.
   - ASP.NET WebForms hidden inputs (`__VIEWSTATE`, `__EVENTVALIDATION`).
   - Telemetry beacons (`/higherlogic/ocapi/oc/Metrics/Telemetry/SendTelemetry`).
   - TrustArc consent dialogues and banner overlays.
   - Profile badge images and social sharing buttons.

---

## 11. Caching Behaviour

- Cache entries are keyed by `{type}:{product_key}/{topic_filename}:{lang}` matching the spike's path layout.
- A cache entry is considered **valid** if its file modification time is within `--cache-ttl` (default `720h` / 30 days, env `IBMDOCS_CACHE_TTL`).
- `--refresh` bypasses the TTL check unconditionally and forces a network fetch; the old cache file is overwritten. A per-invocation `--cache-ttl 0` has the same stale-everything effect while still going through the normal TTL code path.
- Cache files are written atomically (temp file + rename) to avoid corrupt partial writes.
- The `refresh` command uses `index.json` timestamps (not file mtime) as the age source for user-visible staleness via `--older-than`; this is independent of, and may disagree with, the per-file `--cache-ttl` check used by `fetch`/`fetch-file`.

**Cache key safety with `?cp=` cross-version hrefs:** TOC `href` values for content sourced from an older product version carry a `?cp=SSW0JQG_3.0.x` suffix (e.g. `SSW0JQG_2.x/architecture/user-metrics.html?cp=SSW0JQG_3.0.x`). This was confirmed by inspecting live TOC responses — every product with multiple active versions exhibits this pattern. The cache key derivation MUST strip the `?cp=...` query parameter from the href before constructing the filesystem path, otherwise the same topic fetched at different times (once via v2.x entry, once via v3.x entry) would create two separate cache files. The `topic_filename` used in the cache key is the basename of the path component only, with the extension and any query string removed.

**Root-only URL behaviour:** When a URL has no `?topic=` slug (e.g. `https://www.ibm.com/docs/en/kubecost/self-hosted/3.x`), the TOC root `href` is the product's internal ID string (e.g. `SSW0JQG_3.0.x`). Confirmed by fetching root URLs for three different products — all return empty bodies. The Content API has no content for the product root node itself. The tool MUST handle this case explicitly:
- Detect that the root `href` is a bare ID (no path separator, no `.html` extension).
- Fall back to the first child topic in the TOC instead of failing.
- Log a `DEBUG` message explaining the fallback.
- Do NOT treat this as an error (exit code 0 if the first child fetches successfully).

Additionally, the first child of every product TOC is a `dummy_landing_page_id.html` "Welcome" node that also returns a 404. The fallback logic MUST skip stub/dummy hrefs and advance to the first real content topic.

**Empty-href TOC nodes:** Some TOC nodes have a genuinely empty `href` field (`"href": ""`). These are section-header nodes — pure navigation containers with no content page of their own (e.g. `IBM Integration SaaS / Administering / Administering access / IBM SaaS Console`, `topicId=module_*`). Confirmed by inspecting TOC data for `integration-saas-lib/integration-saas/saas` — at least one such node exists in a real product tree, and fetching an empty href produces a `400 Bad Request` from the Content API. The tool MUST skip any TOC node whose `href` is empty or blank before attempting a Content API call, logging it at `DEBUG` level as a skipped navigation node. This is distinct from the root-only fallback above.

---

## 12. Performance Baselines

Measured against the `urls-to-fetch-from-ibm-docs.txt` manifest (21 IBM Docs URLs + 1 raw URL, depth=2) and the `spike-ibm-products-info-fetching` benchmark suite, using the Python spike implementation as a reference point.

| Scenario / Operation | Scope / Input | Wall time | Notes / Target |
|---|---|---|---|
| Cold run (warm TOC, no content cache) | 21 URLs (~165 topics) | ~61s | All content fetched from CDN; sequential requests |
| Warm run (all content cached) | 21 URLs (165 topics) | <1s | Pure filesystem reads; essentially instant |
| Partial warm (99% cached, 2 network) | 21 URLs (165 topics) | ~1s | Realistic re-run scenario |
| `product search` (catalog query) | Keyword query | ~470ms | Target < 700ms |
| `product suggest` (autocomplete) | Prefix query | ~330ms | Target < 500ms |
| `product ai-summary` (watsonx) | Keyword query | ~86ms | Target < 300ms (server-side cached) |
| `product get` (detail extraction) | Product slug | ~190ms | Target < 400ms |
| Product page token reduction | Detail HTML $\rightarrow$ Markdown | **97.5%–98.0%** | > 95% payload & token reduction |
| `community search` | Keyword query | not measured | Target < 700ms |
| `community get` (thread + replies) | Thread slug | not measured | Target < 600ms |
| `community blog` (article) | Blog URL | not measured | Target < 500ms |
| Community thread token reduction | Thread HTML $\rightarrow$ Markdown | not measured | Target > 90% payload & token reduction |

**Per-topic network time:** ~370ms average per content request (observed range 280–730ms).

**Implications for the Go implementation:**
- With `REQUEST_DELAY_MS=200` between requests, a 165-topic cold run takes approximately `165 × (370ms avg + 200ms delay) ≈ 94s`. For a 21-URL manifest at depth=2, this is the realistic worst case.
- Warm runs are unaffected by the delay — cached topics skip the network and the delay entirely.
- The `--delay 0` option disables the inter-request delay for users who want maximum speed and accept the risk.
- **Sequential processing is sufficient for v0.1.** Goroutine-based concurrency would improve cold run speed but introduces complexity around cache writes and rate limiting. Defer to post-v0.1.

**Error rate observed:** 2 errors out of 167 fetches (1.2%) — both caused by empty-href TOC nodes (§11), not network failures. After the empty-href fix is applied, the expected error rate on well-formed manifests is 0%.

---

## 13. Build and Release Requirements

- Language: **Go 1.23+**
- CLI framework: **Cobra** (`github.com/spf13/cobra`)
- Build: `CGO_ENABLED=0` for all Linux targets; standard `go build` for macOS/Windows.
- Multi-arch Docker: built with `docker buildx` and pushed as a multi-arch manifest (`linux/amd64` + `linux/arm64`).
- **GitHub Releases:** the CI pipeline publishes pre-built binaries and the multi-arch container image on every `v*` tag. Release notes are generated from the git log since the previous tag.
- Binary naming: `ibmdocs-linux-amd64`, `ibmdocs-linux-arm64`, `ibmdocs-darwin-arm64`, `ibmdocs-darwin-amd64`, `ibmdocs-windows-amd64.exe`.
- Each GitHub Release MUST include a `checksums.txt` (SHA-256) for all binary artefacts.
- Version information (`ibmdocs version`) injected at build time via `-ldflags "-X main.version=... -X main.commit=... -X main.date=..."`.
- The repository MUST contain a `Makefile` (or equivalent `justfile`) with targets: `build`, `build-all`, `docker`, `test`, `lint`, `release-dry-run`.

---

## 14. Testing Requirements

- Unit tests for: URL parsing, slug matching (with real TOC fixture data from the spike's `doc-cache/toc/`), cache key derivation, index read/write, frontmatter extraction, empty-href detection, root-href fallback logic.
- Integration tests (optional, gated behind a build tag `//go:build integration`): real IBM CDN API calls, skipped in CI by default.
- Performance regression test: warm-cache `fetch-file` on the standard 21-URL manifest MUST complete in under 3 seconds (verifies no accidental network calls on cache hits).
- Target coverage: ≥ 80% on `internal/` packages.

---

## 15. Logging

- All progress and diagnostic output goes to **stderr**.
- Default log level: `INFO` (fetch start/end, cache hit/miss, topic counts).
- `--verbose` enables `DEBUG` level (TOC walk steps, slug matching decisions, cache key derivation). HTTP bodies are NOT logged at DEBUG level — use `--http-debug` for full HTTP traffic.
- No third-party logging library required; `log/slog` (stdlib since Go 1.21) is sufficient.

### 15.1 HTTP Request Log (URL Only)

In addition to structured logging to stderr, the tool MUST maintain a persistent **request log file** in the data folder that records every outbound HTTP request made to the IBM Docs CDN API.

**File location:** `<data>/requests.log`

**Format:** One line per request, append-only, JSON Lines (each line is a valid JSON object):

```json
{"timestamp":"2026-01-15T14:32:01Z","method":"GET","url":"https://1.www.s81c.com/docs/api/v1/toc/wm-integration-ipaas?lang=en","command":"fetch","product_key":"wm-integration-ipaas"}
{"timestamp":"2026-01-15T14:32:02Z","method":"GET","url":"https://1.www.s81c.com/docs/api/v1/content/SSZMH3N_1.0.325/src/pages/ecosystem/action-ansible/index.html?cp=SSZMH3N_3.0.x\u0026parsebody=true\u0026lang=en","command":"fetch","product_key":"wm-integration-ipaas","topic_href":"SSZMH3N_1.0.325/src/pages/ecosystem/action-ansible/index.html?cp=SSZMH3N_3.0.x"}
```

**Fields:**
- `timestamp`: RFC 3339 UTC timestamp of when the request was initiated
- `method`: HTTP method (always `GET` for current endpoints)
- `url`: Full request URL including all query parameters
- `command`: CLI subcommand that triggered the request (`fetch`, `fetch-file`, `search`, `refresh`, `product`, `community`)
- `product_key`: Product key derived from the request (empty for search)
- `topic_href`: Content API href parameter (only for Content endpoint requests)

**Constraints:**
- The log file is **append-only** — never rotated or truncated by the tool.
- Written synchronously before the HTTP request is sent (so a crash does not lose the log entry).
- If the file cannot be written (permission error, disk full), the request proceeds but a WARNING is logged to stderr.
- `--http-debug` is independent — it dumps full request/response bodies to `debug/`; this log records only the URL and metadata for audit/traceability.
- The log file is NOT committed to git by default (add `<data>/requests.log` to `.gitignore` in project scaffolding).

### 15.2 Rate Limit Diagnostic Output

Whenever HTTP 429 responses are encountered during execution:
- The tool writes a structured `[RATE LIMIT]` block to **stderr** upon command completion (or in search deferred cleanup).
- Output is emitted regardless of `--quiet` or `--json` flags because rate limiting indicates potential missing data.
- The message explicitly reports the count of retried requests and permanently throttled requests.
- When requests remain throttled, clear guidance is given: wait a few minutes, re-run the exact command (to fetch only the un-cached parts), and increase `--delay`.

---

## 16. Open Questions / Deferred Items

| # | Item | Status |
|---|---|---|
| 1 | `search` command — validate `/docs/en/products` API shape | ✅ Resolved — use `1.www.s81c.com/docs/api/v1/search`; `/docs/en/products` returns 403; `www.ibm.com` search requires browser cookies |
| 2 | Support for `?lang=` other than `en` — confirm IBM CDN availability | ✅ Resolved — see §17 |
| 3 | `MAX_TOPICS_PER_LEVEL` — assess whether 5 is too conservative for deep product trees | ✅ Resolved — raised to 10; API Gateway has 16-child nodes where limit=5 dropped substantive API families |
| 4 | Cache eviction command (`ibmdocs cache purge [--product]`) | ⏳ Post-v0.1 |
| 5 | Shell completion generation (`ibmdocs completion bash/zsh/fish`) | ⏳ Post-v0.1 (Cobra provides this for free) |
| 6 | `trim --max-kb-size` calibration — what sizes are practical for common LLM context windows | ⏳ Post-v0.1 |
| 7 | Search API pagination — confirm `next`/`start` cursor behaviour for `--all` flag | ✅ Resolved — `next = start + limit`, iterate until `next >= hits` |
| 8 | Search version deduplication — `--latest-only` implementation: sort `productBreadCrumb` version segment descending, keep first per title | ⏳ v0.1 implementation detail |
| 9 | `--max-topics` flag to disable `MAX_TOPICS_PER_LEVEL` cap (pass `0` for unlimited) | ✅ Resolved — added as named constant and flag in §8.1 |
| 10 | CDN URL stability monitoring — consider periodic automated check (e.g. GitHub Actions weekly probe) to detect hostname/path changes before users report failures | ⏳ Post-v0.1 |
| 11 | Conditional GET optimisation — use `ETag`/`If-None-Match` to skip re-downloading unchanged content during `refresh` | ⏳ Post-v0.1 |
| 12 | `search` result `product.key` is an internal ID (e.g. `SSXAAZY`), NOT the friendly TOC key (e.g. `wm-apigateway-ipaas`); extract friendly key from `fullurl` field instead | ✅ Resolved — see §5.8 note and §7.4 |
| 13 | `suggest` API `href` field maps to internal product family IDs; only some resolve via TOC API; use `search` `fullurl` as the reliable product key source | ✅ Resolved — `suggest` is useful for autocomplete hints only, not for fetching |
| 14 | `build-kb` frontmatter extraction across non-API products (Kubecost): 0 API topics detected — correct, no false positives | ✅ Resolved — regexes are product-agnostic and safe; Kubecost content correctly classified as 0 api / 26 doc |
| 15 | INDEX.md topic names contain `?cp=SSW0JQG_3.0.x` suffixes leaked from cache keys — cosmetic but should be stripped for readability | ⏳ v0.1 fix |
| 16 | Root URL with no `?topic=` slug returns empty body from Content API; fallback to first non-dummy child required | ✅ Resolved — specified in §11 |
| 17 | Empty-href TOC nodes (`"href": ""`) cause 400 on Content API; must skip before fetching | ✅ Resolved — specified in §11 |

---

## 17. Agent Integration (Skill Requirements)

The `ibmdocs` tool is designed to be invoked by AI agents (e.g., IBM Bob, Cursor, GitHub Copilot, local LLMs with tool use) as a deterministic documentation retrieval primitive. The tool itself has no agent-specific code, but the **skill definition** that guides agent behaviour must satisfy the following requirements:

### 17.1 Clickable Site URLs in KB Output

The Markdown files written to `kb/` contain internal links that were present in the original IBM Docs HTML. These links currently point to the browser format (`https://www.ibm.com/docs/{lang}/{product_key}?topic={slug}`) or to CDN API URLs.

**Requirement:** When the agent cites KB content in its answers, it MUST provide user-clickable links that point to the **IBM Docs browser site** (`www.ibm.com/docs/...`), not the CDN API (`1.www.s81c.com/...`). The browser URLs are human-navigable; the CDN API URLs are not.

**The `?topic=` slug is NOT derivable.** IBM builds it from the parent section plus the title (e.g. TOC href `…/configuring_sni.html` → `?topic=cli-configuring-server-name-indication-sni`, not `configuring-sni`). A guessed slug does not return 404; it silently redirects (HTTP 302) to the product root. The earlier requirement to derive it from `product` + `topic` was therefore incorrect and has been removed.

**Deterministic mechanism (`source_url`):**
1. When a topic is fetched, the tool resolves its canonical URL through the Search API scoped to the IBM-internal product ID (`&products=<first href segment>`, e.g. `SSGOVO`), searching on the TOC label and accepting **only** the hit whose `href` equals the topic's href exactly (no fuzzy matching, no guessing). On a miss the field stays empty and a warning is logged.
2. The result is memoized in the cache entry (`cache/content/.../<lang>.json`, field `source_url`). Cache hits lacking it are back-filled once. `build-kb` is offline and only copies the memoized value.
3. `source_url` is written to the KB frontmatter (after `topic`). Static assets (`.yaml`/`.yml`/`.json`) have none.
4. Conversely, when a fetch URL carries a real slug, it is mapped to the TOC node by exact slug match on the scoped search results before falling back to the legacy fuzzy matcher.
5. `kb.BrowserURL` (guessing) is deprecated; `BrowserURLFromFrontmatter` returns `source_url` when present.

The skill MUST instruct the agent to:
1. Use the `source_url` frontmatter field verbatim as the link target, and NEVER construct a `?topic=` slug by hand.
2. If `source_url` is absent, refresh the fetch and rebuild the KB; if still absent, cite the product root and state the deep link is unverified.
3. Present these as Markdown links `[title](url)` in answers so users can click to verify or explore.

### 17.2 Agent-Agnostic Skill Definition

The skill definition (`util/skills/ibmdocs/SKILL.md`) MUST be **agent-agnostic**. It must not contain references to any specific agent platform (e.g., "Bob", "IBM Bob", "Bob capabilities", "Bob mode", "Bob's terminal"). Instead:

- Refer to "the agent" or "the AI assistant" generically.
- Refer to "the terminal/shell capability available to the agent" for command execution.
- Refer to "the file-reading capability available to the agent" for loading KB files.
- The skill must be usable by any agent that can execute shell commands and read local files.

### 17.3 Skill Steps Summary

The skill MUST guide the agent through these steps:
1. **Confirm binary availability** — run `ibmdocs version`, locate binary if not on PATH.
2. **Identify product and topic** — from user request, determine IBM product and topic area.
3. **Discover URL with `search`** — if no direct URL known, use `ibmdocs search` with `--latest-only`.
4. **Fetch documentation** — use `ibmdocs fetch` with `--recursive --depth 2` (or `fetch-file` for batches). Check stderr for `[RATE LIMIT]` warnings.
5. **Handle rate limiting if flagged** — if `[RATE LIMIT]` occurs, inform the user and pause/stop (see §17.4).
6. **Build KB** — run `ibmdocs build-kb` if not already done by fetch.
7. **Locate and read KB files** — navigate `<data>/kb/INDEX.md` and read relevant `en.md` files.
8. **Answer grounded in KB** — cite KB content, use verified `source_url` browser links, and suggest re-fetch if content is missing.

### 17.4 Agent Handling of Rate Limiting (HTTP 429)

To ensure reliable operation and avoid abusing IBM infrastructure, the skill MUST instruct the AI agent to follow these strict rules when encountering rate limiting:

1. **Mandatory User Notification:** If the CLI outputs `[RATE LIMIT]`, the agent MUST immediately notify the user. The agent must state the number of retried requests and whether any requests remained throttled after retries.
2. **Stop and Request Interruption / Pause:** If any requests remained throttled ("still throttled" > 0), data is incomplete (pages or canonical `source_url` links are missing). The agent MUST NOT continue blindly with partial data, MUST NOT retry immediately in a loop, and MUST NOT assume success. Instead, the agent MUST stop execution and ask the user for interruption or taking a pause.
3. **Actionable Remediation Guidance:** The agent MUST explain to the user:
   - Wait a few minutes for CDN throttling windows to clear.
   - Re-running the identical command is safe and fast because previously fetched pages are saved in cache (only missing pages and `source_url` entries will be fetched).
   - Use a larger delay (e.g. `--delay 1s`) for broad or deep recursive crawls.
4. **No Concurrent Fetches:** The agent MUST NEVER execute multiple `ibmdocs fetch` or `search` commands in parallel.

### 17.5 Product Discovery & Documentation Cross-Linking Workflow

When an agent needs information about an IBM product portfolio or specific product capabilities:

1. **Suggest & Search:** Use `ibmdocs product suggest <prefix>` or `ibmdocs product search <query>` to discover authoritative product names, slugs, and overview summaries.
2. **AI Synthesis & Comparison:** Use `ibmdocs product ai-summary <query>` to retrieve watsonx-generated product comparisons and optimal use case recommendations.
3. **Fetch Product Overview:** Use `ibmdocs product get <slug>` to extract high-density product features, capabilities, and use cases into `<data>/kb/products/<slug>.md`.
4. **Bridge to Deep Technical Documentation:** Inspect the `## Related Documentation` section generated in the product Markdown. Use the extracted `ibm.com/docs/...` URLs as input to `ibmdocs fetch <url> --recursive --depth 2` to fetch full API references and configuration manuals.

### 17.6 Community Troubleshooting & Peer Knowledge Retrieval Workflow

When an agent encounters runtime errors, undocumented configuration edge-cases, or needs real-world integration patterns not covered in official manuals:

1. **Search Community Discussions:** Use `ibmdocs community search "<error-message-or-keyword>"` to find related discussion threads, solved questions, and practitioner workarounds.
2. **Fetch Thread Solutions:** Use `ibmdocs community get <slug-or-url>` to read the full dialogue between users and IBM subject matter experts / IBM Champions, including verified solutions, configuration diagnostics, and troubleshooting commands.
3. **Fetch Technical Deep-Dives:** Use `ibmdocs community blog <url-or-path>` to extract architectural tutorials and migration recipes authored by product engineering.
4. **Fetch Library Documents:** Use `ibmdocs community library <slug-or-url>` for hits of type `Library Entry` (how-to documents, install guides, slide decks). Add `--download` when the content is in an attached PDF or file, then read the file with the capabilities available to the agent.
5. **Narrow Broad Searches:** Community search matches loosely. Use `--require <term>` (repeatable), `--group <name>` and `--pages N` to keep only hits that contain the product term.
6. **Synthesize & Cite:** Ground answers in community solutions while citing the original author, date, and link (`https://community.ibm.com/community/user/...`). Never describe a page as read when only its search snippet was seen.

---

## 18. HTTP Debug Dump (`--http-debug`)

When the global flag `--http-debug` is set, every outbound HTTP request and its corresponding response is written to `<data>/debug/` as a pair of plain-text files.

**File naming:**

```
<data>/debug/
  20250727-143201-GET-1.www.s81c.com-docs-api-v1-toc-wm-integration-ipaas.req.txt
  20250727-143201-GET-1.www.s81c.com-docs-api-v1-toc-wm-integration-ipaas.res.txt
```

- Timestamp prefix: `YYYYMMDD-HHMMSS` (UTC, second granularity).
- URL path segments are sanitised: `/` → `-`, query strings omitted from the filename (but present in the file body).
- Filename is truncated at 200 characters to avoid filesystem limits.

**`.req.txt` format:**

```
GET /docs/api/v1/toc/wm-integration-ipaas?lang=en HTTP/1.1
Host: 1.www.s81c.com
User-Agent: Mozilla/5.0 ...
Accept: */*
Referer: https://www.ibm.com/docs/

[no body]
```

**`.res.txt` format:**

```
HTTP/1.1 200 OK
Content-Type: application/json
Content-Length: 48291
...

{"toc": {"label": "webMethods Integration", ...}}
```

**Constraints:**
- `--http-debug` is a global flag; it applies to ALL requests made during the command invocation.
- Response bodies are written in full (no truncation) — this is intentional for debugging IBM CDN responses.
- The `debug/` directory is NOT cleaned automatically. Operators must manage its contents. A `--clear-debug` flag on any command or a standalone `ibmdocs debug clear` subcommand is a post-v0.1 convenience item.
- Debug files are never committed to git by default (add `<data>/debug/` to `.gitignore` in project scaffolding).
- `--http-debug` MUST NOT be active simultaneously with `--quiet`; the combination is a configuration error (exit code 2).

---

## 19. Language Support (`--lang`)

Validated by calling the TOC, Content, and Search APIs with seven different `lang` values against two products with different translation coverage (webMethods Integration — fully translated into multiple languages; Kubecost — English only).

### 19.1 Behaviour by API

| API | Behaviour |
|---|---|
| **TOC** | Returns translated TOC node labels when translation exists. Product name (`toc.label`) stays in English regardless of `lang`. Only IBM-authored products with official translations have translated TOC labels (e.g. webMethods Integration has `fr`, `de`, `ja`, `es`; Kubecost returns English for all non-`en` values — it has no translations). |
| **Content** | Returns fully translated HTML body when a translation exists. For IBM Integration SaaS: French body is ~11% larger than English (longer sentences); German similarly. Japanese and Chinese bodies are shorter (character density). For Kubecost: the CDN silently returns the English body for all non-`en` `lang` values — there is no error, just identical content. The only change is that internal `href` links within the body have their `/docs/en/` prefix replaced with `/docs/{lang}/`, even when the content itself is English. |
| **Search** | Returns hits from the language-specific index. `lang=fr` returns 149 hits for "kubecost" vs 668 for `lang=en`; results include French-language topic titles (`Intégration avec IBM Kubecost`). The `--lang` flag on `search` narrows the result set to topics that have been translated into that language — this is intentional and useful. |

### 19.2 Silent fallback behaviour

**The CDN never returns an error for an unsupported language.** When a product has no translation for the requested `lang`, it silently returns the English content. This is consistent across all three APIs and all tested language codes. The tool MUST NOT special-case or validate the `--lang` value before sending — pass it through as-is and let the CDN respond. The user is responsible for knowing whether their target product has translations.

### 19.3 Confirmed supported language codes

Tested against `wm-integration-ipaas` (IBM-translated product):

| Code | Language | TOC translated | Content translated |
|---|---|---|---|
| `en` | English | ✅ (source) | ✅ (source) |
| `fr` | French | ✅ | ✅ |
| `de` | German | ✅ | ✅ |
| `ja` | Japanese | ✅ | ✅ |
| `zh-cn` | Simplified Chinese | ❌ (Welcome not translated) | ✅ |
| `pt-br` | Brazilian Portuguese | ❌ (Welcome not translated) | ✅ |
| `es` | Spanish | ✅ | ✅ |

Kubecost returns English content silently for all non-`en` codes — no TOC label translation, no body translation. This is product-specific, not an API limitation.

### 19.4 Link rewriting side-effect

When `lang=fr` is passed, internal cross-reference `href` attributes within the returned HTML change from `/docs/en/...` to `/docs/fr/...` — **even when the body text is English**. The HTML-to-Markdown conversion MUST NOT attempt to normalise these link paths. They should be preserved as-is, since they are valid IBM Docs browser URLs that will serve the appropriate language version (or fall back to English) when a user clicks them.

### 19.5 Cache key includes lang

Cache entries are per-language: `content:{product_key}/{topic_filename}:{lang}`. Fetching the same topic in English and French produces two separate cache files (`en.json` and `fr.json`). This is correct and intentional.

### 19.6 Performance note

The `--lang` flag has no observable effect on CDN response latency. Translated and English responses are returned in equivalent time (~300–500ms per content request).