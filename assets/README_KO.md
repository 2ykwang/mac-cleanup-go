<div align="center">
  <h1>mac-cleanup-go</h1>
  <p>터미널에서 macOS 캐시와 불필요한 파일을 확인하고 정리합니다.</p>
  <p>
    <a href="https://github.com/2ykwang/mac-cleanup-go/releases"><img src="https://img.shields.io/github/v/release/2ykwang/mac-cleanup-go" alt="GitHub Release"></a>
    <a href="https://github.com/2ykwang/mac-cleanup-go/actions/workflows/test.yml"><img src="https://github.com/2ykwang/mac-cleanup-go/actions/workflows/test.yml/badge.svg" alt="CI"></a>
  </p>
  <p><a href="../README.md">English</a> | <a href="README_KO.md">한국어</a></p>
</div>

```bash
brew install mac-cleanup-go
mac-cleanup
```

![demo](demo.gif)

## 정리 대상

| 분류 | 항목 |
| --- | --- |
| **개발 도구** | Xcode, Docker, Homebrew, npm, pnpm, pip, uv, Go, Gradle, Hugging Face |
| **에디터와 AI** | JetBrains, VS Code, Cursor, Claude Code와 Codex 이전 버전 |
| **브라우저** | Chrome, Safari, Firefox, Edge, Arc, Dia |
| **앱** | Slack, Discord, Spotify, Notion, Figma |
| **시스템** | 휴지통, 로그, 앱 캐시, 오래된 다운로드 |

전체 목록은 `mac-cleanup targets`로 확인할 수 있습니다.

## 사용법

1. `Space`로 정리할 항목을 선택합니다.
2. `Enter`로 미리보기를 열고, 남길 항목은 `Space`로 제외합니다.
3. `y`를 누르고 확인 창에서 정리를 진행합니다.

> [!NOTE]
> 휴지통처럼 접근이 제한된 경로를 정리하려면 `시스템 설정 > 개인정보 보호 및 보안 > 전체 디스크 접근 권한`에 터미널을 추가하면 됩니다.

<details>
<summary><strong>업데이트, 디버그</strong></summary>

- 업데이트: `mac-cleanup update` 또는 `brew upgrade mac-cleanup-go`
- 디버그 모드: `mac-cleanup --debug` (로그는 `~/.config/mac-cleanup-go/debug.log`에 저장)

</details>

## 위험도

![list view](list_view.png)

| 위험도 | 설명 |
| --- | --- |
| **● Safe** | 자동으로 다시 생성되는 캐시와 로그 |
| **○ Moderate** | 다시 내려받거나 로그인해야 할 수 있음 |
| **▲ Risky** | 사용자 데이터가 포함될 수 있어 기본으로 제외됨 |

> [!IMPORTANT]
> 기본적으로 정리한 항목은 휴지통으로 이동합니다. 휴지통, Docker, Docker Volumes 등 일부 항목만 영구 삭제되며, 확인 창에서 따로 표시합니다.

## CLI

```bash
mac-cleanup scan                            # 대상별 용량 확인 (읽기 전용)
mac-cleanup clean npm go-build --dry-run    # 정리할 내용 미리보기
mac-cleanup clean npm go-build              # 확인 후 정리
```

<details>
<summary><strong>옵션</strong></summary>

- `scan <id> --items`: 대상에 포함된 항목을 용량순으로 보여 줍니다. (기본 20개, `--limit 0`이면 전체)
- `--older-than 30d`: 수정한 지 30일이 넘은 항목만 스캔하거나 정리합니다.
- `clean --item <path>`: 지정한 항목만 정리합니다. Risky 대상은 이 옵션으로만 정리할 수 있습니다.
- `select`: 정리할 대상을 저장합니다. 저장한 대상은 `clean --selected`로 정리합니다.
- `--json`: 결과를 JSON으로 출력합니다.

</details>

## AI 에이전트 통합

Claude Code, Codex 같은 코딩 에이전트에서 사용할 수 있는 [Agent Skill](https://agentskills.io)을 제공합니다.

```bash
npx skills add 2ykwang/mac-cleanup-go --skill mac-cleanup -g
```

> "맥에서 정리할 수 있는 캐시를 찾아서 보여줘."

이 스킬을 쓰면 에이전트가 지울 항목을 먼저 보여 주고, 승인을 받은 뒤에만 삭제합니다.

<details>
<summary><strong>npx 없이 설치</strong></summary>

```bash
mkdir -p ~/.claude/skills/mac-cleanup
mac-cleanup skill > ~/.claude/skills/mac-cleanup/SKILL.md
```

</details>

## 대안 오픈소스

- [mac-cleanup-py](https://github.com/mac-cleanup/mac-cleanup-py) - Python cleanup script for macOS
- [Mole](https://github.com/tw93/Mole) - Deep clean and optimize your Mac

## License

MIT
