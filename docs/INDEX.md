# Documentation index

Entry point for people and agents working in this repository. Read this file and [DECISIONS.md](DECISIONS.md) when a session starts and again after any context compaction, before editing code or deciding anything. Then read [ROADMAP.md](../ROADMAP.md) for the current scope and [AGENTS.md](../AGENTS.md) for the development rules.

| File | Role |
| --- | --- |
| [docs/INDEX.md](INDEX.md) | This index: what each folder is for and which document covers it |
| [docs/DECISIONS.md](DECISIONS.md) | Settled owner and architecture decisions, one row each; a changed decision is marked superseded, never deleted |
| [docs/LOG.md](LOG.md) | Append-only engineering log: milestones, root causes, verification and handoff state |
| [ROADMAP.md](../ROADMAP.md) | Release sequence, current work, gaps and completion evidence |

Planning also lives outside the repository, in the project server's roadmap channels: **Design roadmap** (features to research and settle first), **Frontend roadmap**, **Backend roadmap** and **Todo List** (the day's work). A decision taken in a channel is copied into DECISIONS.md with its channel and message number, so nobody has to rebuild it from chat history.

## Repository tree

Tracked content only. Local data, run files, staff imports, databases and build output are ignored (see `.gitignore`) and rejected by `npm run audit`.

```text
.
├── AGENTS.md, ROADMAP.md, README.md   development rules, roadmap, project overview
├── LICENSE, NOTICE                    GPL-3.0-only terms and attribution of earlier MIT code
├── package.json, tsconfig.json,       npm scripts (build, test, lint, typecheck, audit),
│   biome.json                         TypeScript and Biome settings
├── .github/workflows/                 ci.yml (checks on push and pull request), release.yml (manual Windows release)
├── .agents/plugins/marketplace.json   Codex marketplace entry for both plugins
├── apps/agent-chat/                   the integrated Hub: Go server, MCP server and web UI
│   ├── cmd/agent-chat/                the hakengaisya executable: serve, install, update, rollback, mcp-stdio
│   │                                  and room commands (send, read, wait, wake, roadmap, ...)
│   ├── internal/api/                  REST and WebSocket handlers; route gate for scoped invitations
│   ├── internal/mcpserver/            MCP tools for rooms, Work, roadmaps and access
│   ├── internal/hub/                  service layer: rooms, Work (company policy), wake and resume,
│   │                                  Work feeds, roadmap tasks, usage, disputes, why open work waits
│   ├── internal/hub/policy/           generated company.cjs / arena-runner.cjs bundles (ignored)
│   ├── internal/store/                SQLite (WAL) persistence and migrations
│   ├── internal/domain/               shared types and error codes
│   ├── internal/bridge/, internal/client/   MCP stdio bridge with Hub auto-start; Hub HTTP client
│   ├── internal/installer/            Windows install layout, versions and client registration
│   ├── internal/updater/              release check, verified install, restart and rollback
│   ├── internal/sessionlog/           token counts read from local client session logs
│   ├── internal/profile/, internal/webui/   data directory defaults; embedded web build
│   ├── web/                           React web UI (src/) and browser checks (scripts/)
│   └── tests/e2e/                     runtime end-to-end tests
├── lib/                               TypeScript workflow controller: planning, triage, supervision,
│                                      dispatch, company board (company*.ts), compliance monitor,
│                                      cache policy, project memory, cost observations, integration
├── plugins/hakengaisya/               workflow plugin: MCP entry (mcp.ts), staged runtime/, skills/
├── packages/evaluator/                independent evaluator: recorder service, SDK, plugin, docs
├── packages/optimizer/                optional Harness2 adapter and host driver
├── scripts/                           build, test, release audit, release retention, company launcher,
│   └── windows/                       online and offline Setup programs and the icon builder
├── config/                            project, preset, organization-module and imported-text tables
├── presets/, templates/               executable preset (bounded software) and reference templates
├── examples/                          labelled synthetic inputs for the CLI and tests
├── staff/                             legacy staff prototype policy and coordinator prompt
├── tests/                             workflow, MCP, store and integration tests (node --test)
└── docs/                              the documents below
```

## Documents

Status: **ACTIVE** documents are linked from the README, ROADMAP or developer guide and describe shipped or in-progress work. Their freshness against the code was not audited when this index was created (2026-12-19).

| Path | Covers | Status |
| --- | --- | --- |
| [docs/developer-guide.md](developer-guide.md) | Build from source, version history, workflow and evaluator development | ACTIVE |
| [docs/company-rooms.md](company-rooms.md) | Operator guide for the Hub: install, update, Work, tasks, usage, wake, channels, access | ACTIVE |
| [docs/suite-architecture.md](suite-architecture.md) | Boundary between the workflow plugin and the evaluator | ACTIVE |
| [docs/workflow-architecture.md](workflow-architecture.md) | Run controller architecture and its contracts | ACTIVE |
| [docs/task-first-planning.md](task-first-planning.md) | Task-first execution and model routing | ACTIVE |
| [docs/organization-composition.md](organization-composition.md) | Capability-module organizations | ACTIVE |
| [docs/preset-contract.md](preset-contract.md) | Contract every workflow preset must meet | ACTIVE |
| [docs/preset-research.md](preset-research.md) | Research seeds for presets | ACTIVE |
| [docs/bounded-software-preset.md](bounded-software-preset.md) | The executable bounded-software preset | ACTIVE |
| [docs/workflow-research-20261019.md](workflow-research-20261019.md) | Dated research record behind the presets | ACTIVE |
| [docs/sources-and-boundaries.md](sources-and-boundaries.md) | Reference provenance and design boundaries | ACTIVE |
| [docs/model-participation.md](model-participation.md) | Optional DEI model participation and Agent Review | ACTIVE |
| [docs/multi-client-coordination.md](multi-client-coordination.md) | Same-host buyer and supplier coordination | ACTIVE |
| [docs/cache-and-project-memory.md](cache-and-project-memory.md) | Single-model continuity, cache review, project engineering memory | ACTIVE |
| [docs/compliance-monitor.md](compliance-monitor.md) | Requirement and decision compliance monitor | ACTIVE |
| [docs/adversarial-mode.md](adversarial-mode.md) | Adversarial development mode (disputes) | ACTIVE |
| [docs/group-roles.md](group-roles.md) | Access-group work roles, speech, wake and channel duty (D50) | ACTIVE |
| [docs/team-handoff-checks.md](team-handoff-checks.md) | Delivery and redirection checks | ACTIVE |
| [docs/harness2-integration.md](harness2-integration.md) | Harness2 integration | ACTIVE |
| [docs/staff-evaluation.md](staff-evaluation.md) | Legacy local staff evaluation | ACTIVE |
| [docs/public-release.md](public-release.md) | What the public suite contains | ACTIVE |
| [apps/agent-chat/README.md](../apps/agent-chat/README.md) | Hub features, build, Codex Desktop watch | ACTIVE |
| [packages/evaluator/README.md](../packages/evaluator/README.md) and [packages/evaluator/docs/](../packages/evaluator/docs/) | Evaluator contract, design, deployment, recorder plugin, custom benchmarks | ACTIVE |
| [packages/optimizer/README.md](../packages/optimizer/README.md) | Harness2 adapter | ACTIVE |
| [plugins/hakengaisya/skills/company-workflow/SKILL.md](../plugins/hakengaisya/skills/company-workflow/SKILL.md) and its `references/` | What a host agent reads to run the workflow | ACTIVE |

## Code to documentation

| Code | Documentation |
| --- | --- |
| `apps/agent-chat/` (all of the Hub) | [company-rooms.md](company-rooms.md), [apps/agent-chat/README.md](../apps/agent-chat/README.md) |
| `apps/agent-chat/internal/installer/`, `internal/updater/`, `scripts/windows/`, `scripts/release-retention.ts`, `.github/workflows/release.yml` | [company-rooms.md](company-rooms.md) (installation, update, release and recovery) |
| `apps/agent-chat/internal/sessionlog/`, usage code in `internal/hub/` and `internal/store/` | [company-rooms.md](company-rooms.md) (usage reported with deliveries, exploring task usage) |
| `apps/agent-chat/internal/hub/arena*.go`, `lib/company-dispute.ts`, `scripts/arena-runner.ts` | [adversarial-mode.md](adversarial-mode.md) |
| `apps/agent-chat/internal/domain/groups.go`, `internal/store/groups.go`, `internal/store/floor.go`, `internal/hub/floor.go`, `web/src/workRoles.ts`, `web/src/speech.ts`, the work-role gates in `lib/company.ts` | [group-roles.md](group-roles.md) |
| `lib/company.ts`, `lib/company-review.ts`, `scripts/company-policy.ts` | [company-rooms.md](company-rooms.md), [team-handoff-checks.md](team-handoff-checks.md) |
| `lib/workflow.ts`, `lib/store.ts`, `lib/dispatch.ts`, `lib/commands.ts`, `plugins/hakengaisya/mcp.ts` | [workflow-architecture.md](workflow-architecture.md), skill `references/run-commands.md` |
| `lib/planning.ts`, `lib/triage.ts`, `lib/replan.ts` | [task-first-planning.md](task-first-planning.md), skill `references/intake-triage.md` |
| `lib/supervision.ts` | skill `references/supervision.md` |
| `lib/organization.ts`, `config/organization-modules.json` | [organization-composition.md](organization-composition.md) |
| `lib/presets.ts`, `presets/`, `config/workflow-presets.json`, `templates/` | [preset-contract.md](preset-contract.md), [bounded-software-preset.md](bounded-software-preset.md) |
| `lib/participation.ts` | [model-participation.md](model-participation.md) |
| `lib/federation.ts` | [multi-client-coordination.md](multi-client-coordination.md) |
| `lib/cache-policy.ts`, `lib/project-memory.ts`, `lib/cost-observations.ts` | [cache-and-project-memory.md](cache-and-project-memory.md) |
| `lib/compliance-monitor.ts`, `lib/compliance-watchdog.ts`, `scripts/compliance-watchdog.ts` | [compliance-monitor.md](compliance-monitor.md) |
| `lib/integrated*.ts`, `lib/evaluator-bridge.ts`, `lib/learning.ts`, `lib/experience.ts`, `lib/feedback.ts` | skill `references/integrated-workflow.md` |
| `packages/optimizer/` | [harness2-integration.md](harness2-integration.md) |
| `packages/evaluator/` | evaluator README and `packages/evaluator/docs/` |
| `lib/staff.ts`, `scripts/staff.ts`, `staff/` | [staff-evaluation.md](staff-evaluation.md) |
| `scripts/release-audit.ts`, `scripts/runtime-files.ts` | [public-release.md](public-release.md) |

## Layout notes

- Module documentation stays in `docs/*.md` and in each package's own docs. A `docs/wiki/` folder is not used: `.gitignore` ignores every `wiki/` directory (the legacy staff chart is generated into `wiki/`), so pages there would never be tracked.
- Owner-facing Chinese summaries are not kept in this repository: `npm run audit` rejects CJK text in tracked files outside the fingerprinted AgentChat sources.
- When a folder, key file or document is added, moved or removed, update this index in the same change.
