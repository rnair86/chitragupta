# Chitragupta

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="images/logo-stacked-dark.webp">
    <source media="(prefers-color-scheme: light)" srcset="images/logo_stacked_light.jpeg">
    <img alt="Chitragupta" src="images/logo.png" width="360">
  </picture>
</p>

Chitragupta is a self-hosted, multi-user career profile store and tailored document renderer. Local AI agents tailor resumes and cover letters over Streamable HTTP MCP (`/mcp`); the server stores, searches, versions and renders. The design is in [`docs/system_design.md`](docs/system_design.md).

## Status: pre-release

Chitragupta is at 0.x and the app is not built yet. Until 1.0:

* Database files are disposable. A 0.x database does not upgrade to 1.0, and a 1.0 binary refuses one with a "start fresh" message. Do not keep data you cannot recreate.
* Development and tests use a fictional seed profile. Never put real personal data in the repository.

## Quick start (Docker)

CI builds and tests the image but does not publish it yet, and the admin settings below arrive with Phase 3. Before v1.0.0 the registry has no `:latest` or `:stable` tag; use `:edge` or a `vX.Y.Z-rc.N` tag. The settings below are the ones the app requires, so you can plan your deployment now.

```bash
docker run -d --name chitragupta \
  -p 8080:8080 \
  -v chitragupta-data:/data \
  -e APP_BASE_URL=http://localhost:8080 \
  -e ADMIN_USERNAME=admin \
  -e ADMIN_PASSWORD='choose-a-long-password' \
  ghcr.io/rnair86/chitragupta:edge
```

| Setting | Required | Meaning |
| --- | --- | --- |
| `APP_BASE_URL` | yes | The URL users type in the browser. Requests with a different `Host` are rejected. |
| `ADMIN_USERNAME` | yes on first start | Name of the admin account. |
| `ADMIN_PASSWORD` | yes on first start | Password for the admin account. Used only when no admin exists yet; a changed value never overwrites a rotated password. |

The container runs as UID 65532, so a bind-mounted data folder must be owned by that user. Plain HTTP on a trusted LAN is supported (`COOKIE_SECURE=false` is the default). All other settings are listed in design section 11.

## Who can see your data

The admin account manages the instance: it creates users, resets passwords and downloads backups. It cannot use profile, document or MCP routes, but because the admin controls the host and can download backups, **the admin can access all stored data through the database**. Only run an instance for people who trust whoever administers it.

## Backups and recovery

Backups are SQLite files in `DATA_DIR/backups/`. Treat them as sensitive because they contain the instance's data.

* `chitragupta backup` writes a verified copy of a running instance and prints its path. It keeps the newest five manual backups by default. Set `BACKUP_KEEP_MANUAL` to change that count.
* The app takes one pre-upgrade backup automatically when a new version first starts on an existing database. If the upgrade fails, the error names that backup. It keeps the newest five by default; set `BACKUP_KEEP_PRE_UPGRADE` to change that count.
* `chitragupta restore <file>` restores a backup. Stop the server first; it exits with "server is running" otherwise. For example: `docker compose run --rm app restore <file>`.
* To roll back an upgrade, restore the pre-upgrade backup and start the older image tag.
* Never copy the live database file by hand. Copying backups off-host is your job; the admin download button supports it.

Details: design section 11.2.

## Development on Windows

Required tools:

| Tool | Version |
| --- | --- |
| Go | 1.27.x |
| Node.js | 26.x |
| pnpm | the version pinned by `packageManager` in `frontend/package.json` |
| Typst | 0.15.1 exactly, on `PATH` |
| PowerShell | 7 or newer, for the check script |

Verify your setup (it installs nothing):

```powershell
pwsh -File scripts/check-dev-tools.ps1
```

It names each failed check and exits nonzero. Bundled fonts are fetched into the gitignored `build/.cache/` by `build/fetch.sh fonts build/.cache/fonts`. It is a shell script, so run it from Git Bash or WSL, not directly from PowerShell.

Local `pnpm test:e2e` uses the fetched `build/.cache/fonts` directory for PDF export. Set `BUNDLED_FONTS_DIR` to an absolute path if you keep the bundled fonts elsewhere.

`go test -race` needs CGO and a C compiler. If none is installed, run `go test ./...` locally and rely on CI, which always runs `-race`.

Work happens in a git worktree under `.worktrees/`, never on `main`. Read [`AGENTS.md`](AGENTS.md) for the coding rules, and fill in the pull request template with your CI and manual checks.

## License

GPL-3.0. See [`LICENSE`](LICENSE) and [`THIRD_PARTY_NOTICES`](THIRD_PARTY_NOTICES).
