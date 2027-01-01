<div align="center">
  <h1>mac-cleanup-go</h1>
  <p>Review and clean macOS caches and leftover files from the terminal.</p>
  <p>
    <a href="https://github.com/2ykwang/mac-cleanup-go/releases"><img src="https://img.shields.io/github/v/release/2ykwang/mac-cleanup-go" alt="GitHub Release"></a>
    <a href="https://github.com/2ykwang/mac-cleanup-go/actions/workflows/test.yml"><img src="https://github.com/2ykwang/mac-cleanup-go/actions/workflows/test.yml/badge.svg" alt="CI"></a>
  </p>
  <p><a href="README.md">English</a> | <a href="assets/README_KO.md">한국어</a></p>
</div>

```bash
brew install mac-cleanup-go
mac-cleanup
```

![demo](assets/demo.gif)

## What it cleans

| Group | Targets |
| --- | --- |
| **Development** | Xcode, Docker, Homebrew, npm, pnpm, pip, uv, Go, Gradle, Hugging Face |
| **Editors & AI** | JetBrains, VS Code, Cursor, old Claude Code and Codex releases |
| **Browsers** | Chrome, Safari, Firefox, Edge, Arc, Dia |
| **Apps** | Slack, Discord, Spotify, Notion, Figma |
| **System** | Trash, logs, app caches, old downloads |

Run `mac-cleanup targets` to see the full list.

## Usage

1. Press `Space` to select targets.
2. Press `Enter` to preview, and `Space` to exclude items you want to keep.
3. Press `y` and confirm to clean.

> [!NOTE]
> To clean restricted locations such as Trash, add your terminal under `System Settings > Privacy & Security > Full Disk Access`.

<details>
<summary><strong>Update and debug</strong></summary>

- Update: `mac-cleanup update` or `brew upgrade mac-cleanup-go`
- Debug mode: `mac-cleanup --debug` (writes logs to `~/.config/mac-cleanup-go/debug.log`)

</details>

## Safety levels

![list view](assets/list_view.png)

| Level | Meaning |
| --- | --- |
| **● Safe** | Auto-regenerated caches and logs |
| **○ Moderate** | May require re-downloading or signing back in |
| **▲ Risky** | May contain user data; excluded by default |

> [!IMPORTANT]
> Items are moved to Trash by default. Only a few targets, such as Trash, Docker, and Docker Volumes, are deleted permanently and are marked in the confirmation screen.

## CLI

```bash
mac-cleanup scan                            # Show size per target (read-only)
mac-cleanup clean npm go-build --dry-run    # Preview what will be cleaned
mac-cleanup clean npm go-build              # Clean after confirmation
```

<details>
<summary><strong>Options</strong></summary>

- `scan <id> --items`: List items in a target by size (top 20 by default, `--limit 0` for all).
- `--older-than 30d`: Scan or clean only items last modified over 30 days ago.
- `clean --item <path>`: Clean a specific item. Required for Risky targets.
- `select`: Save default targets to clean later with `clean --selected`.
- `--json`: Output results as JSON.

</details>

## AI agent integration

mac-cleanup-go includes an [Agent Skill](https://agentskills.io) for coding agents like Claude Code and Codex.

```bash
npx skills add 2ykwang/mac-cleanup-go --skill mac-cleanup -g
```

> "Show me what caches I can clean up on my Mac."

The skill has the agent preview what will be deleted and wait for your approval before cleaning.

<details>
<summary><strong>Install without npx</strong></summary>

```bash
mkdir -p ~/.claude/skills/mac-cleanup
mac-cleanup skill > ~/.claude/skills/mac-cleanup/SKILL.md
```

</details>

## Alternatives

- [mac-cleanup-py](https://github.com/mac-cleanup/mac-cleanup-py) - Python cleanup script for macOS
- [Mole](https://github.com/tw93/Mole) - Deep clean and optimize your Mac

## License

MIT
