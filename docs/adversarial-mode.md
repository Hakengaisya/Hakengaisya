# Adversarial development mode

Status: design accepted 2026-12-15; A02 (policy), A03 (runner and Hub wiring), A04 (verdict card) and A05 (dispute desk) implemented, A06-A07 open. Workstream A01-A07 in [ROADMAP.md](../ROADMAP.md#adversarial-development-workstream---required-in-08). Design roadmap item: D11. Implementation: [lib/company-dispute.ts](../lib/company-dispute.ts) and the dispute ops in [lib/company.ts](../lib/company.ts); the runner in [scripts/arena-runner.ts](../scripts/arena-runner.ts); the Hub worker in [apps/agent-chat/internal/hub/arena.go](../apps/agent-chat/internal/hub/arena.go); the desk in [apps/agent-chat/web/src/components/DisputeDesk.tsx](../apps/agent-chat/web/src/components/DisputeDesk.tsx) with its logic in [apps/agent-chat/web/src/disputes.ts](../apps/agent-chat/web/src/disputes.ts). Tests: [tests/company-dispute.test.ts](../tests/company-dispute.test.ts), [tests/arena-runner.test.ts](../tests/arena-runner.test.ts), `internal/hub/arena_test.go`, for the verdict card `internal/store/verdict_test.go`, `internal/hub/verdict_test.go` and `internal/api/verdict_test.go`, and for the desk `web/scripts/verify-disputes.ts`.

## Purpose

Two or more teams disagree about how to reach one objective, and their approaches conflict. Today the workspace can only assign one task with one producer and one reviewer, and every claim about the result is a declaration ([company rooms](company-rooms.md), "evidence are declarations"). Adversarial mode lets the competing teams build their approaches in parallel, argue with executed evidence instead of assertions, and hand the owner a decision package. The owner decides; agents argue the means.

The mode extends the existing Work board. It does not replace supervision, independent review or local merge permission.

## Owner decisions already taken

| Date | Decision | Source |
| --- | --- | --- |
| 2026-12-15 | Adversarial mode enters the 0.8 scope as a required workstream (option A), like same-host multi-client coordination. It joins the 0.8 exit gate. | Owner, to the workstream lead |
| 2026-12-15 | First scope is invited participants on one host. Remote teams stay deferred until sandboxing and the remote trust model exist. | Owner, same exchange |
| 2026-12-15 | Design first; no implementation before the owner reviews this document. | Owner, same exchange |
| 2026-12-15 | The four proposals below are adopted as written ("continue"): the Hub starts the runner on demand with an owner-scoped credential; only the owner or the project director who leads and staffs no competing team opens a dispute and defines its checks; the owner alone gives the verdict until D33 quorum verdicts exist; worktrees live in a `.hakengaisya-arena` folder next to the checkout. | Owner reply to the open decisions |
| 2026-12-17 | All six proposals from the two live runs are to be built: runner results under a system author, run results also addressed to the team whose evidence changed, item schemas for claims / rebuttals / responses, a rebuttal on another check must show that check failing, the owner may add checks to a running dispute, and the same metric compared across proposals. | Owner answer to card Dev #210 (#211) |
| 2026-12-15 | Choice 2 narrowed to the owner alone, pending owner confirmation. A check is a command that the runner executes under the owner's account, so a director's invitation key would otherwise be enough to execute commands on the host, including from a client that has no local shell of its own. Widening it later is a one-line policy change. | Security finding in the design review (#arena 4); workstream lead |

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
| Dispute | One objective with a frozen base commit, an owner-defined check catalog that only the owner may extend while it is argued, a set of proposals, rounds and finally a verdict. |
| Proposal | One team's approach. It is an ordinary board job with a `dispute` link, a worktree workspace and its own claims. |
| Check | A named argv command defined when the dispute opens. It runs inside a proposal worktree and produces an exit code, optional `METRIC name=value` lines and an output digest. |
| Claim | A falsifiable statement by a proposal team, bound to one check and one expectation (exit code, or metric comparison). |
| Rebuttal | A statement by another team that one named claim fails. It names one check and the result it expects the runner to observe on the claim's proposal. |
| Open point | A claim that holds on its own check while a valid rebuttal on a different check contradicts it. Only a revision, a withdrawal or the verdict closes it. |
| Evidence run | One runner execution: proposal, commit, check, argv, exit code, metrics, stdout/stderr digests, duration, runner identity. |
| Verdict | The owner decision that ends the dispute. |
| Dissent | Supported claims of non-adopted proposals, kept with their evidence next to the verdict. |

## Protocol

```mermaid
stateDiagram-v2
  [*] --> arguing: dispute_open (checks and base frozen, proposal tasks created)
  arguing --> arguing: round closes with open points
  arguing --> decision: converged, max_rounds, no_shrink, withdrawn or owner escalation
  decision --> adopted: verdict adopt P
  decision --> split: verdict split
  decision --> deferred: verdict defer
  arguing --> cancelled: owner or opener cancels
  deferred --> arguing: owner reopens in a new round
  adopted --> [*]: winner goes through ordinary review and merge permission
  split --> [*]: open points become spike questions
```

An argued round moves through three phases: `submit`, `rebut` and `respond`. A phase completes when every live proposal that owes a filing has filed and no evidence run is pending; the policy then advances on its own.

### Round

1. **Submit.** Each proposal team submits a commit of its worktree plus up to `max_claims` claims. The runner checks the commit and executes each claim's check. A claim whose own check fails is `refuted` from the start.
2. **Rebut.** Each team may file up to `max_rebuttals` rebuttals against other proposals. The runner executes each rebuttal's check on the target proposal's submitted commit.
3. **Respond.** The owner of a contested claim may defend it (one more check run), revise it (the old claim becomes `superseded`, the revised claim is checked immediately) or withdraw it.
4. **Close.** The policy counts open points. The dispute moves to `decision` when there are no open points (`converged`), when `max_rounds` is reached, or when the count did not shrink for `no_shrink_rounds` consecutive rounds (`no_shrink`). Otherwise the next round starts. A withdrawal that leaves fewer than two live proposals also ends the argument (`withdrawn`); the owner or opener can escalate at any time (`owner`).

Only teams with contested claims owe a response. A team may submit a new commit in a later round. A new commit revises the whole proposal: its supported and contested claims return to `pending` and are re-executed on the new commit, and valid rebuttals and defenses measured on the old commit become `moot`, so the decision package never mixes evidence from two commits. An unchanged commit is not re-executed. A stale or moved worktree is neither a pass nor a fail: the claim, rebuttal or defense behind that run becomes `unverified`. Withdrawing a proposal abandons every pending run against it; rebuttals of it become `moot`.

### Rebuttal validity

The runner decides validity; the rebuttal text does not.

- The runner executes the rebuttal check against the target proposal's commit.
- If the observation does not match the rebuttal's expectation, the rebuttal is `invalid`. It is recorded and changes nothing. It counts as an opinion.
- A rebuttal on the claim's own check is a re-measurement: it is valid and the claim becomes `refuted` only when the same observation also breaks the claim's own expectation. A bound that agrees with the claim (`ops < 10M` against a claim of `ops >= 2M`, measured at 7.4M) contradicts nothing and is `invalid`.
- A rebuttal on a different check must show that check failing on the target (`{exit_not: 0}` or a non-zero `{exit}`); any other expectation is refused at filing, because a passing result there shows nothing adverse. If it holds, it opens a point: the claim becomes `contested`.
- A rebuttal can only be filed against a supported or contested claim. If the claim is resolved before the result arrives, the rebuttal becomes `moot` and changes nothing.
- A defense adds evidence to an open point but does not close it; only a revision, a withdrawal or the verdict does.
- The engine checks that a rebuttal is factually true, not that it is relevant. Relevance is the owner's call, supported by the decision package.

### Anti-false-consensus

Two teams agreeing does not end a dispute by itself. A team that wants to concede withdraws its proposal; a merged approach is submitted as a new proposal and must pass the same checks. "No winner" is a valid verdict (split or defer).

## Board data model

The board stays the single source of truth and the policy stays the single mutation path (`changeCompany` in [lib/company.ts](../lib/company.ts), bundled and run by the Hub per change). The board gains an optional `disputes` list. The `Dispute` type in [lib/company-dispute.ts](../lib/company-dispute.ts) is the contract: ID `X<revision>`, a `version` bumped on every change, the frozen `base` and `rules`, the `checks` (extended only by the owner's `dispute_add_check`), the `proposals` with their submitted commits, the current `round` and `phase`, the claims, rebuttals, defenses and evidence runs (at most 500 per dispute; full outputs stay in the runner's store), the round `history`, the decision `package` and the `verdict`.

A proposal is an ordinary job with two optional fields: `dispute` (the dispute ID) and `workspace` (`{kind: 'worktree', branch: 'arena/<dispute>/<job>', path_key}`). Proposal jobs of one dispute get IDs `T<revision>a`, `T<revision>b` and so on. `path_key` is an opaque key resolved by the runner on the host; the board never stores a host path. Jobs without these fields behave exactly as before.

### Required policy changes and what must not change

| Change | Where | Reason |
| --- | --- | --- |
| Scope conflicts compare workspaces first (`writesConflict`): jobs in different workspaces never conflict | claim blocker, start check and the release re-offer in `lib/company.ts` | Competing proposals edit the same paths by design. Without this, `scopesConflict` (`lib/planning.ts`) serializes them. Two live-workspace jobs still conflict exactly as before. |
| One department per proposal | `dispute_open` | Duplicate detection compares tasks within one department, so proposals in different departments never collapse into one card and the duplicate key stays unchanged. |
| New ops in the `changeCompany` switch | `lib/company.ts` | See the table below. |
| Proposal jobs leave the ordinary path | `submit`, `revise`, `cancel`, `start` | Ordinary `submit` only after the owner adopts the proposal; `revise` never; `cancel` only after the dispute is decided; `start` only while argued or for the adopted winner. |
| Inbox items for proposal workers | `nextCompanyWork` | A working proposal worker sees `dispute_submit`, `dispute_rebut` or `dispute_respond` when its team owes a filing, instead of `submit`. |

Unchanged: producer-versus-acceptor separation (`accept`/`return` in `lib/company.ts`, `applyReview` in `lib/workflow.ts`), version and revision checks, one live job per session, the `run`/`dispatch`/`binding` stripping in `publicCompany`, and every behavior of jobs without a `dispute` field.

### Who may do what

| Op | Allowed actor | Notes |
| --- | --- | --- |
| `dispute_open` | Owner only | Freezes base commit, checks and rules. Creates one proposal job per department (2 to 6). Accepts a `request_id` for retries; a replay with a different normalized request is refused, like task intake. At most 8 undecided disputes per board. |
| Ordinary `assign` / `claim` / `start` on a proposal job | As today | Workers start in their worktree before filing. |
| `dispute_submit` | Worker (bound session) or lead of that proposal | Commit plus up to `max_claims` new claims, once per round. |
| `dispute_rebut` | Worker or lead of a proposal | Up to `max_rebuttals` rebuttals against other proposals' claims, possibly none, once per round. |
| `dispute_respond` | Worker or lead of a proposal with contested claims | defend / revise / withdraw per contested claim, once per round. |
| `dispute_withdraw` | Worker or lead of that proposal | Concedes; the proposal job is stopped. |
| `dispute_check_result` | Runner identity only (owner side with the Hub's runner flag) | Agent seats and the plain owner session can never write results. |
| `dispute_runner_note` | Runner identity only | Posts a runner problem (worktree preparation, a check that could not run) into the channel without changing the dispute. |
| `dispute_escalate`, `dispute_cancel` | Owner only | Escalation moves to `decision`; cancel stops every proposal. |
| `dispute_verdict`, `dispute_reopen` | Owner only, with the current dispute version | The verdict card (A04) submits `dispute_verdict`. |

## Workspace isolation

Each proposal works in its own git worktree, created from the dispute's frozen base commit on a branch `arena/<dispute>/<proposal>`. The worktree root lies outside the live workspace and outside every other proposal's worktree. The same placement rules are already written for Harness2 probes (`IsolationProvider` and `prepareIsolated` in `packages/optimizer/src/host-driver.ts`: a root that does not overlap the live workspace and a distinct workspace per execution). Nothing in the repository creates worktrees today; the runner gains a `prepare` that runs `git worktree add`.

Before executing a check, the runner verifies the worktree with Git rather than with a file-tree fingerprint: `git rev-parse HEAD` must equal the submitted commit and `git status --porcelain=v2 --untracked-files=all --ignored=no` must be empty, so ignored build output and dependency folders neither block nor bypass the check. The runner then lists the files the submitted commit changes against the dispute's base commit (`git diff --name-only --no-renames base commit`, deletions and both sides of a rename included); every one must lie inside the proposal's write scope, matched like `scopesConflict` (a write path covers itself and everything below it, case-insensitively). Checks execute the worktree's own files, so without this a team could rewrite a check script or fixture and grade itself, and a rebuttal run in that worktree would use the rewritten script too. A dispute opened without write paths makes its proposals read-only: any change is out of scope. The Harness2 snapshot fingerprint is not reused, because it rejects symbolic links and stops at 4096 entries and 64 MiB, which real checkouts exceed. A dirty or moved worktree, or a commit with changes outside the write scope, produces a `stale` result, not a pass or a fail; the runner's note names up to five of the out-of-scope files. The adopted proposal reaches the live workspace only through the ordinary delivery review and the owner's local merge permission; the mode performs no Git merge.

Work feed summaries keep routing by source channel; a worktree does not create its own feed.

## Check runner and trust boundary

The policy process cannot run checks: the Hub runs it with a 10 second timeout and a scrubbed environment (`apps/agent-chat/internal/hub/company.go:46`), and the controller states that it does not execute agents or prove artifact contents. The Hub "does not execute instructions found in task text or deliverable references" ([company rooms](company-rooms.md)). Checks therefore run in a separate runner process whose commands come only from the owner:

- `scripts/arena-runner.ts`, bundled into the Hub next to the company policy (`internal/hub/policy/arena-runner.cjs`);
- its own executor, because `invokeWakeCommand` (`lib/compliance-watchdog.ts`) has no working-directory parameter, keeps only the first 4096 characters of each stream and kills only the direct child on timeout. The runner executor sets `cwd` to the worktree, uses `shell: false`, hashes the full stdout with a streaming SHA-256, scans every line for `METRIC name=value`, keeps only a capped excerpt, and on timeout kills the whole process tree (`taskkill /T /F` on Windows, the process group elsewhere);
- keeps full stdout/stderr in a private local store and posts only the compact result through `dispute_check_result`. The Hub posts each result under the room's non-joinable "Check runner" system member (`runner_<room>`), not as the owner, so agents' `abort_if_human` guards ignore it; the post stays a chat message so its mentions wake the teams it concerns: those that owe a filing, the measured proposal and, for a rebuttal, the proposal that filed it.

How the Hub runs it (A03):

- The channel must be bound to the repository checkout (channel workspace). `dispute_open` is refused unless the base commit is a lowercase hash that the checkout contains and the checkout has a remote named, or fetching from, the base repository.
- Worktrees live in `.hakengaisya-arena/<channel>/<key>` next to the checkout; the runner compares real paths, so neither a name such as `..foo` nor a link can place one inside the checkout; full check output goes to `.hakengaisya-arena/<channel>/.logs`. The proposal worker finds its worktree path in `company_inbox`; the path is computed for the inbox and never stored on the board.
- After every committed board change that carries disputes, and whenever the board is read (which resumes work after a Hub restart), a per-channel worker prepares missing worktrees and runs the first pending check. It runs one check per runner process, outside the policy process and the write lock, with the host environment minus every `HAKENGAISYA_*` and `AGENTCHAT_*` variable (Git and the runner itself included), then records the observation as the owner-side runner. Results therefore appear one by one.
- `argv[0]` must be an executable the operating system can start directly; Windows `.cmd` and `.bat` shims are not started through a shell. A command that cannot start, a missing worktree or a runner failure verifies nothing: the run is `unverified` or reported through `dispute_runner_note`. Failed preparation or recording is reported once and not retried until the Hub restarts.
- Worktrees and branches are not removed automatically; cleanup after a verdict is open work.

Trust rules:

1. Only the owner defines checks, at `dispute_open` or later with `dispute_add_check` while the dispute is argued (version-guarded, same validation, at most 16 checks; existing checks never change). Proposal teams cannot add or edit checks; they choose among them. An invitation key never carries the authority to define a command. Because a check runs the worktree's files, the owner keeps check scripts and fixtures outside the dispute's write paths; the runner refuses to verify a commit that changes anything outside them.
2. Only the runner identity may post `dispute_check_result`. In the Hub this is an owner-scoped credential that is never exposed to an invited seat.
3. On one host, the runner executes code written by proposal teams with the owner's user account. That is the same trust level the agents already have, because they run local shells under that account. It is not a sandbox. **The mode must not be opened to remote or untrusted participants before an OS sandbox exists (A07).**
4. Every result is tied to proposal, commit, check, argv digest and runner build, so a replay can show which code produced which observation.

## Escalation and the turn limit

When a round closes with a stop reason, the Hub posts a blocking verdict card to the owner. Company events already skip the AI turn counter (`hub/company.go`, `SkipAutoTurnCount`), but `ask_user` consumes an AI turn and is refused at the limit. The escalation card is therefore a questionnaire the Hub creates on the owner side with an internal flag that skips the turn checks without resetting the turn budget, so an exhausted budget cannot hide a pending decision (see Verdict card). Round counting uses its own counter, not `auto_turns_used`.

## Verdict card

Built in A04 (`apps/agent-chat/internal/store/verdict.go`, `apps/agent-chat/internal/hub/verdict.go`). One card is both the escalation to the owner and the verdict form. It lives in a `verdict_cards` sidecar table next to the questionnaire: question, project, dispute, dispute version and package digest, unique per project, dispute and version, so a second card for the same version rolls back its whole question transaction. The delivery card is unchanged.

- Opening: while a dispute is in `decision`, the Hub keeps exactly one card for its current version. It checks after every committed board change that carries disputes and on every board read, the same places that start the arena worker, so a card lost between a commit and its creation opens on the next read. The card is blocking, posted in the dispute's channel by the owner seat `human_<channel>`, and leaves the AI turn budget, the owner's read cursor and presence unchanged (an internal create flag that HTTP and MCP cannot set). An exhausted turn budget therefore neither blocks nor resets it. Because the owner did not act, the card message does not broadcast-wake agents (`no_broadcast_wake`; an explicit mention still wakes its target) and does not count as a human interjection for `abort_if_human`; a questionnaire the owner asks still does.
- Shape: a generic choice questionnaire the owner answers in chat; the dispute desk in the Work view gives the same verdict (see Web UI). Title `Dispute <id>: verdict needed`; one item `verdict` with `adopt:<job>` for every live proposal that has a commit, `split` and `defer`, no free text, the policy recommendation marked. The description lists the stop reason, each proposal's score and claim counts, the open points with their valid rebuttals, the recommendation and its reason, the descriptions of the checks the open points rest on, and that the answer note is the mandatory written rationale. The web client hides the generic Cancel button on verdict cards and keeps the submit button disabled until a rationale is written.
- Answering: only the owner (a request without an invitation scope) can answer; an invited seat gets permission denied and the generic questionnaire answer refuses the card. Because a verdict is a board action, the HTTP answer route applies the local board gate to verdict cards (loopback, same origin, `X-Hakengaisya-Owner: board`), the same gate as `company_action` from the board; the web client sends that header on every answer. The Hub turns the choice into `dispute_verdict` with the card's dispute version and the note as rationale and applies it as the owner. An empty note returns the policy error; a card whose version no longer matches the dispute is refused as a conflict.
- Closing: the board commit closes cards in its own transaction. A card whose dispute version is unchanged stays open. If the commit records the verdict, given on the card or directly through `company_action`, the card is answered with the chosen option, the rationale as answer note, the owner as respondent and the company event as answer message. Any other change (cancel, a removed dispute) cancels it.
- Adopt: the other proposal jobs receive stop requests in the verdict's revision and are cancelled once their writes have stopped; the winning proposal job moves on to ordinary independent review.
- Split: the verdict records the open points as `spikes`. On the desk each spike shows its task or a **Create task** button for the owner. The button opens the ordinary `create` form prefilled with the question as objective and a completion check that asks whether the claim holds against its valid rebuttals; the owner picks the department and assigns an employee afterwards with **Assign** on the queued task. The form sends `request_id` `spike:<dispute>:<claim>:<attempt>`, so a repeated submit reuses the task. A cancelled spike task turns the button into **Replace T…**, which opens the next attempt; accepted and live tasks stay linked. Spike tasks are ordinary tasks: no worktree, no claims, and their results do not change the verdict.
- Defer: the dispute parks; after `dispute_reopen` a new decision gets a new card for the new version.
- Generic `CancelQuestion` refuses a verdict card: the owner cancels or decides the dispute instead. Delivery cards are not protected that way; only their generic answer is refused, and `tests/company-room.e2e.ts` cancels one through the generic route.
- Open verdict cards count as urgent attention for the owner, count as linked cards in the deletion preview and block deletion, block a change to an announcement or roadmap channel, and block a Lead's archive. Question reads carry a `verdict` flag next to `delivery`, so `list_questions` shows which questions are verdict cards.

Proposal jobs carry the review policy given at `dispute_open` (D33 `review_policy`, normalized like any task). The adopted proposal's ordinary review therefore follows that policy, including cross-review votes. Dispute data has no private fields: checks, claims and runs are meant to be visible to every participant, so `publicCompany` needs no new stripping.

## Decision package and dissent

When the dispute enters `decision`, the policy produces a package on the board:

- per proposal: commit, supported / refuted / contested / superseded / withdrawn claims with their evidence runs, its metric wins, and a score of supported minus refuted claims plus metric wins;
- per catalog check that reports a metric: the latest measured value of every live proposal on its current commit, from any finished run of that check. A check the owner marked `better: higher` or `lower` gives one point to the strictly best proposal only when at least two proposals remain and all have a value. A sole remaining proposal keeps its measurement but earns no comparison point. Ties, missing values and unranked metrics award no points;
- open points with the claim, the valid rebuttal and the latest defense;
- a recommendation: split when open points remain, adopt when one proposal leads clearly, escalate otherwise;
- the stop reason and the round history;
- dissent: the supported and contested claims of every proposal that would not be adopted.

The verdict stores the package digest and the dissent. A later reversal must cite new evidence runs.

The verdict's own board event is the channel's decision record (A06): the policy marks the `dispute_verdict` event as a decision and the Hub posts it with kind `decision`, so it is listed under the channel's **Decisions** and found by `search_messages` with `only_decisions`. The record and the board verdict come from the same commit and cannot disagree. Besides the outcome line it carries the rationale, the package digest with its round, stop reason and recommendation, the dissent as claim IDs with their status per losing proposal, and the spike claim IDs. Claim text stays in the verdict on the board, so the record stays well under the message size limit even at the largest allowed dispute (6 proposals, 10 rounds, 12 claims per round). The compliance monitor's settled-decision ledger (`lib/compliance-monitor.ts`) is not used: it belongs to one workflow run, while disputes live on a channel's project board.

## Web UI

Disputes live on each channel's project board, so the dispute desk (`DisputeDesk`) is a **Disputes** section inside the Work view (`CompanyDesk`), below the departments, not a separate channel type. It appears when the board has disputes; the owner also sees an **Open dispute** entry point when there are none, enabled once the project has two departments. The desk lists the disputes and shows one in detail: state, round and phase, base commit and rules; the proposals side by side (stacked on narrow screens) with their claims, status badges, the latest evidence run (status, exit code, metrics), valid rebuttals and defenses; the open points and the open-point count per round; the decision package with stop reason, scores and recommendation; and once decided the verdict with rationale, dissent and spikes. The check catalog with argv and descriptions is listed so the owner can judge relevance.

Owner actions (A05): open a dispute with one dialog form (title, objective, acceptance, base repository and commit, checks with one argument per line, rules, and one proposal per department with an optional employee); escalate while argued; cancel while undecided; reopen a deferred dispute; add a check while argued (the same check fields as the open form, sent with the reviewed dispute version); and the verdict (adopt one live proposal with a commit, split or defer, rationale required) while in decision. They go through the local board API with `X-Hakengaisya-Owner: board`, like other owner actions. Verdict and reopen send the dispute version the owner reviewed; when the board shows a newer version, or the Hub answers 409, the dialog asks the owner to review again before sending. Opening sends a `request_id` that is kept for retries of the same form. A verdict given on the desk closes the open verdict card through the board commit. Invited members get a read-only desk; teams keep filing through `company_action`. The view model and the payload builders live in `web/src/disputes.ts` and are tested with `node --test` by `web/scripts/verify-disputes.ts`. UI text is English; the release audit rejects new CJK text.

## Increments

Each increment states the evidence level it reaches. Structural or synthetic checks never mark a real-use item complete (AGENTS.md).

| ID | Deliverable | Acceptance evidence |
| --- | --- | --- |
| A01 | This design, roadmap workstream and owner review | Done 2026-12-15: owner accepted the operating choices |
| A02 | Board model and policy ops: disputes, proposal jobs with worktree workspaces, workspace-aware scope checks, claims, rebuttals, defenses, rounds, stop reasons, decision package, and the policy side of verdict / reopen / withdraw / cancel | Done 2026-12-15 at the synthetic level: `tests/company-dispute.test.ts` (16 tests) covers parallel proposals on overlapping paths with unchanged live-workspace conflicts, authority for every op, refutation at submission, invalid / same-check / different-check rebuttals, revise and defend, converged / max_rounds / no_shrink / withdrawn, re-checks after a new commit with old-commit evidence mooted, stale worktrees as unverified, withdrawal among three proposals, adopt / split / defer / reopen and request-ID retries with mismatch refusal. Wired into the Hub by A03. Fixed 2026-12-17 after the first live run: a same-check rebuttal refuted a claim even when the claim's own expectation still held; it now refutes only on a contradicting measurement (17 tests). Fixed after the second live run: members of competing proposals can no longer vote on a proposal's review |
| A03 | Worktree preparation and the check runner; Hub wiring of the dispute ops and the runner flag | Done 2026-12-15 at the local-process level: `tests/arena-runner.test.ts` (9 tests with the 2026-12-17 fix, real temporary Git repositories) covers worktree creation outside the checkout, `..foo` names and links that lead back inside, a run without a valid commit, pass and fail, metrics past 4 KiB, dirty and moved worktrees as stale, a command that cannot start, process-tree kill on timeout and credential-free environments; `internal/hub/arena_test.go` drives a dispute through the Hub with a bound checkout, automatic worktrees, the inbox path, runner-recorded results and a refused forged result; `dispute_open` matches fetch URLs with spaces and never passes an unchecked commit to Git. Fixed 2026-12-17: checks ran the worktree's own files without comparing the commit to the write scope, so a team could rewrite a check script and grade itself; the runner now marks such a commit stale and names the files (`tests/arena-runner.test.ts` in scope, read-only scope, rewritten check script and a prefix-sharing sibling folder; `internal/hub/arena_test.go` drives an in-scope commit to supported and refuted claims and a rewritten check script to unverified with the runner note). First live client dispute 2026-12-17 (see First live run) |
| A04 | Verdict card and escalation posted on the owner side; the card submits `dispute_verdict` | Done 2026-12-15 at the Hub level: `internal/store/verdict_test.go` (2 tests) covers a card at an exhausted turn budget that leaves the budget and the owner's read cursor unchanged, a refused duplicate for the same dispute version that leaves no message behind, refused generic answer and cancel, and a board commit that answers, cancels or keeps cards; `internal/hub/verdict_test.go` (4 tests, real temporary Git repository and runner) covers owner escalation at an exhausted turn budget creating exactly one blocking owner-side card, repeated board reads creating no second card, refused scoped, empty-rationale and stale answers, refused generic cancel, `dispute_cancel` cancelling open cards, an adopt answer that records the verdict, stops the losing proposal and answers the card in one revision, a board verdict closing the card, a reopened dispute getting a new card, and deletion and channel type guards; `internal/api/verdict_test.go` shows that the HTTP answer route refuses a verdict card without the local board gate and leaves ordinary questionnaires unchanged. Spike tasks from a split come with the A05 desk (A06); the first live run (2026-12-17) ended with an adopt verdict on the card |
| A05 | `DisputeDesk` in the Work view: dispute list and detail, owner open / escalate / cancel / reopen / verdict, verdict card without Cancel | Implemented 2026-12-16 at the pure-module and browser level: `web/scripts/verify-disputes.ts` (6 tests at A05, 10 with A06 and the 2026-12-17 additions) covers the view of an arguing dispute with claims in every status, latest runs (pending, held with metrics, abandoned, stale), valid rebuttals and non-moot defenses and open points that skip withdrawn proposals; a decided dispute with package, verdict, dissent and spikes; allowed owner actions and verdict options per state; and the open-dispute builder, whose payload `normalizeDisputeSpec` accepts, with field errors for missing fields, malformed argv, check names, metrics, timeouts, rules, repository paths, commits and duplicate departments; a sixth test covers the task actions a proposal task offers (never Change task; Cancel task only after the verdict; Submit for review only for the adopted proposal), matching the policy. Web typecheck and build pass. Browser check 2026-12-16 on an isolated Hub with a real Git checkout, at 1440 px and 375 px: no disputes (Open dispute entry), a dispute opened through the form, two submissions whose claims the runner recorded as supported and refuted, escalation from the desk, the chat verdict card without Cancel and with the submit disabled until a rationale exists, an adopt verdict given on the card that closed it and showed verdict, dissent and package on the desk, stop requested on the losing proposal, and no horizontal overflow at 375 px. First live client dispute 2026-12-17 through the Hub tools; the desk was not used in that run |
| A06 | Spike tasks from a split verdict; verdict and dissent in the channel's decision record, blind pairwise comparison (with B03 / O06), arena scores in a separate store | Spike tasks implemented 2026-12-16 at the pure-module and browser level: `web/scripts/verify-disputes.ts` covers a first attempt per spike, a linked live task, a replacement after cancel and no rows outside a split; the browser check against an isolated Hub created a spike task from the desk, cancelled it, replaced it in another department and saw a repeated request reuse the task, on desktop and at 375 px without overflow. Decision record implemented 2026-12-16: `tests/company-dispute.test.ts` pins the record lines for adopt (dissent), split (spikes) and defer, and that reopen is no decision; `internal/hub/verdict_test.go` shows that a verdict answered on the card is posted as a decision and is the only entry under the channel's decisions. Blind comparison and scores: separate contract tests; no change to evaluator `local_work` semantics |
| A07 | Remote participants | Requires an OS sandbox for check execution and the D22 remote trust model; not started before both exist |

A02 to A05 complete the same-host mode. A real dispute run with live agent clients and owner acceptance is a separate check before the mode counts as validated.

### First live run (2026-12-17)

Two AI agents, each holding only a Lead invitation key for an isolated Hub, a generic MCP client and the project README, argued one dispute end to end: "one regular expression" against "a hand-written scanner" for a duration parser, with owner checks for correctness, strictness and throughput outside the `src` write scope. Both joined, started their proposal tasks, implemented in their worktrees, submitted claims, rebutted, waited for runs, and acknowledged the stop after the owner's verdict on the chat card (adopt the scanner); the verdict appeared under the channel's decisions with its dissent. The run took 7 and 13 minutes of agent time.

Found and fixed: a same-check rebuttal refuted a claim without contradicting it (both teams reported it independently), and the `company_action` description lacked the comparison operators, commit and write-scope rules, phase order, the meaning of an empty rebuttal list, the defend and revise fields and why the inbox is empty between phases. Found and fixed before the run: checks executed a team's own copy of the check scripts (see Workspace isolation). Reported to the Hub owners, outside this mode: the task version moving on `start` without saying so, `join_room` hints naming tools an invited seat does not have, `ROOM_MISMATCH` on the first inbox read after `channels_changed`, and an all-channels wait timeout naming an unrelated channel. Still open: live clients other than this harness's agents (Claude Code, Codex, Cursor).

### Second live run (2026-12-17)

The same setup with fresh agents on the fixed build. Neither agent stumbled on the points the first run found; the dispute converged in round 1 with three supported claims each and no rebuttals, the recommendation was undecided, and the owner adopted the scanner on its bench margin (about 70M against 15M calls per second). Both agents reported that the losing lead was offered, and cast, the peer vote on the winner's delivery. Fixed: members of the other proposals of a dispute (their workers, leads and staff) are never eligible reviewers of a proposal, because one "changes" vote would make peer votes mandatory and block the winner's acceptance; with the default policy the winner's direct supervisor accepts.

Proposals from the two runs; the owner chose to build all six (decision table, 2026-12-17):

- Built: run results are authored by the "Check runner" system member instead of the owner, so `abort_if_human` no longer trips on them.
- Built: a run result also names the measured proposal and, for a rebuttal, the proposal that filed it.
- Built: a rebuttal on another check must expect that check to fail.
- Built: `claims`, `rebuttals` and `responses` carry item schemas in the `company_action` tool.
- Built: the same metric is compared across proposals; a check marked higher or lower is better gives one metric win to the best measured proposal, and the package, the verdict card and the desk list the values. Claim padding and low self-chosen thresholds still count toward the claim part of the score.
- Built: the owner adds checks to an argued dispute (`dispute_add_check`, Add check on the desk), so a defect no check covered can be measured from the next filing.
- Guidance, no change: owners should design benchmarks that caching cannot inflate (the first two runs used eight fixed inputs).

## Settled operating choices

Settled by the owner on 2026-12-15 (see the decision table above):

1. **How the runner starts.** The Hub starts the runner on demand with an owner-scoped credential, as it already starts the local Codex worker.
2. **Who may open a dispute and define its checks.** The owner alone (narrowed from "owner or a non-competing director" after the security review; pending owner confirmation).
3. **Who gives the verdict.** The owner alone in the first release; quorum verdicts follow D33.
4. **Worktree location.** A `.hakengaisya-arena` folder next to the repository checkout, outside the live workspace, never committed.

## Risks

- **Running proposal code.** On one host it runs with the owner's account. This is acceptable only for invited participants on that host.
- **Board size.** The Hub rewrites the whole board JSON on every change and passes it to the policy process, which has a 10 second budget; an action is capped at 32 KiB. Bounds: at most 8 undecided disputes per board, at most 500 evidence runs per dispute (each claim, rebuttal and defense costs one run), at most 32 metrics per run, and compact run records; full outputs stay in the runner's store. Decided disputes stay on the board; compacting their runs is A06 work.
- **Stale cards.** Every dispute change invalidates an open verdict card by design. The UI must refetch on 409, as the delivery card does.
- **Seat removal mid-dispute.** The `company_seat_guard` trigger (`store/company.go`) protects the director, department leads and department staff, not job workers. A proposal worker is always the lead or staff of its department (assignment enforces it), and the opener is the owner, so both are covered today. If proposal workers could ever come from outside the department, the guard must also read `$.jobs[].worker` of live proposal jobs.
- **Relevance.** The engine proves that a rebuttal is true, not that it matters. The decision package must show the check descriptions so the owner can judge relevance.
- **Shared object store.** Worktrees share the checkout's Git objects, so a team can read the other team's commits before filing. On one host this is the same trust level as the shared file system; hiding commits needs the A07 isolation.
- **Noisy metrics.** The same code measured 4 to 11 million calls per second across runs in the first live run. Metric claims near the measured value are partly luck; owners should prefer checks with stable outputs or wide margins.
