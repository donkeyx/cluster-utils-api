# Security Policy

## Supported versions

Security fixes land on the latest release and on `master`. Older tags are not patched.

## Reporting a vulnerability

Do not open a public GitHub issue for a security report.

Use GitHub private vulnerability reporting:

https://github.com/donkeyx/cluster-utils-api/security/advisories/new

Include the affected version or image tag, reproduction steps, and impact. You should get an acknowledgement within a few days.

## Scope

This repository ships a cluster debug API, not a public SaaS. `/a/*` is bearer-protected because those routes dump process env, change probe state, and proxy arbitrary URLs. Do not expose the service to the internet without an additional auth layer.

Published images are built from this repository. Report image or dependency issues through the same private channel.
