# Security policy

## Report a vulnerability

Do not open a public issue for a security problem.

Report it privately through [GitHub private vulnerability reporting](https://github.com/LeverageSoftwareGroup/veto/security/advisories/new). Include the Veto version, the command, and the input that causes the problem.

You get a first response within 14 days.

## Supported versions

Only the latest release gets security fixes.

## Scope

Veto reads files and `.veto` configurations. It makes no network requests and never writes to a target. Examples of security problems:

- A crafted file or configuration that makes Veto read outside the target.
- A crafted regex or configuration that makes Veto hang or use unbounded memory.
- A release binary that does not match its published checksum.
