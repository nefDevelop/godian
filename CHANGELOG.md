# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [0.1.5] - 2026-11-29

### Fixed

- The explicit `nav:` is filtered too. Only the default nav skipped disabled
  collections, so disabling `docs` with `- { label: Docs, url: /docs/ }` in
  `nav` produced broken references (`search/index.html -> /docs/`) and failed
  the build. Submenus are filtered recursively.

## [0.1.4] - 2026-11-29

### Fixed

- Open Graph images for posts in a subfolder. The file was written with
  `os.Create` without creating its directory, so a slug like
  `guia/intro` failed the whole build with
  `open dist/og/guia/intro.png: no such file or directory`.

## [0.1.3] - 2026-11-29

### Added

- `collections[].enabled` disables a collection without deleting its content:
  it is not loaded, generates no pages (`/docs/` included), and disappears from
  the schema, from the default nav and from `admin/options.json`.
- `admin/options.json` publishes the active collections with their real folder,
  so external clients (the Obsidian plugin) know where to write.

## [0.1.2] - 2026-11-29

### Fixed

- `/docs/tags/` is always generated. The docs sidebar links that route on
  every docs page, so a site with no docs, or with docs that declared no tags,
  failed the build with `broken reference: docs/index.html -> /docs/tags/`.
- The admin dashboard marks posts with `draft: true` with a badge. Drafts were
  previously invisible: the post was committed but never appeared on the site
  without any hint.

## [0.1.1] - 2026-11-28

### Fixed

- Security: release binaries are built with Go 1.27.4, which fixes the stdlib
  vulnerabilities reported by `govulncheck` in `net/http` (GO-2026-6859) and
  `crypto/x509` (GO-2026-6809) present in the 1.27.2 toolchain used by
  `v0.1.0`.

### Changed

- CI, Security, Pages, Release and Gitea workflows pin Go 1.27.4.
- The Netlify template pins `GO_VERSION=1.27.4` (it still said `1.26`).

## [0.1.0] - 2026-11-28

### Added

- Static site generator in Go with a single binary and no Node/runtime
  dependency for the site.
- Base OSS: MIT license, security policy, contribution guide, code of conduct,
  CI targets, issue/PR templates, quickstart and third-party notices.
- Release automation: tag-driven workflow that publishes cross-platform
  binaries and `SHA256SUMS`.
- Step-by-step deployment guides for Cloudflare Pages, GitHub Pages, Netlify
  and Vercel.
- Theme overlay with embedded default theme, `theme.yaml`, CSS chunks, islands,
  motion tokens and `godian new-theme` / `--minimal`.
- Content collections (blog, docs, pages), authors, series, taxonomies, RSS,
  Atom, JSON Feed, sitemap, Open Graph images and search index.
- Markdown extensions: callouts, wikilinks, embeds, attributes, checklists,
  math and code highlighting.
- Image pipeline with WebP/AVIF variants, LQIP and responsive `srcset`
  (AVIF opt-in).
- Configurable base path for root or subpath deployments, with verification.
- Native local admin at `/admin` with schema-driven forms, preview, uploads
  and atomic writes.
- Optional static remote admin with Gitea/GitHub providers, PAT login,
  browser-side schema forms, Markdown toolbar, media library, file actions and
  commit-per-save.
- Same-origin `/admin/api` proxy for local development and Cloudflare Pages
  Functions, with path restrictions and no stored tokens.
- Deployment documentation for GitHub Pages, Cloudflare Pages, Netlify and
  Vercel.
- Unit, integration, base-path, admin, proxy and theme tests.

### Fixed

- `godian version` reports the module version from the build info instead of
  always printing `dev` when the binary is not built with `-ldflags`.

### Security

- The remote admin keeps the PAT in `sessionStorage`, uses CSP, sanitizes
  previews, restricts the proxy to the configured repository `contents/` and
  documents Access/Zero Trust for public deployments.
