# Changelog

All notable changes to this project are documented here. GitHub Releases use
the matching version section when present, otherwise the Unreleased section,
and always append generated notes. After tagging, rename Unreleased to that
version so later tags do not reuse these notes.

## Unreleased

Security and maintenance release after v2.5.5.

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

### Compatibility

- The published image has **no shell**. `kubectl exec … -- sh` into this
  container fails; use the pair cluster-utils image for a shell.
- The container runs as **uid 65532**. Workloads that assumed root, or that
  mount root-owned writable paths, must match that uid. The app does not
  write to disk.
- Gin 1.13 makes `Engine.Run` apply a **10s `ReadHeaderTimeout`**. Clients
  that stall before finishing request headers are closed.
- `/echo` (`r.Any`) now also accepts HTTP **QUERY**.
