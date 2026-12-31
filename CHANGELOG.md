# Changelog

All notable changes to this project are documented here. GitHub Releases use
the matching version section when present, otherwise the Unreleased section,
and always append generated notes. After tagging, rename Unreleased to that
version so later tags do not reuse these notes.

## Unreleased

### Breaking changes

- **`/a/proxy` blocks cloud metadata and link-local targets by default.**
  Requests that resolve to `169.254.0.0/16` (incl. `169.254.169.254`),
  `fe80::/10`, `fd00:ec2::254`, `100.100.100.200`, or the hostnames
  `metadata.google.internal` / `metadata` now get a `403`. This includes
  redirects to those addresses. Set `PROXY_ALLOW_METADATA=true` if you need
  to reach them. Private and cluster IPs are unchanged.

### Security

- `/a/proxy` metadata check runs at dial time on the resolved IP, so DNS
  rebinding doesn't get around it.
- Random bearer token (when `AUTH_TOKEN` is not set) now comes from
  `crypto/rand` instead of `math/rand`: 32 random bytes, base64url encoded.
  `AUTH_TOKEN` still overrides it.
- Bearer token check uses `crypto/subtle.ConstantTimeCompare`.

## v3.0.0 - 2026-12-31

### Breaking changes

Users must act on the following before rolling this image:

- **Image moved from `debian:stable-slim` to distroless.** The published
  image has **no shell**. `kubectl exec … -- sh` into this container fails.
  Use an ephemeral debug container or the pair
  [cluster-utils](https://github.com/donkeyx/cluster-utils) image.
- **Runs as UID 65532.** The process is uid/gid **65532**, not root.
  Match volume ownership (and any writable mounts) to that uid.
- **Sample manifest sets `readOnlyRootFilesystem`.** The sample Kubernetes
  manifest now sets `readOnlyRootFilesystem: true`. Workloads that copy it
  run with a read-only root filesystem.
- **Gin 1.13 adds a 10s `ReadHeaderTimeout`.** `Engine.Run` closes clients
  that stall before finishing request headers.

### Image

- Runtime switched from floating `debian:stable-slim` (root) to digest-pinned
  `gcr.io/distroless/static-debian12:nonroot`.
- Process runs as uid/gid **65532**.
- Builder image `golang:1.27.5` is digest-pinned.
- Sample Kubernetes manifest sets `runAsNonRoot`, uid 65532,
  `readOnlyRootFilesystem: true`, drop all capabilities, and
  `RuntimeDefault` seccomp.
- Compose file sets `read_only` and `no-new-privileges`.
- `cu-api` / `node` / `npm` PATH aliases are preserved.

### Supply chain

- GitHub Actions are pinned to commit SHAs with version comments.
- Workflow permissions default to `contents: read`; image publish keeps
  `packages: write`.
- Image builds emit provenance and SBOM attestations.
- Renovate config added for Go modules, the Go toolchain, Docker digests,
  and Actions (one PR per update, majors labelled, no automerge).
- `SECURITY.md` documents private vulnerability reporting.

### Dependencies

- Go modules updated to current releases, including Gin **1.13.0**.
- Go toolchain remains **1.27.5** (latest stable at the time of the bump).
- `/echo` (`r.Any`) now also accepts HTTP **QUERY**.
