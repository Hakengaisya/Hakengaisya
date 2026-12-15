# Adversarial development mode

Status: design draft for owner review, 2026-12-15. Workstream A01-A07 in [ROADMAP.md](../ROADMAP.md#adversarial-development-workstream---required-in-08). Design roadmap item: D11. Nothing in this document is implemented yet.

## Purpose

Two or more teams disagree about how to reach one objective, and their approaches conflict. Today the workspace can only assign one task with one producer and one reviewer, and every claim about the result is a declaration ([company rooms](company-rooms.md), "evidence are declarations"). Adversarial mode lets the competing teams build their approaches in parallel, argue with executed evidence instead of assertions, and hand the owner a decision package. The owner decides; agents argue the means.

The mode extends the existing Work board. It does not replace supervision, independent review or local merge permission.

## Owner decisions already taken

| Date | Decision | Source |
| --- | --- | --- |
| 2026-12-15 | Adversarial mode enters the 0.8 scope as a required workstream (option A), like same-host multi-client coordination. It joins the 0.8 exit gate. | Owner, to the workstream lead |
| 2026-12-15 | First scope is invited participants on one host. Remote teams stay deferred until sandboxing and the remote trust model exist. | Owner, same exchange |
| 2026-12-15 | Design first; no implementation before the owner reviews this document. | Owner, same exchange |

## Scope

In scope for the first release of the mode:

- one dispute per objective, two or more mutually exclusive proposals, one team per proposal;
- an isolated git worktree per proposal, created from one frozen base commit;
- operator-defined checks executed by a runner outside the policy process, never by a proposing team;
- claims and rebuttals bound to those checks;
- rounds, an open-point counter and escalation to a blocking owner card;
- an owner verdict card (adopt one proposal, split into spikes, defer) with a mandatory rationale;
- dissent recorded next to the verdict.

Out of scope until a later increment: remote participants, an OS sandbox, blind pairwise review, quorum verdicts (D33), automatic Git merges, public competitions and scores that feed staffing.

## Vocabulary

| Term | Meaning |
| --- | --- |
| Dispute | One objective with a frozen base commit, a frozen check catalog, a set of proposals, rounds and finally a verdict. |
| Proposal | One team's approach. It is an ordinary board job with a `dispute` link, a worktree workspace and its own claims. |
| Check | A named argv command defined when the dispute opens. It runs inside a proposal worktree and produces an exit code, optional `METRIC name=value` lines and an output digest. |
| Claim | A falsifiable statement by a proposal team, bound to one check and one expectation (exit code, or metric comparison). |
| Rebuttal | A statement by another team that a claim, or the proposal behind it, fails. It names one check and the result it expects the runner to observe on the target proposal. |
| Open point | A claim that holds on its own check while a valid rebuttal on a different check contradicts it. Only a revision, a withdrawal or the verdict closes it. |
| Evidence run | One runner execution: proposal, commit, check, argv, exit code, metrics, stdout/stderr digests, duration, runner identity. |
| Verdict | The owner decision that ends the dispute. |
| Dissent | Supported claims of non-adopted proposals, kept with their evidence next to the verdict. |

## Protocol

```mermaid
stateDiagram-v2
  [*] --> open: dispute_open (checks and base frozen)
  open --> building: proposals assigned and started in worktrees
  building --> arguing: every proposal submitted a commit and claims
  arguing --> arguing: round closes and open points shrink
  arguing --> decision: converged, max rounds, or no shrink for N rounds
  building --> decision: owner escalates early
  decision --> adopted: verdict adopt P
  decision --> split: verdict split
  decision --> deferred: verdict defer
  adopted --> [*]: winner goes through ordinary review and merge permission
  split --> [*]: spike tasks created, dispute closed
  deferred --> arguing: owner reopens
```

### Round

1. **Submit.** Each proposal team submits a commit of its worktree plus up to `max_claims` claims. The runner checks the commit and executes each claim's check. A claim whose own check fails is `refuted` from the start.
2. **Rebut.** Each team may file up to `max_rebuttals` rebuttals against other proposals. The runner executes each rebuttal's check on the target proposal's submitted commit.
3. **Respond.** The owner of a contested claim may defend it (one more check run), revise it (the old claim becomes `superseded`, the revised claim is checked immediately) or withdraw it.
4. **Close.** The policy counts open points. The dispute moves to `decision` when there are no open points, when `max_rounds` is reached, or when the count did not shrink for `no_shrink_rounds` consecutive rounds. Otherwise the next round starts.

A team may push a new commit in a later round. Its claims are then re-executed against the new commit, and rebuttals target the commit that was current when they were filed.

### Rebuttal validity

The runner decides validity; the rebuttal text does not.

- The runner executes the rebuttal check against the target proposal's commit.
- If the observation does not match the rebuttal's expectation, the rebuttal is `invalid`. It is recorded and changes nothing. It counts as an opinion.
- A valid rebuttal on the claim's own check is a re-measurement: the claim becomes `refuted`.
- A valid rebuttal on a different check opens a point: the claim becomes `contested`.
- Rebuttals against a resolved claim are recorded and change nothing.
- The engine checks that a rebuttal is factually true, not that it is relevant. Relevance is the owner's call, supported by the decision package.

### Anti-false-consensus

Two teams agreeing does not end a dispute by itself. A team that wants to concede withdraws its proposal; a merged approach is submitted as a new proposal and must pass the same checks. "No winner" is a valid verdict (split or defer).

## Board data model

The board stays the single source of truth and the policy stays the single mutation path ([lib/company.ts](../lib/company.ts) `changeCompany`, line 283; bundled and run by the Hub per change). Dispute data is added to the board JSON:

```ts
interface Dispute {
  id: string;                 // 'X' + board revision, like 'T' and 'D'
  version: number;            // bumped on every dispute change
  title: string;
  objective: string;
  opener: string;             // member who opened it; may not lead a proposal team
  state: 'open' | 'building' | 'arguing' | 'decision' | 'adopted' | 'split' | 'deferred' | 'cancelled';
  base: { repository: string; commit: string };
  checks: Record<string, { argv: string[]; timeout_s: number; metric?: string; description: string }>;
  rules: { max_rounds: number; no_shrink_rounds: number; max_claims: number; max_rebuttals: number };
  proposals: string[];        // job IDs
  round: number;
  history: { round: number; open_points: number; stop?: 'converged' | 'max_rounds' | 'no_shrink' | 'owner' }[];
  claims: Claim[];
  rebuttals: Rebuttal[];
  runs: EvidenceRun[];        // capped; full outputs stay in the runner's local store
  verdict?: Verdict;
}
```

A proposal is an ordinary `Job` (`lib/company.ts:36`) with two new optional fields:

```ts
dispute?: string;                                   // dispute ID
workspace?: { kind: 'worktree'; branch: string; path_key: string; commit?: string };
```

`path_key` is an opaque key resolved by the runner on the host; the board never stores a host path. Existing jobs without these fields behave exactly as today.

### Required policy changes and what must not change

| Change | Where | Reason |
| --- | --- | --- |
| Scope conflicts compare workspaces first: jobs in different workspaces never conflict | `claimBlocker` `lib/company.ts:161`, start check `:901`, release re-offer `:1101` | Competing proposals edit the same paths by design. Without this, `scopesConflict` (`lib/planning.ts:79`) serializes them. |
| The duplicate key includes the dispute and the proposal | `originalTask` `:140`, `taskKey` `:152` | Two proposals may share title, acceptance and writes and would otherwise collapse into one card. |
| New ops in the `changeCompany` switch | `:506` | `dispute_open`, `dispute_claim`, `dispute_rebut`, `dispute_respond`, `dispute_check_result`, `dispute_close_round`, `dispute_escalate`, `dispute_cancel`. |
| Inbox items for proposal teams and the owner | `nextCompanyWork` `:174` | Teams see "submit claims", "rebut", "respond"; the owner sees "decide". |

Unchanged: producer-versus-acceptor separation (`lib/company.ts:1013-1019`, `lib/workflow.ts:831`), version and revision checks, one live job per session, the `run`/`dispatch`/`binding` stripping in `publicCompany`, and every behavior of jobs without a `dispute` field.

### Who may do what

| Op | Allowed actor | Notes |
| --- | --- | --- |
| `dispute_open` | Owner, or a Lead who will not lead or staff any proposal team (proposal) | Freezes base commit, checks and rules. Creates one queued job per proposal team. |
| Ordinary `assign` / `claim` / `start` / `submit` on a proposal job | As today | `submit` additionally requires the worktree commit. |
| `dispute_claim` | Lead or worker of that proposal | Only while the proposal is submitted and the round is in submit. |
| `dispute_rebut` | Lead or worker of another proposal in the same dispute | Bounded per round. |
| `dispute_respond` | Lead or worker of the claim's proposal | defend / revise / withdraw. |
| `dispute_check_result` | Runner identity only | Agent seats can never write results. See trust boundary. |
| `dispute_close_round`, `dispute_escalate` | Runner or owner; the opener may escalate | Close is normally automatic after the runner finishes a phase. |
| Verdict | Owner (proposal for the first release) | Through the verdict card. |

## Workspace isolation

Each proposal works in its own git worktree, created from the dispute's frozen base commit on a branch `arena/<dispute>/<proposal>`. The worktree root lies outside the live workspace and outside every other proposal's worktree. This reuses the constraints already written for Harness2 probes: `IsolationProvider` (`packages/optimizer/src/host-driver.ts:42`) and `prepareIsolated` (`:730`) require a root that does not overlap the live workspace and a distinct workspace per execution. Nothing in the repository creates worktrees today; the runner gains a `prepare` that runs `git worktree add`.

Before executing a check, the runner verifies that the worktree HEAD equals the submitted commit and that the tree is clean. A dirty or moved worktree produces a `stale` result, not a pass or a fail. The adopted proposal reaches the live workspace only through the ordinary delivery review and the owner's local merge permission; the mode performs no Git merge.

## Check runner and trust boundary

The policy process cannot run checks: the Hub runs it with a 10 second timeout and a scrubbed environment (`apps/agent-chat/internal/hub/company.go:46`), and the controller states that it does not execute agents or prove artifact contents. The Hub "does not execute instructions found in task text or deliverable references" ([company rooms](company-rooms.md)). Checks therefore run in a separate runner process whose commands come only from the dispute opener:

- `scripts/arena-runner.ts`, packaged with the plugin runtime;
- spawns each check with `shell: false`, a timeout and capped output, reusing `invokeWakeCommand` (`lib/compliance-watchdog.ts:126`);
- hashes outputs and the worktree snapshot, reusing `fingerprintHarness2Snapshot` (`packages/optimizer/src/host-driver.ts:980`);
- keeps full stdout/stderr in a private local store and posts only the compact result through `dispute_check_result`.

Trust rules:

1. Only the dispute opener defines checks, at `dispute_open`. Proposal teams cannot add or edit checks; they choose among them.
2. Only the runner identity may post `dispute_check_result`. In the Hub this is an owner-scoped credential that is never exposed to an invited seat.
3. On one host, the runner executes code written by proposal teams with the owner's user account. That is the same trust level the agents already have, because they run local shells under that account. It is not a sandbox. **The mode must not be opened to remote or untrusted participants before an OS sandbox exists (A07).**
4. Every result is tied to proposal, commit, check, argv digest and runner build, so a replay can show which code produced which observation.

## Escalation and the turn limit

When a round closes with a stop reason, the Hub posts a blocking verdict card to the owner. Company events already skip the AI turn counter (`hub/company.go`, `SkipAutoTurnCount`), but `ask_user` consumes an AI turn and is refused at the limit. The escalation card is therefore posted by the Hub on the owner side, like company event messages, so an exhausted turn budget cannot hide a pending decision. Round counting uses its own counter, not `auto_turns_used`.

## Verdict card

The verdict card mirrors the delivery decision card (`apps/agent-chat/internal/store/delivery.go:16`, `delivery_cards`) in a separate `verdict_cards` sidecar table. The delivery card's fixed `review` and `merge` items stay untouched (`deliveryQuestion`, `:34`).

- Options: adopt one proposal, split into spikes, defer.
- A written rationale is mandatory for every option.
- Adopt: the winning proposal job moves on to ordinary independent review; the other proposal jobs receive stop requests and are cancelled once their writes have stopped. Board change and card answer commit in one transaction, like a delivery review.
- Split: the open points become spike tasks linked to the dispute's roadmap item (existing `roadmap_to_task` linking); the dispute closes.
- Defer: the dispute parks; the owner can reopen it later with the same ID.
- The card carries a fingerprint of the dispute version. Any dispute change makes it stale, exactly like delivery cards.
- `CancelQuestion` must refuse a generic cancel of a verdict card.

## Decision package and dissent

When the dispute enters `decision`, the policy produces a package on the board:

- per proposal: commit, supported / refuted / contested / superseded / withdrawn claims with their evidence runs, and a score of supported minus refuted claims;
- open points with the claim, the valid rebuttal and the latest defense;
- a recommendation: split when open points remain, adopt when one proposal leads clearly, escalate otherwise;
- the stop reason and the round history;
- dissent: the supported and contested claims of every proposal that would not be adopted.

The verdict stores the package digest and the dissent. A later reversal must cite new evidence runs. Connecting the verdict to the compliance monitor's settled-decision ledger is deferred to A06: today that ledger is scoped to one run and rejects extra fields (`lib/compliance-monitor.ts`), so dissent cannot be stored there without a contract change.

## Web UI

The existing `review` channel type already describes "Compare proposals, check evidence and record decisions". A `DisputeDesk` view in that channel type shows proposals side by side, claims with run status, open points per round and the verdict card. It follows the `CompanyDesk` patterns (revision guard, versioned ops, one dialog form) and keeps its logic in a pure `.ts` module so it can be tested with the existing `node --test` web scripts. UI text is English; the release audit rejects new CJK text.

## Increments

Each increment states the evidence level it reaches. Structural or synthetic checks never mark a real-use item complete (AGENTS.md).

| ID | Deliverable | Acceptance evidence |
| --- | --- | --- |
| A01 | This design, roadmap workstream and owner review | Owner approval of the open decisions below |
| A02 | Board model and policy ops: disputes, proposal jobs with workspaces, workspace-aware scope checks and duplicate keys, claims, rebuttals, rounds, stop reasons, decision package | `tests/company.test.ts`-style policy tests: parallel proposals on overlapping paths, unchanged behavior for ordinary jobs, invalid rebuttal changes nothing, re-measurement refutes, different-check rebuttal contests, revise and withdraw, converged / max_rounds / no_shrink, actor permissions for every op |
| A03 | Worktree preparation and the check runner, runner-only result ingestion | Runner tests with real temporary git repositories: clean pass, failing check, timeout, dirty or moved worktree produces `stale`, agent seat cannot post results; Hub e2e: results land on the board |
| A04 | Verdict card, escalation posted on the owner side, adopt / split / defer transitions | Go store and hub tests for card creation, stale fingerprint, mandatory rationale, refused generic cancel, atomic adopt, escalation at an exhausted turn budget |
| A05 | `DisputeDesk` UI in review channels | Pure-module tests, typecheck, browser check on desktop and 375 px |
| A06 | Dissent in the decision ledger, blind pairwise comparison (with B03 / O06), arena scores in a separate store | Separate contract tests; no change to evaluator `local_work` semantics |
| A07 | Remote participants | Requires an OS sandbox for check execution and the D22 remote trust model; not started before both exist |

A02 to A05 complete the same-host mode. A real dispute run with live agent clients and owner acceptance is a separate check before the mode counts as validated.

## Open decisions for the owner

These are proposals; each needs the owner's choice.

1. **How the runner starts.** Proposal: the Hub starts the runner on demand with an owner-scoped credential, as it already starts the local Codex worker. Alternative: the owner runs it from a terminal. The first is hands-off; the second keeps the Hub free of check execution.
2. **Who may open a dispute and define its checks.** Proposal: the owner, or a Lead who leads and staffs no proposal team in that dispute.
3. **Who gives the verdict.** Proposal: owner only in the first release; quorum verdicts follow D33.
4. **Worktree location.** Proposal: a `.hakengaisya-arena` folder next to the repository checkout, outside the live workspace, never committed.

## Risks

- **Running proposal code.** On one host it runs with the owner's account. This is acceptable only for invited participants on that host.
- **Board size.** Claims, rebuttals and runs grow the board JSON, and an action is capped at 32 KiB. The board keeps compact run records (bounded counts); full outputs stay in the runner's store.
- **Stale cards.** Every dispute change invalidates an open verdict card by design. The UI must refetch on 409, as the delivery card does.
- **Seat removal mid-dispute.** The existing seat guard reads board JSON. Proposal jobs are ordinary jobs, so the guard covers their workers; the dispute opener needs the same protection.
- **Relevance.** The engine proves that a rebuttal is true, not that it matters. The decision package must show the check descriptions so the owner can judge relevance.
