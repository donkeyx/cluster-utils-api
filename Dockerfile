# Digest-pinned builder. Tag is kept for humans; Renovate can bump both.
FROM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS builder
WORKDIR /app

# Cache module downloads when only source changes
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Reproducible image build: locked modules only (no go get -u)
RUN make build

# Distroless has no shell, so assemble PATH aliases here. Copying this tree
# keeps a single binary plus symlinks (node/npm) instead of four full copies.
RUN mkdir -p /out/app /out/usr/local/bin \
	&& cp /app/bin/cu-api /out/app/cu-api \
	&& ln -s /app/cu-api /out/usr/local/bin/cu-api \
	&& ln -s /app/cu-api /out/usr/local/bin/node \
	&& ln -s /app/cu-api /out/usr/local/bin/npm

# Runtime: distroless static (CA certs for HTTPS proxy/OTLP, no shell, no package manager).
# The process is CGO_ENABLED=0, so it does not need Debian userland, perl, or glibc.
# :nonroot is uid/gid 65532. Digest pin avoids the floating debian:stable-slim tag.
FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
WORKDIR /app

LABEL org.opencontainers.image.source=https://github.com/donkeyx/cluster-utils-api
LABEL maintainer="David Binney <donkeysoft@gmail.com>"

# Copy the assembled tree so PATH aliases remain symlinks to one binary.
COPY --from=builder /out/ /

# Numeric USER so Kubernetes runAsNonRoot can verify the identity without NSS.
USER 65532:65532
EXPOSE 8080
ENTRYPOINT [ "/app/cu-api" ]
