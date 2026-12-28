# dev-flow

**English** | [한국어](README.ko.md)

A terminal pipeline that splits planning, building and review across the coding CLIs you already use, and carries a lesson into your other projects only after you approve it.

Architect (Claude Code) → human approval → Builder (OpenCode) → Verifier (Claude Code), with an automatic feedback loop, an optional local test gate and Git checkpoint/rollback. A separate **PLAN mode** writes Markdown design docs without touching code.

### Lessons you approve

When a task needed a retry, or the verifier still listed issues, a background Curator reads the record and proposes rules and build fixes that could help in other projects.

- **Nothing crosses projects without you.** Candidates wait until you approve, edit, defer or reject them with `dev-flow knowledge review`. Only approved ones reach a prompt in another project, and a rejected rule is not stored again if it comes back under the same title.
- **You see what goes in.** The plan approval screen lists the lessons attached to the task so far, and you can take any of them out before the build starts.
- **Rules that keep failing come back to you.** Once verification has failed in at least three tasks that were using a rule, and those are at least a third of the tasks that used it, it drops behind other matches in search and returns to the review list. The review screen shows how many tasks used the rule and how many of them passed verification.

Approval covers these shared rules. Inside a single project, past plans, results and fixes are reused automatically (`alt+k` turns lessons off for one task).

### Put each role on the plan that suits it

dev-flow is built for people who use coding agents on **flat-rate subscriptions** (a Claude plan, the GLM Coding Plan through OpenCode, and so on) rather than per-token API billing.

- **Planning and review** (Architect, Verifier) are short, judgement-heavy calls. They go to Claude Code by default.
- **Implementation** (Builder) is the long, token-heavy part: reading files, editing, running builds. It goes to OpenCode by default, typically backed by a separate plan such as GLM.
- **When a plan hits its limit**, the same stage moves on to the next CLI if you have set `fallbacks` for that role.

Presets cover Claude Code, OpenCode and Antigravity (`alt+a` or `/agents`), and other CLIs can be set up in the config. To see how the work was split, check the per-role token usage recorded for Claude Code and OpenCode in each task's `_RESULT.json` (see [Token usage](#token-usage)).

> **Note on language:** the TUI follows your locale and the `language` setting (`auto`, `ko` or `en`), so on an English system its labels and messages appear in **English**. Messages that are not translated yet still fall back to Korean, the default agent prompts remain Korean (set `promptLanguage` to `en` for English prompts), and the full Korean reference is [README.ko.md](README.ko.md). See [docs/i18n-policy.md](docs/i18n-policy.md) for the scope.

---

## ⚠️ Read before you run it

- **Agents run with permission checks disabled by default.** The default Claude Code commands use `--dangerously-skip-permissions`, and the default OpenCode builder runs with `--auto`. This means the agents can read, write and delete files and run shell commands in the working directory **without asking**. Run dev-flow only in a repository you can afford to lose changes in, preferably inside a container, VM or disposable checkout, and keep your work committed. You can remove those flags in your config (see [Configuration](#configuration)), at the cost of the agents stopping to ask for permission.
- **dev-flow does not call any model API itself.** It only launches the official CLIs (`claude`, `opencode`, optionally `agy`) as child processes, using whatever login those CLIs already have. You are responsible for following each tool's own terms of service.
- **Headless runs use your plan's limits.** dev-flow drives Claude Code in headless mode (`claude --print`). When you are signed in with a Claude plan, `claude -p` usage currently draws from your subscription limits; run with a Console API key instead and it is billed to that organization (see Anthropic's [Agent SDK and `claude -p` help article](https://support.claude.com/en/articles/15036540-use-the-clau); Anthropic announced a separate programmatic budget earlier in 2026 and then paused it, so check the article for the current rules). OpenCode, Antigravity and the plans behind them have their own limits and terms.
- **Optional auto-commit / auto-push.** With `gitAutoCommit` enabled, dev-flow commits the changes after verification (you review the file list first; sensitive files like `.env` and keys are excluded). `gitAutoPush` is off by default.

---

## How it works

```
┌────────────┐   ┌──────────┐   ┌────────────┐   ┌──────────────┐   ┌────────────┐   ┌──────────┐
│  Phase 1   │   │  Human   │   │  Phase 2   │   │ local tests  │   │  Phase 3   │   │          │
│  Architect │──▶│ approval │──▶│  Builder   │──▶│ (optional)   │──▶│  Verifier  │──▶│   Done   │
│  (plan)    │   │  (HITL)  │   │  (code)    │   │              │   │  (review)  │   │          │
└────────────┘   └──────────┘   └────────────┘   └──────────────┘   └────────────┘   └──────────┘
   claude --print                 opencode run      go test, …        claude --print     rename plan,
   → JSON plan                                                        → JSON verdict     commit, push
                                       ▲                                    │
                                       └──── retry with structured feedback ┘ (up to maxRetries)
```

1. **Architect** turns your requirement into a JSON plan, written into a work folder (`.dev-flow/plans/{date}_{hash}_TEMP/stage1_TEMP.json`). The plan is checked against a minimal schema; invalid output is kept as `.raw.txt` and retried. Large requests are cut into stages (3–4 tasks, about 1,000 lines per run; audits and documentation are sized by reading volume, about 30 items per run) so the builder's context stays small; the remaining stages are saved and continued later with `/next` (see [Multi-stage work](#multi-stage-work)).
2. **Human approval (HITL)**: you choose **Approve**, **Revise plan** or **Abort**. Knowledge items injected into the prompt are listed and can be toggled off one by one.
3. **Builder** implements the plan.
4. **Local pre-verification** (optional, `preVerify`): commands such as `go test ./...` run before the paid verifier. A failure goes straight back to the builder with the exit code and output tail.
5. **Verifier** reviews the change and answers with a JSON verdict (`passed`, `issues`, `fix_requests`, `evidence`). On failure the builder is retried with that structured feedback plus a summary of earlier attempts. When the retry budget runs out you choose **Retry** or **Stop**; nothing is aborted silently.
6. **Done**: the work folder gets its final name (`{date}_{slug}/`), `stage{K}.json` and `stage{K}_RESULT.json` (verdict, attempts, token usage) are written, and (optionally) the changes are committed and pushed.

### Reliability features

- **Checkpoint and rollback**: a Git snapshot is taken before the builder runs; if you stop a task you can roll the working tree back or keep the changes.
- **Session recovery**: if dev-flow crashes, the next start offers to resume or discard the saved session.
- **Usage limits and fallbacks**: usage-limit and server-overload output is detected. If you configured `fallbacks` for that role, the same stage reruns on the next agent (a usage-limit switch sticks for the rest of the task, an overload switch only for that run); otherwise the task pauses with **Retry / Abort**, and the choice survives a restart. When it is the Builder that paused, **Continue with {agent}** hands the step to the agent you use as Planner (Claude Code by default): changed files and the retry budget stay as they are, and the switch lasts for that task only. The button is hidden when that agent has hit the same limit or is not installed.
- **Continue where it stopped**: once the plan is approved, a task that stops at the Builder or the Verifier goes on at that stage. Close the window, press `ctrl+c` or choose **Abort**, start dev-flow again and choose **Resume**: planning is not repeated and the files the Builder changed are kept. Aborted tasks are also in `/works`.
- **Live progress from Claude Code**: `claude --print` alone prints only the final answer, so dev-flow adds `--output-format stream-json --verbose --include-partial-messages` when it runs Claude Code and shows short lines (`📖 Read …`, `📝 Edit …`, `💻 Run …`, plus Claude's own text). Your config file is not changed, so existing configs get it too. Plan files, verdicts and usage-limit detection still use the final answer only; execution logs keep the lines you saw, not the event JSON. A Claude Code that does not know the flags is run once more the previous way.
- **Stall detection and stage timeouts**: optional per-stage time limits and a "no output for N seconds" prompt. While Claude Code is still sending events, a quiet screen does not count as a stall.
- **Knowledge (RAG)**: completed plans, results and failure fixes are stored in a local SQLite database and searched (FTS5 keywords, optional embeddings) for future prompts. A background **Curator** proposes reusable global rules that you approve with `dev-flow knowledge review`. That screen, and the `USED` and `PASS` columns of `dev-flow knowledge list`, show how many tasks used a rule and how many passed. A task counts once however many retries it took; rules you took out before the build and tasks that stopped before a verification result are not counted. Tasks from versions without this count are not included, so a rule with no record shows `-` rather than `0`. The re-review check looks at tasks since the last approval. If later passes bring the failures below a third, the rule leaves the review list and regains its search rank on its own. Failures counted by earlier versions still count as failed tasks.
- **Housekeeping**: old execution logs and orphaned temporary plans are cleaned up once a day at startup (`retention`), and `dev-flow clean` does the same on demand.

---

## Requirements

- **Go** 1.24.2 or newer (to build; the result is a single binary)
- **[Claude Code](https://code.claude.com/docs)** CLI (`claude`), logged in
- **[OpenCode](https://opencode.ai)** CLI (`opencode`), logged in
- Optional: **Antigravity CLI** (`agy`, has built-in presets) or any other CLI you configure as an agent
- Optional: an OpenAI-compatible `/embeddings` endpoint (for example Ollama with `bge-m3`) for semantic search; without it, keyword search is used
- Linux or macOS. Windows builds, but process-group handling is a no-op there.

SQLite is the pure-Go `modernc.org/sqlite`, so no CGO is needed.

---

## Install

```bash
git clone https://github.com/selfesteem/dev-flow.git
cd dev-flow

./install.sh                       # build and install to /usr/local/bin/dev-flow (may need sudo)
./install.sh --test                # run tests first
PREFIX=$HOME/.local ./install.sh   # install to $PREFIX/bin instead
./install.sh --uninstall           # remove
```

Or build manually:

```bash
go build -o dev-flow && ./dev-flow
go run .
```

`go install github.com/selfesteem/dev-flow@latest` will work once the first version tag is published; until then, build from source or use `install.sh`.

## Usage

Run `dev-flow` inside the project you want to work on, type a requirement and press **Enter**.

```bash
cd ~/src/my-app
dev-flow
```

### Keys

| Key | Action |
|---|---|
| `Enter` / `Shift+Enter` | Submit requirement / new line |
| `Tab`, `Enter`, mouse click | Move between and press buttons |
| `alt+p` | Switch BUILD / PLAN mode |
| `alt+o` | Attach a saved PLAN document to the next BUILD task |
| `alt+k` | Turn knowledge injection off/on for this task |
| `alt+a` | Choose which CLI (claude / opencode / agy) runs each role; saved to `.dev-flow/config.json` |
| `alt+n` | Start the next stage of an active multi-stage work item |
| `alt+d` | Show the full diff while reviewing a commit |
| `alt+h` | Toggle the shortcut panel for the current screen |
| `1`–`9`, `a`–`z` | (On the approval screen) exclude/include an injected knowledge item |
| `Ctrl+\` | Toggle mouse text-selection mode |
| `Ctrl+C` | Quit |

Slash commands typed as the whole input: `/exit`, `/quit`, `/plan`, `/build`, `/attach`, `/next`, `/works`, `/kb`, `/agents`, `/version`, `/update`, `/help`. Any other text starting with `/` is treated as a normal requirement.

### PLAN mode

Press `alt+p` to switch to PLAN mode (the mode is remembered across restarts). A Planner agent (Claude Code with `--model opus` by default) writes a Markdown design doc into a work folder (`.dev-flow/plans/{date}_{slug}/PLAN.md`) without modifying code. After you approve it you can commit just that file, then choose **Continue to implementation (BUILD)** to run the normal pipeline with the doc attached. Attached docs are snapshotted into the session (up to 100,000 bytes), so editing or deleting the file later does not affect a running task. In BUILD mode, `alt+o` (or `/attach`) picks any saved PLAN doc to attach.

### Multi-stage work

When a requirement is too big for one run, the Architect plans only the first stage and lists the rest as `next_stages`. After stage 1 passes verification, that list is fixed in the work folder's `work.json`. Each later stage goes through the same approve → build → verify → commit cycle; nothing runs on its own. Start the next stage with the **Next stage (K/N)** button, `/next` or `alt+n` (text in the input box is added as extra instructions), or leave it for later with **Later**. If several work items are open, a picker lists them; `/works` opens that picker without auto-starting anything. In the picker, press `x` twice to abandon an item, or `d` twice to mark one finished outside dev-flow — its remaining stages are recorded as skipped and the work becomes done. The **Mark work complete** button on the stage-done screen does the same.

### Subcommands

```bash
dev-flow knowledge list|add|remove|backfill|reindex|extract|review   # manage the knowledge base
dev-flow clean [--yes] [--older-than 7d] [--all-logs] [--force]     # preview / delete old runtime files
dev-flow version [--check]                                         # build info, check for updates
dev-flow update [--check] [--yes] [--channel commit|release]       # self-update
```

`clean` only previews by default; `--yes` deletes. Files referenced by the current session, tracked by Git, or holding settings and knowledge are never deleted. Exit codes for `version`/`update`: `0` up to date or success, `10` update available (`--check`), `1` error, `2` usage error.

---

## Configuration

Settings are merged in three layers: built-in defaults → global `~/.config/dev-flow/config.json` → project `.dev-flow/config.json`. A layer only overrides the fields it sets; agent entries are merged field by field.

```json
{
  "maxRetries": 3,
  "gitAutoCommit": true,
  "gitAutoPush": false,
  "agents": {
    "architect": {
      "name": "Claude Code",
      "cmd": "claude",
      "args": ["--print", "--dangerously-skip-permissions", "{prompt}", "|", "tee", "{filename}"]
    },
    "builder": {
      "name": "OpenCode",
      "cmd": "opencode",
      "args": ["run", "--agent", "build", "--auto", "{prompt}", "-f", "{filename}"],
      "usePty": true
    },
    "verifier": {
      "name": "Claude Code",
      "cmd": "claude",
      "args": ["--print", "--dangerously-skip-permissions", "{prompt}"],
      "fallbacks": [
        { "name": "OpenCode", "cmd": "opencode", "args": ["run", "--auto", "{prompt}"] }
      ]
    }
  },
  "preVerify": {
    "enabled": true,
    "commands": ["go test ./...", "go vet ./..."]
  },
  "checkpoint": { "enabled": true },
  "timeouts": { "stallSeconds": 45, "stages": { "builder": 600 } },
  "rag": { "enabled": true, "embedding": { "enabled": false } }
}
```

- **Agents** (`architect`, `builder`, `verifier`, `planner`, `curator`): any CLI works. Placeholders: `{prompt}`, `{filename}` (plan output file), `{prompt_file}`. A trailing `| tee {filename}` is handled inside dev-flow, not by a shell. `promptInput` chooses how the prompt is passed: `arg`, `stdin` (default for the Claude roles) or `file`; prompts over 32 KB fall back to a temp file automatically.
- **Removing the permission bypass**: delete `--dangerously-skip-permissions` / `--auto` from the args. Expect the agents to block on permission prompts, so this mostly makes sense together with the CLIs' own allow-lists.
- **Turning live progress off**: add `"--output-format", "text"` to a Claude role's args. dev-flow never changes args that already set `--output-format`, commands not named `claude`, or args piped into another program.
- **`fallbacks`**: alternative agents for a role, used automatically when the current one hits a usage limit or a server-capacity error. `[]` turns fallbacks off; the curator role has none.
- **`preVerify`** (off by default), **`checkpoint`** (on), **`timeouts`** (off), **`retention`** (on), **`update`** (startup check on), **`rag`** (on, keyword search): see [README.ko.md](README.ko.md) and [CLAUDE.md](CLAUDE.md) for every field.
- **`language` / `promptLanguage` / `agentLocale`**: UI language (`auto`, `ko`, `en`), agent prompt language (`ko` or `en`, independent of the UI), and the child agents' locale (`force` keeps `LANG=ko_KR.UTF-8`; `inherit` passes your locale through only when it is UTF-8).

## Token usage

When a stage passes verification, dev-flow adds up the tokens each role used and writes them to the `usage` field of `_RESULT.json` (input, output, cache read/write, reasoning, API calls, sub-agent sessions, models), and logs one line such as `📊 토큰 사용량: architect(claude) 12k · builder(opencode) 6.6M · …`. dev-flow only sees the agents' text output, so it reads the CLIs' own local records instead: Claude Code's `~/.claude/projects/…/*.jsonl` and OpenCode's `~/.local/share/opencode/opencode.db`, filtered by each run's start/end time and working directory. Other CLIs (such as `agy`) are marked as unsupported in `notes`. If you use the same CLI in the same directory at the same time outside dev-flow, that usage is counted too.

**A measured example**: one task in a PHP project, which passed on the second verification.

| Role | CLI (model) | Total | Excluding cache reads |
|---|---|---:|---:|
| Architect | claude (Opus 5.5) | 0.58M | 95k |
| Builder | opencode (GLM-5.4) | 8.57M | 470k |
| Verifier | claude (Sonnet 5.6) | 1.67M | 221k |

Across five tasks in that project with the same Builder, the Builder accounted for 79–95% of all tokens (60–84% excluding cache reads). Most of the total is cache reads, and token counts are not the same as what a plan deducts from its limit. Expect different numbers for other tasks and models. This is not a comparison of CLIs: each role did different work.

What the numbers leave out:

- **Aborted tasks**: usage is written only when verification passes, so a task you abort is not recorded in any result file.
- **Per-CLI split**: if a role switches CLI mid-task (a fallback or **Continue with {agent}**), its `cli` reads `opencode+claude` and the tokens are one combined sum.
- **PLAN mode**: it has no result file, so its usage is not recorded.

## Runtime files

Everything dev-flow writes lives under `.dev-flow/` in your project: `plans/` (one folder per work item with `work.json`, `PLAN.md`, `stage{K}.json` and `stage{K}_RESULT.json`, meant to be committed; older flat `AI_PLAN_*.json` / `PLAN_*.md` files are still read), `logs/` (error log, `events.jsonl`, raw agent output per run), `state.json` (session), `mode` (saved BUILD/PLAN mode), `knowledge.db` (project knowledge), `config.json`. Global knowledge is in `~/.config/dev-flow/knowledge.db`. Runtime logs and databases are excluded from auto-commits.

## Project layout

```
main.go, mainmodel*.go   Bubble Tea app (Elm architecture); UI only
internal/workflow        pure pipeline domain: state transitions, retries, prompts
internal/agent           process runner, adapters, plan/verdict parsing, pre-verify
internal/git             status, sensitive-file filter, checkpoint/rollback, commit
internal/config          layered config, per-role CLI presets
internal/knowledge, rag  knowledge store, search, curator
internal/session         crash-safe session file
internal/usage           per-role token usage from the CLIs' local records
internal/housekeeping    retention / cleanup engine
internal/update*, cleancli  self-update and cleanup subcommands
```

## Contributing

Issues and pull requests are welcome. Please open an issue to discuss larger changes first. Run `go test ./...` and `go vet ./...` before submitting.

## License

[MIT](LICENSE)
