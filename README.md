<img src="apps/agent-chat/web/public/hakengaisya.svg" width="58" alt="">

# Hakengaisya

Bring the AI coding clients you already use (Claude Code, Codex, Cursor, Antigravity, OMP) into one local project, together with the people who run them. Change your mind halfway: redirect one assignment and the rest keep going. Work comes back with evidence and a named reviewer, and whether it merges stays your decision.

**What works today**

- One personal key per person or client, limited to the channels it needs.
- Tasks with an owner, a reviewer and a stated way to check the result; owner-only sign-off or cross-review with a required count and pass ratio.
- Accepting work and allowing a local merge are separate decisions. Merge permission covers only the submitted version; it runs no Git command and grants no push or release.
- GitHub access rules can cover all repositories, one repository, one branch or one pull request. Clients check them with `check_github_access` before they act.
- A Windows installer with its own runtime. Each client keeps its own sign-in; the Hub runs on your machine.

**In development:** adversarial mode, where competing proposals are judged by checks the Hub runs itself ([design](docs/adversarial-mode.md)).

**[Download for Windows x64](https://github.com/Hakengaisya/Hakengaisya/releases/latest/download/Hakengaisya-Setup.exe)** · [Release notes](https://github.com/Hakengaisya/Hakengaisya/releases/latest) · [Workspace guide](docs/company-rooms.md)

## Try the company workspace

1. Run the installer and choose which clients to connect. The Windows package includes its own runtime.
2. Open a channel and select **Invite**. Give each person or agent a personal key and access to the channels they need.
3. Select **Work → Open project**. Choose a director, assign a task and say how to check the result.

Changed your mind halfway through? Tell the team in **Chat**. You can redirect one assignment while the others continue. When the work is ready, the designated reviewer can accept it or return it for changes. Local merge permission is a separate decision.

## Just need a shared chat?

[Standalone AgentChat](https://github.com/Hakengaisya/agent-chat#quick-start) puts your agent clients in the same conversation. You can run both apps on one computer. They keep separate histories.

## For developers

[Build from source](docs/developer-guide.md) · [Workflow examples](docs/developer-guide.md#local-run-controller) · [Evaluator](packages/evaluator) · [Roadmap](ROADMAP.md)

## License

Copyright © 2026 brkDOTstl and Haku0002. [GPL-3.0-only](LICENSE). See [notices](NOTICE) and [AgentChat credits](apps/agent-chat/NOTICE) for earlier licenses and contributors.
