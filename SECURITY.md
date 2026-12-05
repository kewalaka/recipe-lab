# Security Policy

## Supported Versions

Recipe Lab is continuously deployed from the `main` branch. Security fixes are applied only to the latest commit on `main`.

| Version | Supported |
| --- | --- |
| `main` (latest) | Yes |
| Older commits / tags | No |

## Reporting a Vulnerability

Please **do not** report security vulnerabilities through public GitHub issues.

Instead, report vulnerabilities privately using **GitHub Private Vulnerability Reporting**:

1. Open the repository's **Security** tab.
2. Select **Advisories** → **Report a vulnerability**.
3. Include a clear description of the issue, reproduction steps or proof of concept, and potential impact.

If Private Vulnerability Reporting is unavailable, please reach out to the repository maintainer via their GitHub profile (`@kewalaka`).

## Response Expectations

This is a personal household project maintained on a best-effort basis:

- **Acknowledgement:** We aim to acknowledge reports within 7 days.
- **Remediation:** Confirmed issues will be triaged and patched on `main` as soon as practical, with credit given in the advisory if desired.

## Scope Notes

Please avoid automated load testing or credential stuffing against live deployments, and report vulnerabilities in upstream dependencies (such as Litestream, Azure services, or Cloudflare) to their respective maintainers.
