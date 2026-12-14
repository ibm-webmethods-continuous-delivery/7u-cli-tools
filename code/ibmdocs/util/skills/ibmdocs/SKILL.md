---
name: ibmdocs
description: Use when the user asks a question about an IBM product, or before implementing requirements that involve IBM product deployment or operation — fetches authoritative IBM documentation into the local KB using the ibmdocs CLI, then reads the resulting Markdown files into context before answering or coding.
---

# ibmdocs — Fetch IBM Documentation Before Answering

Run this skill whenever a question or implementation task involves specific IBM product behaviour,
APIs, configuration, or deployment that cannot be answered reliably from training data alone.
The goal is to pull the relevant IBM Docs pages into the local `kb/` folder first, then ground
every answer or code change in that fetched content.

---

## Step 1 — Confirm the `ibmdocs` binary is available

Run:

```sh
ibmdocs version
```

If the command is not found, check whether the binary is available under a path-local alias
(`./ibmdocs`, `target/bin/ibmdocs`, etc.) or whether the container alias has been configured.
Refer the user to the [README installation section](../../../../../README.md#installation--binaries) if the
binary is missing before continuing.

Run CLI calls with the terminal or shell capability available to the agent. For long-running fetches, use that capability's supported timeout mechanism. If command execution is unavailable, explain that the documentation could not be fetched; do not imply that the fetch succeeded.

### Resolve the data folder

Run once, and reuse the result as `<data-dir>` in every later step:

```sh
ibmdocs data-dir
```

It prints the folder all commands use when `--data` is not passed: `$IWCD_IBMDOCS_DATA_FOLDER` if set, else
`$XDG_CACHE_HOME/ibmdocs-data`, else `~/.cache/ibmdocs-data`, else `./ibmdocs-data`.

- If the user (or project) names a specific Knowledge Base directory, pass `-d <path>` / `--data <path>`
  on every command instead (e.g. `--data /path/to/project/ibmdocs`); it overrides the above.
- When `--data` is not passed, do not pass a guessed path: use the output of `ibmdocs data-dir`.
- In the container image `IWCD_IBMDOCS_DATA_FOLDER` defaults to `/data`, which must be a mounted volume to
  persist; run `ibmdocs data-dir` with the same environment/mount as the other commands.

---

## Step 2 — Identify the IBM product and topic

From the user's request, determine:

1. **Which IBM product(s)** are involved (e.g. `webMethods Integration iPaaS`, `Kubecost`,
   `IBM MQ`, `Db2 on Cloud`).
2. **Which topic area** is needed (e.g. public APIs, deployment, configuration, monitoring).

> **Note on Umbrella vs Concrete Product URLs**:
> High-level umbrella library paths (such as `integration-saas-lib`) do not host direct Table of Contents endpoints and will return HTTP 404 from the IBM Docs API. IBM Docs nests product document trees under concrete leaf paths (e.g. `integration-saas-lib/integration-saas/saas`). Always prefer direct concrete product URLs or use Step 3 search to discover the exact leaf product key.

If you already have a direct IBM Docs browser URL for the topic, skip to Step 4.

---

## Step 3 — Discover the right URL with `search`

If no URL is known, search IBM Docs to find the relevant product page:

```sh
ibmdocs search "<keyword or product name>" --latest-only
```

- Review the output. Each result includes a `fullurl` field — that is the URL to pass to `fetch`.
- If the results are too broad, refine the search term and repeat.
- Prefer `--latest-only` to avoid fetching deprecated product versions.
- For URL-only output suitable for piping:

```sh
ibmdocs search "<keyword>" --url-only --latest-only
```

> `search` makes no writes to disk — safe to run without a `--data` mount.

### Product discovery on ibm.com/products (when the product is not known yet)

When you only know a capability or a vague name ("which IBM product does managed file transfer?"),
use the `product` commands first, then bridge to the documentation:

```sh
ibmdocs product suggest "<prefix>"          # autocomplete keywords
ibmdocs product search "<query>"            # slugs, URLs and one-line descriptions
ibmdocs product ai-summary "<query>"        # watsonx comparison and "best if" recommendations
ibmdocs product get <slug-or-url>           # overview -> <data-dir>/kb/products/<slug>.md
```

1. `product search` / `suggest` to find the authoritative product name and `slug`.
2. `product ai-summary` to compare candidate products.
3. `product get <slug>`, then read `<data-dir>/kb/products/<slug>.md`.
4. Take the `https://www.ibm.com/docs/...` links from its `## Related Documentation` section and pass
   them to `ibmdocs fetch "<url>" --recursive --depth 2` (Step 4) for the deep technical content.

Notes: `product search --size` is honoured only for 10, 20 and 30 (anything else returns 30; read the
`range` in the output). `product get` and `product catalog` reuse the cache within `--cache-ttl`;
`--refresh` forces a re-fetch. `[RATE LIMIT]` handling is the same as for `fetch`. Product overviews are
marketing-level content: cite them as `https://www.ibm.com/products/<slug>`, and never use them for API or
configuration details.

### Community troubleshooting on community.ibm.com (when the docs do not explain an error)

When documentation does not explain an error message or a real-world behaviour, search peer
discussions, Q&A, blogs and library documents:

```sh
ibmdocs community search "<error text or keywords>" [--type question|discussion|blog|library] [--require <term>]... [--group <name>] [--pages N] [--sort date] [--page N]
ibmdocs community get <slug-or-url>        # thread + all replies -> <data-dir>/kb/community/discussions/
ibmdocs community blog <url-or-path>       # blog post -> <data-dir>/kb/community/blogs/
ibmdocs community library <slug-or-url> [--download]   # library document + attachment list -> <data-dir>/kb/community/library/ (files: .../files/<slug>/)
ibmdocs community group <slug> [-n 15]     # recent threads and blogs of a topic group (e.g. aspera)
```

1. `community search` with the exact error text; add `--type question` to keep only Q&A hits.
   IBM matches loosely, so add `--require <product term>` (repeatable) and `--pages 3` to walk several
   pages and keep only hits that really contain the term. `--group integration` limits the hits to one group.
   Dates are shown as `yyyy-mm-dd`; a leading `~` means it was calculated from IBM's "N days ago".
2. `community get <url>` for the most relevant hits and read `<data-dir>/kb/community/discussions/<slug>.md`
   (questions are stored as `question-<slug>.md`).
3. Blogs are addressed by author and date: pass the full URL or `author/yyyy/mm/dd/slug` to `community blog`.
4. Hits of type `Library Entry` (URL path `/viewdocument/`) are read with `community library <url>`. If the
   content is in an attached PDF or file, add `--download` and read the file under
   `<data-dir>/kb/community/files/<slug>/`. A search snippet alone is not evidence: fetch the page before
   describing what it contains.
5. Confirm any proposed fix against the official documentation (Step 4) before applying it.

Notes: IBM serves 10 hits per search page and cannot filter server-side, so `--type`, `--require` and
`--group` filter the fetched pages, and replies of one thread are reported once. `get`, `blog` and `library`
reuse the cache within `--cache-ttl`; `--refresh` forces a re-fetch. Community content is user generated:
cite author, date and link, flag accepted or dated answers, and prefer official documentation where the two
disagree. Library entries by a generic author ("webMethods Community Member") are often migrated old posts:
check their date and version.

---

## Step 4 — Fetch the documentation

### Single topic

```sh
ibmdocs fetch "<ibm-docs-url>"
```

### Topic with child pages (recommended for implementation tasks)

```sh
ibmdocs fetch "<ibm-docs-url>" --recursive --depth 2
```

- `--depth 2` walks 2 levels of child topics in the TOC (up to 10 children per node).
- Increase depth only if the first fetch clearly misses required sub-topics.
- The fetch prints Markdown to stdout and writes cache + KB files under the data folder (`<data-dir>`;
  add `--data "<data-dir>"` only if you chose a folder explicitly).
- **CLI Execution Timeout**: Deep recursive walks on large document subtrees with default polite crawling delays (`200ms`) can take over 30 seconds. When running a recursive fetch, allow for a long-running command using the timeout mechanism supported by the agent.
- **Rate limiting (HTTP 429)**: IBM Docs throttles bursts of requests, and every newly fetched page also
  costs one search call (for `source_url`). The CLI retries a 429 up to 3 times with backoff (honouring
  `Retry-After`) and prints a `[RATE LIMIT]` line on stderr, even with `--quiet`/`--json`. **If you see
  `[RATE LIMIT]`, you MUST tell the user** how many requests were retried and — if "still throttled" is
  non-zero — that some pages or `source_url` values are MISSING. Then stop hammering: wait a few minutes
  and re-run the identical command (cached pages are reused, only the missing parts are fetched), with a
  larger `--delay` (e.g. `--delay 1s`) for big walks. Never present a partially fetched KB as complete,
  and do not launch several fetches in parallel.

### Multiple topics from a manifest file

Create a plain-text file with one IBM Docs URL per line (`#` lines and blank lines are ignored),
then run:

```sh
ibmdocs fetch-file <manifest.txt> --depth 2
```

---

## Step 5 — Build the KB (if not already done by `fetch`)

`fetch` and `fetch-file` automatically populate `kb/`. If you ran `fetch` with `--recursive` you
can skip this step. Otherwise, or after a `refresh`, regenerate the Markdown files explicitly:

```sh
ibmdocs build-kb
```

This converts every cached JSON response under `cache/content/` into a `kb/<product>/<topic>/en.md`
file with YAML frontmatter. Idempotent — safe to re-run at any time.

---

## Step 6 — Locate and read the fetched Markdown

The KB files live at:

```
<data-dir>/kb/<product-key>/<topic-slug>/en.md
```

A top-level index is at `<data-dir>/kb/INDEX.md` and per-product indexes at
`<data-dir>/kb/<product-key>/INDEX.md`.

Steps to load content into context:

1. Use the available file-reading capability to inspect `<data-dir>/kb/INDEX.md` and see which products and topics are available.
2. Navigate to the relevant `en.md` files and read their full contents into context.
3. Filter by YAML frontmatter fields if you only need specific sub-types (e.g. `stub: false` for
   full pages, `http_methods` for API reference topics).

Do not summarise the fetched content — read it in full so that answers and code are grounded in
the exact wording and structure IBM publishes.

---

## Step 7 — Answer or implement, citing the KB with clickable browser URLs

- Base every factual claim, configuration value, API path, or code snippet on the KB content just
  read — not on training-time assumptions.
- **Provide user-clickable links to the IBM Docs browser site** (`www.ibm.com/docs/...`) so users can verify statements or explore details themselves. Do NOT use CDN API URLs (`1.www.s81c.com/...`) — they are not human-navigable.
- **Use the `source_url` frontmatter field verbatim as the link target.** Every KB page fetched by
  this tool carries it (resolved once through the IBM Docs Search API and memoized in the cache),
  e.g. `source_url: "https://www.ibm.com/docs/en/wm-integration-ipaas?topic=publishes-publishing-projects"`.
  Example: `[Publishing projects](https://www.ibm.com/docs/en/wm-integration-ipaas?topic=publishes-publishing-projects)`
- **NEVER construct a `?topic=` slug yourself** from the `topic` frontmatter value, the KB folder name
  or the page title. IBM's slug is built from the parent section plus the title (the KB topic
  `configuring_sni` is really `cli-configuring-server-name-indication-sni`), so a guessed slug
  silently redirects to the product root instead of failing.
- If a page has no `source_url` (older KB, or the lookup was unavailable), re-run the fetch with
  `--refresh` (or `ibmdocs fetch "<url>"` once; cached pages are back-filled automatically) and
  rebuild with `ibmdocs build-kb`. If it is still absent, cite the product root URL
  `https://www.ibm.com/docs/{lang}/{product_key}` and state that the deep link is unverified.
- If a topic is missing from the KB after fetching, tell the user and suggest a more specific URL
  or search term before proceeding.
- Cached entries are reused for 30 days by default (`--cache-ttl`, env `IBMDOCS_CACHE_TTL`) — this
  favours KB reuse and minimises CDN requests for documentation that rarely changes. For
  fast-moving products, or when you need guaranteed-current content for a specific invocation,
  shorten the window explicitly instead of assuming staleness:

```sh
# Force a one-off re-fetch regardless of cache age
ibmdocs fetch "<url>" --recursive --refresh

# Treat anything older than 24h as stale for this invocation only
ibmdocs fetch "<url>" --recursive --cache-ttl 24h

# Re-fetch previously-fetched URLs whose index.json entry is older than 7 days
ibmdocs refresh --older-than 7
ibmdocs build-kb
```

---

## Quick-reference: key CLI commands

| Command | Purpose |
|---|---|
| `ibmdocs search "<term>" --latest-only` | Discover IBM Docs URLs for a product |
| `ibmdocs product search "<query>"` | Discover IBM products (slug, URL, description) on ibm.com/products |
| `ibmdocs product suggest "<prefix>"` | Autocomplete product keywords |
| `ibmdocs product ai-summary "<query>"` | watsonx product comparison |
| `ibmdocs product get <slug>` | Product overview -> `kb/products/<slug>.md` |
| `ibmdocs product catalog` | Catalog size, facets, sort options |
| `ibmdocs community search "<query>"` | Search peer discussions, Q&A and blogs on community.ibm.com |
| `ibmdocs community get <slug-or-url>` | Thread + replies -> `kb/community/discussions/` |
| `ibmdocs community blog <url-or-path>` | Blog post -> `kb/community/blogs/` |
| `ibmdocs community library <slug-or-url> [--download]` | Library document + attachments -> `kb/community/library/`, `kb/community/files/` |
| `ibmdocs community group <slug>` | Recent threads and blogs of a topic group |
| `ibmdocs fetch "<url>"` | Fetch a single topic |
| `ibmdocs fetch "<url>" --recursive --depth 2` | Fetch topic + 2 levels of children |
| `ibmdocs fetch "<url>" --recursive --refresh` | Force a re-fetch, ignoring the cache TTL |
| `ibmdocs fetch-file <file> --depth 2` | Batch fetch from a URL manifest |
| `ibmdocs build-kb` | Rebuild all KB Markdown from cache |
| `ibmdocs list` | Show what is cached |
| `ibmdocs refresh --older-than 7` | Re-fetch entries older than N days |
| `ibmdocs trim --stubs-only` | Remove thin navigation stubs from the KB |
| `ibmdocs data-dir` | Print the resolved data folder (`<data-dir>`) |

Global flags available on every command:

| Flag | Default | Description |
|---|---|---|
| `--data`, `-d` | `$IWCD_IBMDOCS_DATA_FOLDER`, else `$XDG_CACHE_HOME/ibmdocs-data`, else `~/.cache/ibmdocs-data`, else `./ibmdocs-data` (see `ibmdocs data-dir`) | Path to the data folder |
| `--lang` | `en` | Language code (`fr`, `de`, `ja`, `zh-cn`, …) |
| `--verbose`, `-v` | false | Debug-level logging to stderr |
| `--delay` | `200ms` | Inter-request delay (polite crawling) |
| `--cache-ttl` | `720h` (30 days) | How long a cached entry stays valid before a plain fetch re-hits the network; `0` always treats the cache as stale |