# Security Policy

## Supported versions

The latest release on the default branch receives security fixes. Older releases may not receive backports.

## Reporting a vulnerability

Please do not open a public issue for an exploitable vulnerability. Contact the repository maintainers privately with a description, affected version or commit, reproduction steps, and impact. Remove API keys, cookies, and personal data from all reports.

LeadForge is a local tool. Reports involving a target website should include evidence that testing was authorized and stayed within the target's rules.

## Secret handling

LeadForge supports environment variables and a local config file. Never commit `~/.leadforge/config.json`, API keys, exported lead data, or captured website content. Rotate any credential that may have been exposed.
