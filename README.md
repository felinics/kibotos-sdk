<div align="center">
  <img src="./assets/logo.svg" alt="Kibotos" width="72" height="72" />
  <h1>Kibotos</h1>
  <p>
    <a href="https://docs.kibo.to"><img src="https://img.shields.io/badge/Docs-docs.kibo.to-0F172A?style=flat-square" alt="Docs" /></a>
    <a href="./sdks/typescript"><img src="https://img.shields.io/badge/TypeScript-%40kibotos%2Fsdk-3178C6?style=flat-square&logo=typescript&logoColor=white" alt="TypeScript SDK" /></a>
    <a href="./sdks/python"><img src="https://img.shields.io/badge/Python-kibotos-3776AB?style=flat-square&logo=python&logoColor=white" alt="Python SDK" /></a>
    <a href="./sdks/go"><img src="https://img.shields.io/badge/Go-sdks%2Fgo-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go SDK" /></a>
    <a href="./cli"><img src="https://img.shields.io/badge/CLI-kibo-111827?style=flat-square" alt="kibo CLI" /></a>
    <a href="./LICENSE"><img src="https://img.shields.io/badge/License-MIT-22C55E?style=flat-square" alt="MIT License" /></a>
  </p>
  <p>Official Community and Developer Ecosystem for Kibotos</p>
</div>

---

## SDK

Install the official Kibotos SDK for your language:

**Python**

```bash
pip install kibotos
```

**Go**

```bash
go get github.com/felinics/kibotos-sdk/sdks/go
```

**TypeScript / JavaScript**

```bash
npm install @kibotos/sdk
```

For quickstarts, full method references, versioned guides, and API documentation, visit the [Kibotos Documentation](https://docs.kibo.to/en/docs/sdk) (or jump straight to [TypeScript](https://docs.kibo.to/en/docs/sdk/typescript) · [Python](https://docs.kibo.to/en/docs/sdk/python) · [Go](https://docs.kibo.to/en/docs/sdk/go) · [API Reference](https://docs.kibo.to/en/docs/api)).

## Kibotos Client

`kibo` is the official command-line client for Kibotos — built for both humans and AI coding agents.

### Use Kibotos with your agent

Copy and paste the following prompt to your AI coding agent (Claude Code, Codex, Cursor, Antigravity, etc.) to install the **`use-kibo`** skill from this repository. Use it again to update the skill:

```text
Please install or update the `use-kibo` agent skill from https://github.com/felinics/kibotos-sdk by running:

npx skills add felinics/kibotos-sdk --skill use-kibo -g -y

If an older copy of `use-kibo` is left in your own skills directory, delete it. Then check whether the `kibo` CLI is installed and authenticated by running `kibo whoami --json`, and guide me through installing or logging in if needed.
```

### Install and use `kibo` manually

Install the prebuilt `kibo` binary on macOS or Linux (downloads from [GitHub Releases](https://github.com/felinics/kibotos-sdk/releases) and verifies `SHA256SUMS`):

```bash
curl -fsSL https://raw.githubusercontent.com/felinics/kibotos-sdk/main/install.sh | sh
```

To pin a version or choose a custom directory, pass `--version <ver>` or `--dir <path>` via `sh -s --`. Windows `.zip` archives and manual downloads are available on [GitHub Releases](https://github.com/felinics/kibotos-sdk/releases).

Run `kibo update --check` to check for a newer stable release, or `kibo update` to install it. If your version predates this command, run the installer again.

Sign in to your Kibotos account (opens a browser authorization flow and saves a local profile) and spin up your first workspace:

```bash
# Authenticate via browser Device Flow (or pass --api-key kb_...)
kibo login

# Verify your active profile and available zones
kibo whoami

# Create a workspace and wait until it is available
kibo workspace create --template kibotos-coding --name my-sandbox --wait

# Copy your files and run a command
kibo cp ./src my-sandbox:project
kibo exec my-sandbox --workdir project -- python3 main.py

# Build a template of your own from a Containerfile
kibo template build ./app --display-name App

# Expose a port over a temporary HTTPS URL
kibo exposure create <workspace_id> 8080
```

See the full [Kibotos Client (`kibo`) Documentation](https://docs.kibo.to/en/docs/sdk/cli) for profiles, volumes, network policies, `--json` scripting mode, and exit codes.
