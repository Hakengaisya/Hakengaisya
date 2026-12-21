# Hakengaisya roadmap

Updated: 2026-12-19. Current released suite version: **0.8.8**. Current milestone: **complete researched workflow presets, scale variants and same-host agency coordination**, with an unreleased integrated staffing and learning path and evaluator benchmark foundation in development.

Hakengaisya should organize real work through an explicit superior-subordinate responsibility chain, finish independent work in useful parallel batches, and select adequate model/tool combinations without wasting cost. The evaluator supplies contextual skill observations; each responsible supervisor retains delivery acceptance.

## Release sequence

| Series | Purpose | Condition for leaving the series |
| --- | --- | --- |
| **0.8.x - current** | Research company practices; complete the main workflow presets, scale variants and their execution contracts | The 0.8 exit checklist below is satisfied across the required preset baseline |
| **0.9.x - later** | Run real tasks through those presets, measure quality/time/cost and optimize observed failures | Real-task evidence, acceptance and operational readiness meet the 0.9 exit checklist |
| **1.0 - after validation** | Release the tested framework for its declared supported scope | Verified workflows, usable setup, clear limitations and reproducible acceptance evidence |

Stay on 0.8.x until preset completion. Patch numbers identify delivered increments, not a deadline for the next milestone. Component versions such as Hakengaisya-evaluator 0.2.1 remain independent of the suite milestone. The repository [development rules](AGENTS.md) carry this release constraint; the checklists are not automated attestations of completion.

## What exists now

| Area | Implemented evidence | Remaining boundary |
| --- | --- | --- |
| Task-first planning | Deliverable graphs, skill/route matching, budget/deadline estimates, startup overhead and pool comparison | Decomposition quality and real cost/latency still need field evidence |
| Hierarchical control | Rooted reporting lines, scoped assignment, direct-supervisor acceptance, upward integration and correction history | Actual host context identity and physical permissions are supplied by the host |
| Intake triage | Bounded native-model contract and optional Jev adapter with fallback | Live Jev triage and reliable automatic host invocation are not established |
| Organization composition | Capability modules, role hats, responsibility merges, phase activation and independent-QA constraints | Outputs are unbound organization proposals, not complete company workflow presets |
| Same-host agency coordination | Subcontract brief compilation, immutable local mailbox, one-claim semantics, receipt validation and buyer-only acceptance | Synthetic control/transport tests only; actual client launch, Desktop wake and per-client capacity adapters remain unconnected |
| Executable presets | [Bounded software](docs/bounded-software-preset.md) covers micro and small-parallel work with source records, generated graphs, a bounded pool, supervisor acceptance and failure/recovery paths | First declared bounded scope structurally/synthetically validated; broader project families, multi-team workflows and real-task validation remain incomplete |
| Organization/reference examples | Small-tool and indie-game organization proposals; older software/product reference templates | These remain distinct from complete executable project presets |
| Employee evaluator | Independent recorder/API, signed local HTTP, offline retry, task/skill profiles, ranking and model details. [Local test servers](packages/evaluator/scripts/fixture-server.ts) skip Fetch-restricted ports before sending fixture traffic. | Peer scores are observations, not verified ground truth or proof of AI authorship; hosted operation is separate |
| Model participation, continuity and cache review | Opt-in DEI roster coverage, single-model continuity policies, token-weighted `cached_input_tokens` tracking, management score/tags, optional handover cache gate and frozen L1 project memory ([details](docs/cache-and-project-memory.md)) | Host-declared model identities and token/cache counts are not provider-authenticated; live KV-cache hit rates and cost savings remain unmeasured in 0.8.x |
| Requirement & decision compliance oversight | Dedicated zero-production `compliance-monitor` organization module, runtime controller (`lib/compliance-monitor.ts`) and opt-in watchdog (`lib/compliance-watchdog.ts`, `scripts/compliance-watchdog.ts`): isolated `monitor_context`, immutable settled-decision & governing-document ledger, blocking citations (`reasked-settled-decision`, `forgotten-decision`, `doc-drift`), packet reopening, periodic submission/replan/time hard brakes, `compliance_wake_check` hook command, handover clearance checkpoints and bounded out-of-band watchdog ([details](docs/compliance-monitor.md)) | Structurally/synthetically verified with local subprocess tests only; live host wake/dispatch of `monitor_context` across real multi-compaction provider sessions remains unverified until 0.9 |
| Host transport | Shared command table behind the CLI and a stdio MCP server in the workflow plugin; atomic event batches, inspectable lock metadata and journal timestamps | Tool availability in an installed host is not automatic invocation; the server persists state and never launches models or inspects artifacts |
| Public source and checks | GPL-3.0-only suite and plugins, retained MIT notices, executable tests and Windows/Linux CI | Passing structural or synthetic tests does not establish real-task completion or measured savings |

The earlier Pomodoro trial was real and exposed excessive coordination overhead. It does not validate the newer hierarchy/composition system as a full real-game or multi-project workflow.

## Current work and immediate order

### Company rooms in the unified repository

#### Owner intervention and delivery checks

A project owner should be able to change one assignment while the rest of the team continues. The next demonstration starts with two teams in one local project, an interrupted session, and an owner who changes one acceptance criterion. Use the [delivery and redirection checks](docs/team-handoff-checks.md) to record the result. Keep the 0.8 release gates and the independent evaluator unchanged.

| Priority | Item | Observable result |
| --- | --- | --- |
| P0 | CLI diagnostics | Keep bearer values outside printable flag metadata. Check help and invalid arguments across token-bearing commands with disposable credentials. See [CLI diagnostics](docs/company-rooms.md#handling-cli-diagnostics). |
| P0 | Roadmap and Todo ordering | [Drag active items](docs/company-rooms.md#move-a-roadmap-or-todo-item) within a phase or across groups. Keep text drafts, task links and archived positions intact. A change of order within a group preserves prepared work. |
| P0 | D49, waiting participants | [Find tasks awaiting answers](docs/project-views.md#find-tasks-awaiting-an-answer) and open the source question or Work notice from topology. |
| P0 | D06, targeted revisions | [Change one assignment](docs/project-views.md#redirect-an-assignment) from topology. Verify the stop, replacement and stored conversation match. Check live client resumption and cache use separately. |
| P0 | D09, team capacity | [Inspect staffing](docs/project-views.md#check-staffing) and open a versioned seat request or decision from the selected department. Fill a vacant seat from the existing channel roster or return a free employee to the channel pool from the reporting tree. Approval, staffing, assignment and start remain separate. |
| P0 | D07, direct supervision | [Follow reporting lines](docs/project-views.md#find-the-responsible-person) within a channel and inspect current handoff leads without changing sign-off authority. |
| P0 | D43, retired inputs | [Inspect replacement links](docs/company-rooms.md#work-topology) separately from active dependencies. The receiving lead retains the decision to switch an input. |
| P0 | D42, per-channel delivery | [Check wake outcomes](docs/project-views.md#check-a-wake-notice) and distinguish an in-flight resume from an unconfirmed attempt after restart. [Inspect seat receipts in topology](docs/company-rooms.md#work-topology) and filter actual waits separately from delivery ahead of reading. A gap alone never triggers a wake. |
| P0 | D47, personal follow-ups | Show [outstanding employee questions](docs/company-rooms.md#recover-unanswered-follow-ups) in Tasks alongside personal decisions. Search by sender and open the original message or assignment without granting a review role. |
| P0 | D46, unanswered follow-ups | [Keep outstanding references](docs/company-rooms.md#recover-unanswered-follow-ups) through read and reconnect until a matching reply or a change of assignment. No additional wakes. |
| P0 | D08, assignment evidence | [Compare employees](docs/company-rooms.md#comparing-employees-before-assignment) by observed cost, time, input, cache coverage and rework. The comparison identifies each employee's overlapping review while leaving independent work available. The local owner in Work and the original planner can check a prepared delivery against the same local history before changing its intended worker. Sorting and availability filters never choose or dispatch a worker. |
| P0 | D14, handoff and revision usage | [Compare reported usage](docs/company-rooms.md#comparing-handoffs-and-revisions) by ticket. Retain coverage and unknown metrics. No claims of savings or provider-side cache reuse. |
| P0 | D18, project usage | [Task usage by project](docs/project-views.md#inspect-project-usage) follows current visible channels and reports rework, accepted work, token and cost coverage without allocating whole-session usage to projects. |
| P0 | D53, project history | [History by project](docs/project-views.md#inspect-project-history) follows the current authorized project membership across pages. Preserve record-level and note-level access in each channel. |
| P0 | D04, project views | Group active channels in the [Work topology](docs/project-views.md). A viewer only sees their own authorized slice. Board authority, reviews and task IDs stay in each source channel. |
| P0 | D48, Work comparisons | [Compare handoffs and revisions](docs/company-rooms.md#comparing-handoffs-and-revisions) within a channel. Inspect wording changes, declared scope, evidence and pending stop status. Live repository diffs and runtime previews remain separate work. |
| P0 | D12, delivery drafts | The [planning inbox and roadmap form](docs/company-rooms.md#continuing-work-on-a-quiet-channel) surface unchecked steps with parent context and duplicate warnings. A lead supplies scope, staffing and acceptance. Multi-stage project planning remains open. |
| P0 | D56, work after delivery | [Quiet work checks](docs/company-rooms.md#continuing-work-on-a-quiet-channel) surface pending roadmap entries for a lead to scope. Suggestions rotate across checklists in a stable order and respect manual moves. Leads can inspect a specific checklist or item beyond this preview. A reconnected lead can list their own saved plans by source, destination and current hold. Changing the employee on one unused plan preserves its scope, prerequisites and place in the queue. The original planner and local project owner can each pause a single delivery while other work advances. Releasing one pause leaves the other intact. The local owner can change the intended employee directly in Work before dispatch. A prepared brief can refill an empty Todo list and assign a worker at delivery or after a quiet foreground wait. A lead can set the work type and difficulty once for dispatch, review and history. Task rules keep their order so a reviewer can return work against a specific check. Work shows prepared assignments and their current blockers to the owner and responsible lead. A matching open task or pending replacement holds only its own brief. A full Todo list retains its history while other lists can still receive work. Older briefs with invalid delivery text stay on hold for correction without stopping other assignments. When every brief is held, the lead can still see independent planning options without losing the original hold. [Independent Todo lists](docs/team-handoff-checks.md#d55--independent-todo-lists) can refill separately while preserving each list's pending work. The worker still starts the assigned version. Validate host delivery and long-running duty separately. |
| P0 | D02, work topology | [Work topology](docs/company-rooms.md#work-topology) connects the reporting tree, people and task dependencies across visible channels. Show who is executing, waiting to start, blocked or available and open the exact Work ticket. Filter prepared briefs by readiness and inspect the intended team before the first ticket exists. In People, check each employee's upcoming work separately from their current assignments and reviews. A reservation outside the selected view remains visible beside these plans. |
| P0 | D54, personal model directory | The [read-only owner inventory](docs/model-directory.md) separates invitations and local agents by server. Inspect channel turn limits and current Work separately from listening and presence. [Preview access removal](docs/model-directory.md#preview-access-removal) with linked feeds, retained channels and outstanding Work positions. Open an affected board directly from the handoff preview. Cross-server grants, contributor identities, observer policy and independent billing remain open. |
| P0 | D55, work during review | Let the producer take one independent task while preserving the submitted version, path reservations and decision rights. Show pending reviews separately and return corrections to the team without stopping other work. Delivery cards distinguish peer votes, supervisor and owner decisions from local merge permission. See [working during review](docs/company-rooms.md#working-during-review). |
| P0 | D53, server work history | Trace a milestone to its source, employee, team and goal. Compare each visible log correction with its direct predecessor, including changes to linked advice and outcomes. Filter missing logs, rework and decisions before paging. Bring relevant department advice into a new assignment after restart. Leads can record a check against the earlier advice in effect at submission. Compare recorded returns and inspect measured work time, token coverage, cache hits and costs for both accepted tasks on demand. Supervised evaluation and adoption remain open. See [server work history](docs/server-history.md). |
| P0 | D52, director deliveries | Independent peers in the channel can close or return a director's submission with evidence. The configured headcount, pass rate, review access and conversation checks apply. Human-only work and merge permission remain separate. Local tests cover old ballots, linked cards, group changes, replacing an ineligible voter and restart. Work and Tasks distinguish waiting for peer votes from a missing employee. Installed build 9762240 closed existing peer reviews in Dev, UI and Backend. |
| P0 | D46, follow up from Work | [Ask the current employee from topology](docs/project-views.md#ask-the-current-employee) or Work without changing scope or replacing the dispatch. The direct supervisor or owner can open the original channel message, see delivery and read cursors, and jump to a reply from that employee. Requests are pinned to the task and its own goal version. See the [three-team exercise](docs/team-handoff-checks.md#d46--follow-up-without-replacing-an-assignment). |
| P0 | D49, listener and room questions | People and the live roster report a real message wait separately from a greeting, heartbeat, reported activity or pending question. Keep project decisions in the room. Reconnect to the original card by ID. Local tests cover overlapping waits, offline, cancellation, a Hub restart and the browser roster. An old wait cannot mark a removed or reconnected employee as listening when it returns. OMP guidance covers continuous delivery, recovery from a one-shot exit and muted host notifications. Supervised CLI clients can opt into rate-limited wake hints with a trailing reminder and per-channel read recovery. Antigravity guidance checks rearming and host notification delivery separately. A finished client turn needs separate live verification. |
| P0 | D39 and D40, local candidates | The owner can identify a paired conversation or start a separate channel worker. [Antigravity CLI chat](docs/company-rooms.md#start-an-antigravity-channel-chat) uses a private CLI-issued ID. A paired employee can [switch to a selected CLI copy](docs/company-rooms.md#switch-an-existing-antigravity-employee-to-the-cli) in People. An App-only thread requires an explicit import. Verify launch, readiness and an observed reply separately. Live provider, policy and paired MCP checks remain open. |
| P0 | D42, new channel delivery | Select existing server members when creating a channel. The room and selected seats commit together. An invited client watches all granted channels and checks the first message after a change. An existing, unambiguous auto-wake binding can reach a new channel's first mention. Different conversations or workspaces, archived channels and automated feeds cannot supply that binding. A test runner confirmed targeting and did not launch a real client. A waiting client, a registered seat and an actual wake are distinct. Invitation-wide timeouts have no source room. Grant changes return updated per-seat cursors. An inbox read can refresh a concurrent board or hold change while the original seat remains valid. |
| P0 | D42, local candidate | The sender and owner see unconfirmed direct mentions. The recipient can recover references from the Work inbox after reconnect. Test real clients, transport gaps and notification behavior before acceptance. |
| P0 | D44, restart recovery | One bounded receipt per active unread trigger distinguishes failed, silent and unconfirmed attempts after a restart. Reopening the Hub leaves an attempted notice unread without launching it twice. Fresh notices and the live conflict retry path remain available. A manual retry of an interrupted attempt needs explicit owner confirmation for that attempt. Late exits cannot idle a replacement conversation. Disposable clients cover recovery. No real provider was launched. |
| P0 | D44, why work waits | The owner and Leads read one reason for each open task that is not moving, the seat it waits on and whether that seat's notice is pending, delivered or read. The Hub derives it from the board, the channel and the seat on each read and wakes nobody. A client that takes waiting messages is no longer resumed a second time by a wake queued for them. Hub tests use a test runner in place of real clients. Work and Tasks display the reason, next step and notice link. Upcoming work and topology link a held brief to the current blocking task in its own channel. The Blocked filter separates holds and unavailable sessions from ordinary activity. An [optional recovery check](docs/company-rooms.md#recover-a-missed-work-notice) can claim an eligible undelivered Work notice once. It defaults to off. Real client recovery and cost measurements remain open. |
| P1 | D47, decisions in Tasks | Open shows three requests that need this viewer. For you lists matching cards, direct reviews and [seat requests](docs/team-handoff-checks.md#d47--seat-decisions-in-tasks), with blocking cards first. Direct reviews and seat requests distinguish same-name employees in the channel. Jump to the exact question, delivery evidence or Work task. Keep peer ballots, dependency and delivery waits separate. External checks need an authorized source. |
| P1 | D03 and D05, local intake | An owner or a writable Lead can draft a task from a current chat message. The board rechecks the source and stores only a same-channel reference with the separate task objective and acceptance. The chat action **Add to roadmap** opens a scoped research request without dispatch. Recall hides its reference and keeps the independent research. A researched design item can route a new, explicit brief to multiple writable roadmaps. Links respect visibility on both ends. New Work tasks can start from the receiving checklist with its acceptance check. [Trace a request](docs/project-views.md#trace-a-request) and [assign a ready task](docs/project-views.md#assign-a-queued-task) from topology. [Check delayed confirmations](docs/team-handoff-checks.md#d05--delayed-topology-confirmations) and the employee's start separately. Real client execution and final acceptance remain open. |
| P1 | D09, claim readiness | Work and Tasks show blocking write reservations and earlier duplicate cards. Separate proposal worktrees remain independent. A stop acknowledgement can point to another eligible task. The hint does not reserve it. A lead can request extra seats in Work. The direct supervisor or owner can decide the versioned request. Staff, sessions and access stay unchanged until separate actions. Desktop and mobile fixtures cover withdrawal, stale approval, a declined reason and owner approval. Live client scaling and headless operation remain open. |
| P1 | D07, department handoffs | Only the receiving lead or owner can assign a cross-team handoff or open it for team claims. The receiving lead can take the work under independent review. Regular tasks remain claimable. A restart test checks delivery, stale versions and permission to claim. The dispatch and contributor inbox use the local objective and explicit constraints. Managers retain the project objective. Long-term department memory, real client use and measured savings remain open. |
| P1 | D08 and D12, task requirements | A lead or owner can declare the work type and difficulty before staffing. The original requirements follow the brief into a scoped dispatch, rework, review and task listings. The Assign dialog compares previous submissions and accepted-task metrics within the same department, seat, client type, work type and difficulty. These observations remain advisory. A complete host model inventory, routing and skill verification remain open. |
| P1 | D12, same-department dependencies | Work can queue a dependent brief without reserving a worker. A prepared roadmap delivery can wait for the same inputs before creating a Todo. The Hub releases it after acceptance of the named inputs and sends their artifact references on start. Change and cancellation forms preview affected steps. Retired inputs link to a proposed replacement for the lead to verify. Only an explicit revision changes the dependent brief. Cross-team delivery stays lead to lead. Automatic decomposition and multi-stage staffing remain open. |
| P1 | D10, invitation preview | [Check draft Work roles and channel access](docs/team-handoff-checks.md#d10--preview-invitation-changes) before saving. Work roles, speech, wake and announcement publishing are resolved separately. |
| P1 | D50, assignment eligibility | [Inspect Work roles](docs/project-views.md#inspect-work-roles) and missing review access per visible channel. Assignment comparisons distinguish missing execution access from an available employee, even when group settings change without a board revision. Keep reviewer and execution constraints intact. |
| P1 | D14, accepted work | Usage now shows accepted task counts and observed input, output, cost and duration per accepted task. Retries count only when all attempts are in scope. Each metric has its own coverage. Paired cache observations remain separate from whole-session counts. Real client measurements, linked replacement costs and changes to routing remain open. |
| P1 | D13, review evidence | [Find earlier goals](docs/project-views.md#find-work-on-an-earlier-goal) without changing assignments. A return can identify the failed criterion from the dispatched brief. Owner and Lead views retain the submitted evidence, reviewer decision and votes by version. A replacement employee sees the latest correction. The controller checks for changed requirements or mismatched results before review. Semantic verification and a separate compliance monitor remain open. |
| P1 | D43, local exercise | Work records the owner's goal, criteria, constraints, decisions and reason per version. The owner can target one task in the same change or apply a revision to future work. A pending replacement keeps its chosen goal version. A second assignment kept its dispatch unchanged. Task receipts return the current task version, state and goal version. A request ID cannot be replayed against another goal version. Dependency discovery, real client reuse, cost comparison and owner acceptance remain open. |
| Supporting | D41, local candidate | Rank all proposed tasks in one answer and preserve the chosen order on readback. Applying that order to the board remains a separate action. |
| P1 | D18, submission ledger | The Hub and web view group committed submissions by channel, department, member, task or client, showing coverage and weighted cache hits. The owner sees the server, leads their channels and other invitations only their own figures. Task log reading is off by default. If both token counts are missing, the local owner can opt a linked Codex, Claude Code or OMP seat into measurement for future tasks in that channel. Under a second, separate choice per seat the Hub collects every call the session logs from that moment on and reports it inside and outside tasks. Synthetic log tests cover permissions, overlap, late activation, disabling, stale results and the consent boundary of collection. A model dimension, one identity across channels and real client reports remain open. |

#### Implementation evidence

D46 adds a channel-visible follow-up to the original task. A supervisor needs dispatch access to ask. A review-only seat can still sign its assigned review. A live questionnaire wait links to the original room card, separate from the earlier task notice. The board retains the latest three references per task and the channel retains the conversation. Replaying a send with its original ID returns the original sequence. An isolated three-team exercise covered reconnect, concurrent sends, a recalled reply and redirection. The desktop and narrow browser checks used separate fixture identities. A simulated resume runner exercised targeting after a busy seat became idle. Resuming a specific real client's memory, measured cache savings and owner acceptance remain unverified.

The integrated web client defers formula rendering and syntax highlighting until a matching message appears. Plain chat, links and Work remain usable if either optional asset is unavailable. The Markdown link and mention checks now run under `company:test`. The test uses a local fixture roster and the stored recipient rule.

On Windows, repeated builds reuse the existing icon when the image bytes and dimensions match. A regression fixture starts with a blank executable, applies the branding twice, changes the artwork and repeats the check. Staging skips copying the bundled Node executable only when its digest already matches the builder.

A local D07 exercise checked separate task rules across a stop, a restart, a replacement and a cross-team handoff. The accepted artifact reached the receiving team without copying the producing task's constraints. The project board remains available for explicit inspection. Existing runs retain their stored dispatch. The optional compact MCP response carries the original receipt, task state and start dispatch without repeating the board. Check provider usage separately.

The Sessions tab groups recorded calls by the linked session, separating task windows from other activity. It never adds those calls to the submission totals. Browser checks used a temporary home, seeded test binding and synthetic calls. On two restarts the report showed one call during a task, one outside it and none for the call logged after switching off. A separate fixture covered missing figures and unreadable logs. The owner can stop recording without deleting previous totals.

The local D18 web view separates the server overview from channel, department, member, task and client breakdowns. It uses the Hub summary, shows missing readings separately from zero and labels the denominator for cached input. The UI requires a matching server and visibility scope and clears stale results. A temporary Hub with synthetic submissions verified the three visibility levels, the return to a task in Work and a weighted cache hit rate of 700 out of 1,500 tokens. A separate restart exercise compares HTTP and MCP results, keeps an explicit zero distinct from missing readings and checks that a worker cannot read another worker's figures. The web client never opens session files. It labels unknown clients and can display the count of submissions supplemented from logs when the Hub supplies it.

An isolated Hub test sent a review to an offline worker. A reconnect returned one reference on each read, a foreground wait advanced delivery, and an explicit read cleared the reminder. Fixtures also covered recall, repeated requests, paging, pause and revocation. An MCP recovery exercise restarted the Hub before and after delivery, verified that an unread review retained its sequence, and checked that only an explicit read removed the reference. The receiver still needs to inspect the original messages. A cursor alone cannot prove a person understood or accepted the request.

The D43 [restart and artifact exercise](docs/team-handoff-checks.md#repeat-the-local-exercise) combines chat intake, claim, local redirection, a Hub restart during the stop, separate reviews and a lead-to-lead file handoff. It uses five MCP sessions and test-generated files. Real model and owner acceptance remain open.

Windows build 4b3b4bf includes the server activity ring (D37), announcement images (D32) and scoped GitHub operations (D10). Windows build 07710ac includes atomic invitation joins (D34), peer reviews (D33) and expanded roadmap checklists. Shared review feeds (D36) and existing task links (D38) are on main. The [turn limit and message confirmation candidate](docs/company-rooms.md#channel-administration-and-client-connections) (D35) adds owner reset controls, local warnings and draft recovery. Isolated browser checks cover multiple sessions, limited turns and cancelled or confirmed messages. Live acceptance remains open. Keep each change separate from live membership changes and release approval.

The local client shares its visual identity with the [organization profile](https://github.com/Hakengaisya). The local client groups typed channels under servers and combines chat, project work and decisions in each channel. Explicit invitations bind workers and leads to selected seats, with server-side checks on HTTP, MCP and WebSocket access. Migration, scoped access, revocation and dashboard interaction use local fixtures. The app assumes a trusted local host. Remote teams, provider-specific sign-in, OS isolation and user acceptance remain unverified.

The first [local company room](docs/company-rooms.md) embeds the existing supervisor and work controller in the AgentChat hub. Owners set goals and staffing levels, department leads allocate and review their work, and teams exchange accepted deliverables. Task-specific stop acknowledgements and revisions preserve unrelated assignments. The Windows build, separate MCP clients, persistence, stale-result rejection and the owner UI have been exercised with fixtures. This leaves the existing 0.8 gates in place.

The unreleased Work update allows a granted Lead to register a task or organize a project. Repeated intake returns the original event receipt. A producing lead escalates review to the parent or owner. Board events preserve chat turns, and verified stop receipts can release a write scope during a pause or exhausted budget. Isolated Hub tests cover concurrent registration, seat authorization, review and stop handling. A local browser exercise used separate Lead, Worker and owner sessions. Live adoption by model clients and existing production rooms remains unverified.

The published Windows installer stages versioned builds with a private Node runtime, selects MCP clients, and separates local browser sign-in from client invitations. Fixture checks cover activation failure, configuration rollback, per-client identity, missing-runtime repair, temporary and persistent Windows directory locks, bounded cold starts and [runtime diagnostics](docs/company-rooms.md#private-runtime-checks). Validate upgrades on existing user installations, client restarts and distribution signing separately.

An optional Windows online installer (D30) is in local testing. It looks up the latest setup program for the selected edition and checks the file size and SHA-256 before opening it. The current project links point to the full offline setup. A Windows smoke test downloaded and verified the full and standalone installers from their respective GitHub releases without launching either one.

Local CLI connections (D39) let the owner inspect executable resolution, MCP registration and pairing availability. Linking an idle invitation to an explicit session is separate from launching a turn. The client distinguishes a pending process, a completion receipt and an observed message. Isolated checks cover permissions, a simulated resume runner, a real fixture database, invalid pairings, workstation paths and responsive controls. Live account and provider tests remain separate. D40 introduces direct, channel-scoped chat workers from the server menu. The owner selects a CLI, model ID, reasoning level and working directory. Dedicated discussion sessions stay out of Work staffing, claiming and review selection in the web client and in both copies of the task policy. Simulated OMP and Claude Code clients verify a new session, a reply after restarting the test Hub, scoped delivery and structured failure. Antigravity remains resume-only. These checks do not establish live provider availability or task execution. D41 adds ranked responses for fixed options. The UI keeps every task, placing the highest priority first. Isolated desktop and mobile checks cover ordering, answer submission, reload and MCP readback. Priority answers do not change the task board automatically.

Application updates (D21) support owner-initiated checks and explicit installation from App settings. Windows fixtures exercised a local release feed, archive verification, restart, automatic recovery, signed desktop sessions, client registration, unsent drafts and previous-version selection. Release delivery was verified against GitHub from an isolated Windows profile. A second physical workstation remains unverified. Compact Windows updates reuse the private runtime only if its files match the release manifest. Tests cover verified reuse, a runtime change after checking, a damaged archive and fallback to the full update. Reconnect the existing client after updating to pick up new MCP tools and room guidance.

The 7f60f66 release handles long-channel rendering, recovery of missing messages, separate personal and decision alerts, and announcement threads with optional comments. Browser tests covered 223 rows, a failed backfill, cursor recovery, concurrent navigation, independent read markers and mobile layouts. Five alternating runs with 200 loaded messages rendered 28 initial rows. Median browser main-thread time across eight presence changes dropped from 4082 ms to 40 ms on this host. Broader device performance and user acceptance remain open.

The 7f60f66 gateway supports bounded WebSocket replay for owners, fresh authorized snapshots for invited seats, backlog recovery, compression and an optional address check for existing tunnel adapters. Tests cover invalid cursors, a second disconnect during replay, permission changes and queue overflow. External transport, tunnel encryption and performance over a real network are unverified.

Windows setup uses a PNG header and verifies the active process, local workspace and new build after installation. Isolated Windows tests exercised a fresh setup, both installed and unpackaged earlier Hubs, reinstallation without restarting, rejected workspace and listener mismatches, and a simulated failed startup with recovery. The public build ran after a local Windows restart. Files on a second workstation matched the manifest, but its live service and owner acceptance remain unverified.

The Windows client includes inline image previews in announcements and chat. The media viewer uses authenticated attachment downloads and supports fit, full size and download. Verify access revocation and mobile rendering before deployment.

The announcement history candidate lets an authenticated owner clear and restore pre-publication chat without deleting announcements or comments. Isolated tests cover paged history, stale confirmations, simultaneous requests, storage rollback, questions, scoped clients and real-time refresh. The change has not been applied to any live channel.

The channel settings candidate adds owner-only deletion with a server preview, explicit name confirmation and a changed-content check. The default General channel, active work and linked decisions are protected. Isolated tests cover cancellation, changed data, a reused channel slug, scoped access and attachment boundaries. No live channel was removed.

CLI joins on main claim invitation names in the same transaction as the first successful join. New CLI conversations use per-invitation identifiers for joining and sending. Cross-server and rejected-join fixtures cover separate bindings and rollback. Existing stored names and older client executables remain unchanged.

The owner acceptance candidate makes notes and extra evidence optional for new and previously issued deliveries. A task may require either field. Agent reviews, returns, quorum gates and merge decisions are unchanged. The isolated upgrade check accepted a pending card from the previous client without rewriting its original evidence. Live owner acceptance remains separate.

The [Work peer review flow](docs/company-rooms.md#peer-review-in-work) supports named reviewers, human-only signoff, required counts, percentage thresholds, reviewer avatars and updated or withdrawn votes. Policy fixtures exercise ten reviewers at 80 percent. Independent browser and MCP seats exercised a two-reviewer flow, restart, stale decisions and linked cards. Host identity, live model participation and owner acceptance remain open.

The delivery decision candidate separates local merge permission from Work acceptance. The assigned reviewer and workspace owner can make their respective decisions on the same card. The Hub pins the project, version and evidence, checks access to both channels and commits a board review and its receipt together. Local tests exercise distinct reviewers, no automatic Git operation, conflicting requests, reloads and subsequent work. Owner acceptance and real project use remain open.

The joined-seat inbox exposes current dispatch and review packets, stop requests and accepted cross-team inputs. The restart fixture passes an actual local file through separate MCP sessions and independent checks. The fixture drives those clients programmatically. It does not establish real provider execution or autonomous staffing.

Invited clients can ask the owner through open, choice and approval cards in writable channels. The local CLI uses the paired invitation without replacing an existing MCP session. The browser accepts multiline answers. Local tests separate asking from answering and cancellation.

The Tasks view lists eligible work across authorized channels. A checklist item can create tasks and keep its history through rework. Local tests cover simultaneous claims, same-session retries, wake after conflicting writes stop, independent acceptance, rollback, replacement after cancellation and stable IDs. Cross-project write locking, unattended operation on every client and user acceptance remain unverified.

The legacy feed fix lets owners and authorized Leads fold existing feeds after a channel becomes an announcement or a roadmap. The owner can do the same on an archived source. Creation and restoration stay limited to active project channels. The regression fixtures keep the original message and shared pair intact.

Shared Work updates default to one Progress and Review pair per server. [Automatic Work feeds](docs/team-handoff-checks.md#d10--automatic-work-feeds) are read only. Ordinary Review channels retain their posting rules. Project leads can split out dedicated feeds and merge them back. Owners can archive existing per-channel feeds in Channel settings. Existing feeds remain separate after an upgrade until explicitly folded back. Shared summaries disclose task titles and source references to all server invitations. Project details keep their channel restrictions. Archiving ordinary channels requires an explicit group grant for Leads.

The [server activity ring](docs/company-rooms.md#server-activity) cycles only active colors. Only explicit mentions have a left badge. Required decisions pulse on the right for the person who can answer. The reduced-motion setting keeps the ring and counts steady. Isolated tests cover unread cursors, delivery roles and questionnaire persistence. Live channel acceptance remains open.

The [roadmap checklist](docs/company-rooms.md#tasks-and-linked-checklists) renders nested detail checks and partial progress, highlights updated rows and separates current Work acceptance from manual checks. Isolated tests cover simultaneous edits, worker and archive read-only views, live updates and small screens. The [existing task link](docs/company-rooms.md#link-existing-work) candidate adds structured inbox suggestions and CLI read and update commands. Isolated checks cover role boundaries, duplicate links, stale versions and completed tasks. Adoption by live model clients remains open.

Server turn limits default to 50 on creation. The owner can apply a new limit to all channels in one server, keep custom limits or affect only future channels. Local tests cover persistence, rollback, keyed channels and preserved counters.

Work creates separate progress and review channels for each project. Their short status summaries follow source visibility. Local multi-session tests cover channel creation, retries, access changes, persistent history and navigation back to the source board. Live deployment and owner acceptance remain separate.

The [GitHub policy editor](docs/company-rooms.md#access-groups-and-github-policy) adds multiple operation-specific rules to a server access group. Targets range from all repositories to a single PR on its base branch. Existing push-only grants stay narrow. Joined clients must verify actual GitHub targets and follow host approval rules. No grants are seeded. Client integration on live repositories and user acceptance remain open.

The multi-channel candidate combines the work inbox with invitation-wide foreground listening. The cross-channel MCP fixture exercises overlapping messages, independent cursors, a new authorization, wait-only seats and a revoked assignment. Live host recovery and user acceptance are still separate checks.

Next, connect evaluator-backed staffing advice and measured cache usage to the room workflow. Validate real client interruption, recovery and cost per accepted task with authorized providers. Management should retain goals and decisions while production contexts receive scoped work. Keep role authority separate from message visibility and treat technical review, department acceptance and customer acceptance as distinct decisions.

Remote cooperation between independently owned companies remains a future design topic. Its networking and trust model remain open. Same-host adversarial development (D11) is now a required 0.8 workstream; see [the adversarial development workstream](#adversarial-development-workstream---required-in-08). No network service or public competition is implied by it.

### Integrated staffing and learning path, unreleased

- Connect explicit complete host inventory to local evaluator profiles and separately labeled historical/public evidence. Sourced cold-start assignments remain bounded trials; incomplete inventory, missing evidence and unknown costs do not become an inherited-default launch.
- Bind the selected model/effort before host execution; record independent review and route feedback to a private local queue and explicitly configured loopback evaluator. API-equivalent estimates remain separate from actual billing and can be used only under an explicit freshness-limited policy.
- Prepare and adopt versioned supervisor-approved remaining-work replans without erasing accepted artifacts, earlier attempts, limits or context bindings.
- Connect explicitly enabled Harness2 jobs through model-mediated next/claim/complete steps, source snapshots, supervisor adoption, ordinary task review and explicit scope-matched experience reuse. Unknown costs cannot establish savings; no background optimizer or provider call runs by default.
- Preserve KV-cache continuity across multi-step work: default sticky/single-model routing and incumbent-preserving replans avoid gratuitous model switching; `cached_input_tokens` flows through packet submissions, cost observations, evaluator profiles and benchmarks; `agentReview` scores continuity and cache hit rate with an optional hard gate (`enforce_cache_gate`), while project-scoped engineering memory (`lib/project-memory.ts`) freezes `[L0 + L1]` prefixes per `owner_context` and emits append-only turn deltas on continuation.
- Guard against post-compaction amnesia and specification drift with a dedicated zero-production `compliance_monitor` (`lib/compliance-monitor.ts`, `lib/compliance-watchdog.ts`, `compliance-monitor` organization module): strictly isolated from `lead_context` and production slots, maintains settled owner decisions and governing documents, issues blocking citations with `do_not_reask_owner` directives and optional packet reopening, enforces periodic submission/replan/time hard brakes plus handover clearance checkpoints, and supports automatic waking via `compliance_wake_check` host hooks or the opt-in out-of-band `scripts/compliance-watchdog.ts` CLI.
- Local validation includes an isolated real evaluator service, existing historical records read through a protected copy, a bounded native-agent execution and real pinned Harness2 core steps. The native host still mediates calls; same-conversation probes are not independent comparisons, an unchanged candidate was rejected, and no actual cost/quality improvement or installed-client automatic invocation is established.

### Evaluator custom workload benchmarks, unreleased

Extend the existing evaluator from observed peer reviews to controlled comparisons on user-specific work. The objective remains contextual model suitability, quality, cost and time. Keep benchmark provenance distinct from real-work observations while presenting both as evidence for future staffing advice. See [the design and current CLI/MCP slice](packages/evaluator/docs/custom-benchmarks.md).

- B01 foundation: implemented frozen manually curated structured-output tasks, model/route/effort configurations, candidate/repeat matrix, single-claim host handoffs, immutable results, deterministic JSON grading, per-category evidence and same-cost-basis observed frontier. Local fixtures and concurrent subprocess claims validate this slice; no actual model comparison or measured savings is claimed.
- B02 planned: build and review tasks from approved work examples/trace imports; version data, task categories, rubrics and development/holdout sets.
- B03 planned: executable artifact graders, blind rubric/pairwise judging, human preference calibration, judge/version provenance, uncertainty and preparation/judging costs.
- B04 planned: explicit scoped benchmark qualification and integration into staffing alongside real-work profiles. Current benchmark reports are advisory and cannot be relabeled as `local_work` or D1-D6 scores.
- B05 planned: controlled refresh and visual comparison, followed by actual host/model execution evidence and human acceptance. These increments do not bypass the existing 0.8 release gates or start paid model calls by default.

| ID | Status | Deliverable |
| --- | --- | --- |
| P01 | Done in 0.8.1 | Record the 0.8 / 0.9 / 1.0 sequence, current gaps and completion gates |
| P02 | Bounded v1 implemented in 0.8.8; broader schema coverage pending | [Executable contract validator](docs/preset-contract.md) covers source, applicability, scale, acceptance, resources and all six failure/recovery cases for bounded software |
| P03 | Bounded-software source review complete; other families pending | Source-specific adoption and transfer limits are carried by the first preset; continue the [remaining research](docs/preset-research.md) |
| P04 | Implemented for v1 in 0.8.8 | Registry plus list/inspect/validate/select/expand commands through shared MCP/CLI; output is a versioned draft graph with staffing and correction guidance |
| P05 | Bounded software complete for its declared scope in 0.8.8; web/service pending | Micro and two-component small variants pass structural/simulated paths; web/service and multi-stream project workflows still need complete researched presets |
| P06 | Planned | Complete technical-product and indie-game workflows beyond their current role/reference examples |
| P07 | Planned | Complete desktop/client, data/database, AI integration and maintenance/investigation families |
| P08 | Planned | Connect scale overlays, stage activation and handoff/rework rules without silently changing a running hierarchy |
| P09 | Bounded variants checked in 0.8.8; other coverage pending | Positive paths, rejected work, missing capability/budget, interruption, scope change, retry limits, current-pool enforcement and packaged MCP/CLI are covered for the first preset |
| P10 | First preset guide/examples complete; final coverage review pending | Packaged English request examples and [host usage](docs/bounded-software-preset.md) are available; remaining families still block the overall 0.8 gate |
| D01 | Implemented in 0.8.3 - structural/synthetic checks | [Optional DEI participation and family-neutral route review](docs/model-participation.md); keep ordinary cost/ability planning as the default |
| H03 | Implemented in 0.8.6 - strict typecheck, regression and trial tests | Strict TypeScript across the suite and evaluator (browser leaderboard excluded) run directly by Node 24; latent malformed-input crashes fixed; opt-in trial routes for the evidence cold start; journal growth measured (1.3 MB, about 7 ms per locked update at 300 items) and kept intact. Trial routes are synthetic-tested only; no real model run has used them yet |
| H02 | Implemented in 0.8.5 - synthetic benchmark and regression tests | Copy-on-write events, single-pass route preparation, unified write-scope normalization, template-declared audits, Biome formatting and lint in CI; controller speed is measured on synthetic graphs only, not on real model runs |
| H01 | Implemented in 0.8.4 - stdio round-trip tests | [MCP workflow tools, atomic event batches and lock metadata](plugins/hakengaisya/skills/company-workflow/references/run-commands.md) to cut per-transition host overhead; invocation in a fresh installed host remains unverified |
| O01-O08 | Partial O01/O03 foundation in 0.8.7; O02/O04-O08 remain planned | [Harness2 optimization workstream](#harness2-integration-workstream): native MCP integration, optional optimization worker, versioned execution profiles, controlled experiments and evidence-based promotion |

The user added same-host multi-client agency coordination to the 0.8 scope. Track it alongside the preset contract and research without dropping the existing required families. Each finished increment updates this table and links its actual artifact/check evidence.

## Same-host multi-client workstream - required in 0.8

| ID | Status | Deliverable |
| --- | --- | --- |
| F01 | Draft contract and structural prototype in 0.8.2 | [Buyer/supplier operating structure](docs/multi-client-coordination.md), client capabilities and independent supplier hierarchies |
| F02 | Local transport/control simulation implemented in 0.8.2 | Bounded immutable inbox/outbox/claim records, attempt-bound receipts and buyer review; separate fixture process is not a real AI client |
| F03 | Pending | Register and connect an actual same-host CLI adapter with model/tool access, capacity and process/status capture |
| F04 | Pending | Register and connect a supported Desktop native-tool or scheduled/UI wake/check adapter |
| F05 | Pending | Complete supported Desktop/Desktop, CLI/CLI and both mixed-direction contracts, recovery and documentation; preserve the direct router path |

The first target is several clients on one computer. Cross-machine coordination is deferred. No scheduler, GUI automation, other conversation or external model is started just by declaring this feature. A router-capable agency can keep ordinary model calls internal and outsource only when the project warrants it.

## Adversarial development workstream - required in 0.8

The user added adversarial development (design item D11) to the 0.8 scope on 2026-12-15. Competing teams build mutually exclusive proposals for one objective in separate worktrees, argue with claims and rebuttals bound to checks that a runner executes, and the owner records a verdict with a written rationale and the dissent. The mode extends the Work board; supervision, independent review and local merge permission stay as they are. See [the design](docs/adversarial-mode.md).

| ID | Status | Deliverable |
| --- | --- | --- |
| A01 | Done 2026-12-15; owner accepted the operating choices | [Adversarial mode design](docs/adversarial-mode.md): protocol, board model, trust boundary, verdict card, increments and settled choices |
| A02 | Policy implemented 2026-12-15; synthetic tests; after two live runs on 2026-12-17: same-check rebuttal rule fixed, competing proposals excluded from peer review | Board model and policy ops in `lib/company-dispute.ts` and `lib/company.ts`: disputes, proposal jobs with worktree workspaces, workspace-aware scope checks, claims, rebuttals, rounds, the decision package and the policy side of the verdict; `tests/company-dispute.test.ts` |
| A03 | Implemented 2026-12-15; write-scope check added 2026-12-17; first live client dispute 2026-12-17 | `scripts/arena-runner.ts` prepares worktrees and runs one owner-defined check per process; the Hub worker (`internal/hub/arena.go`) records results as the owner-side runner; team ops exposed through `company_action`; owner ops through the local board API |
| A04 | Done 2026-12-15 (Go store, hub and API tests); verdict given on the card in the first live run 2026-12-17 | Verdict card (adopt / split / defer, rationale required) submitting the policy verdict, escalation posted on the owner side despite exhausted turn budgets; spike tasks from a split are created on the A05 desk |
| A05 | Implemented 2026-12-16; pure-module tests, web typecheck and build; browser check on desktop and 375 px done against an isolated Hub; first live client dispute 2026-12-17 (desk not used) | Dispute desk in the Work view (`web/src/components/DisputeDesk.tsx`, logic in `web/src/disputes.ts`): proposals side by side with claims, run status, valid rebuttals and defenses, open points per round, the decision package and the verdict with dissent and spikes; the owner opens, escalates, cancels, reopens and decides from the board with the dispute version guard; invited members read only; proposal tasks offer only the task actions the policy allows; the chat verdict card no longer offers Cancel and needs a rationale before it submits. `web/scripts/verify-disputes.ts` (10 tests with A06 and the 2026-12-17 additions: add check, ranked metrics) in `npm run company:test` |
| A06 | In progress 2026-12-16: spike tasks from a split verdict on the desk (pure-module test, browser check on desktop and 375 px against an isolated Hub); the verdict event is the channel's decision record (policy and Hub tests); blind comparison and scores planned | Spike tasks: one `create` per open point keyed by `spike:<dispute>:<claim>:<attempt>`, replaceable after cancel. Decision record: the verdict event is posted as a decision with rationale, package digest, dissent and spike claim IDs. Planned: blind pairwise comparison with B03/O06 and separately stored arena scores |
| A07 | Deferred | Remote participants; requires an OS sandbox for check execution and the D22 remote trust model |

The first target is invited participants on one computer. On one host, checks execute proposal code under the owner's account, which is the trust level local agent clients already have; it is not a sandbox. The mode must not be opened to remote or untrusted participants before A07. Structural and synthetic tests do not validate the mode; a real dispute with live clients and owner acceptance is a separate check.

## Harness2 integration workstream

**Architecture approved on 2026-10-23; partial foundations implemented in 0.8.7.** Integrate [Google Research Harness²](https://github.com/google-research/harness2) as an optional optimization engine behind the existing Hakengaisya workflow/MCP plugin. Reuse its Propose-Probe-Compose method through a thin adapter, while Hakengaisya retains dispatch, supervision and delivery acceptance. The independent evaluator continues to supply contextual model observations.

The objective is to improve delivery quality and cost efficiency by learning which execution profile works for a particular model and task context. Expensive optimization should produce reusable profiles for later tasks. Capability gains and savings will be measured in the 0.9 real-task comparisons.

### Architecture and integration points

The intended loop is:

```text
Hakengaisya task planning and dispatch
  -> worker execution and direct-supervisor review
  -> local execution evidence and optimization trigger
  -> Harness2 Propose-Probe-Compose in isolated trials
  -> baseline comparison, independent review and validation
  -> versioned profile promotion or retention of the current profile
  -> profile selection for subsequent matching tasks
```

Add `packages/optimizer/` for the adapter, experiment state and local profile/experience store. Keep the upstream Python core as an optional worker, with a pinned upstream revision and preserved license/provenance records. The 0.8.7 core bridge runs natively on Windows with path normalization; the full upstream benchmark runner still targets Linux/WSL2; the existing Node.js workflow remains usable without it. Reuse existing authorized host/model connections for execution and advanced-agent review.

| Integration point | Planned change |
| --- | --- |
| `lib/types.ts` and `lib/workflow.ts` | Associate attempts and journal events with an immutable profile version, execution snapshot and optimization job |
| `lib/dispatch.ts` | Select a compatible promoted profile and include its materialized instructions in the dispatch envelope; pin the profile for that attempt |
| `lib/commands.ts` and the existing MCP plugin | Add short job-start/status/cancel and profile-management commands; keep long experiments outside the run-file lock and MCP request handler |
| `packages/optimizer/` | Implement `HakengaisyaTaskAdapter`, the Python-worker bridge, local evidence capture, isolated trials, promotion policy and rollback |
| `packages/evaluator/` | Preserve the current scoring/recording contract initially; keep model-plus-profile performance in a separate local optimization record |

Initial editable surfaces are execution prompts, skills, memory and tool guidance. Apply them as versioned per-attempt overlays. Keep task acceptance criteria, evaluator weighting, supervisory authority, core controller logic, permissions and credentials outside the optimizer's editable surface. Script, hook and plugin generation can follow after the initial profile path is validated.

### Tracked implementation sequence

O01/O03 have a partial 0.8.7 foundation: immutable scoped jobs, a pinned Python core worker, shared CLI/MCP job/result commands, bounded native-host requests, direct-supervisor adoption and a deterministic local example. See [the integration evidence](docs/harness2-integration.md). Complete source/environment telemetry, promoted profile versions and start/status/cancel lifecycle tools remain pending. The other items below are still planned. The target column expresses sequencing, not a completed release commitment.

| ID | Target | Deliverable and completion evidence |
| --- | --- | --- |
| O01 | 0.8.x foundations | Define execution-evidence, optimization-job and profile schemas. Bind `run_id`, `packet_id`, `attempt`, source/input snapshot, model/route/effort, environment, profile version, usage and review references. Distinguish live delivery, replay/probe and synthetic records; cover incomplete telemetry and stale evidence in contract tests. |
| O02 | 0.8.x foundations | Implement immutable local profile versions, compatibility matching and dispatch integration. Record the effective profile hash per attempt and preserve the base configuration when no compatible promoted profile exists. Test reproducible materialization and version pinning. |
| O03 | 0.8.x scaffold; 0.9 live validation | Build the optional Python-worker bridge and shared CLI/MCP job commands. Pin the upstream revision, record local adaptations, and verify start/status/cancel, restart recovery and optional-worker-unavailable behavior. Real model execution depends on a connected host adapter. |
| O04 | 0.9 real-task integration | Implement `HakengaisyaTaskAdapter` against the upstream task/execution/trajectory interface, starting with one supported Codex execution path. Capture actual artifacts, tool outcomes, test logs and usage. Run baseline/candidate trials from the same source snapshot in separate worktrees with separate build/output state and explicit process, network and credential controls. |
| O05 | 0.9 controlled experiments | Run a bounded Propose-Probe-Compose cycle on real tasks. Compare the original profile with candidate and composed profiles using the same task, worker model/effort, environment and declared execution limits. Reuse a prior baseline only when its snapshot and execution contract match. Record all proposal, execution, composition, selection, reflection and retry costs. |
| O06 | 0.9 promotion and rollback | Add independent advanced-agent comparison, fixed technical checks and held-out similar tasks. Always include the current profile as an eligible outcome. Promote a scoped version only when it meets the declared quality/cost criteria; preserve the incumbent otherwise. Demonstrate regression detection, rollback and unchanged in-flight version bindings. |
| O07 | 0.9 experience and routing | Store evidence-backed lessons, failed approaches and profile performance by model/version, project, task type and difficulty. Retrieve relevant experience and promoted profiles during later dispatch. Keep these results separate from model capability ratings and the evaluator's de-identified upload contract. Verify profile/model changes trigger appropriate revalidation. |
| O08 | After the first validated 0.9 path | Enable bounded automatic triggers and broader host support. Start from repeated attributable failures, an explicit supervisor improvement request or deliberate optimization runs; expose configurable budgets, concurrency, cooldowns and stop conditions. Add OpenCode and further executors after the first path has reproducible live evidence. |

O01-O03 can progress alongside the existing 0.8 preset and same-host work. The P01-P10 and F01-F05 requirements retain their current priority and exit conditions. O04-O08 depend on actual host execution and belong to the 0.9 validation track; recording this plan does not advance the suite version.

### Promotion and measurement contract

A profile moves through candidate, tested and promoted states, with rejection and rollback history retained. Promotion applies to an explicit model/task/project scope. Each task still follows its normal direct-supervisor acceptance contract.

Use the existing advanced-agent review capability in a separate review context. Compare anonymized baseline/candidate artifacts and observed technical evidence against fixed criteria; retain the baseline when evidence is insufficient or the candidate regresses. The initial technical path should exercise compilation, targeted tests and regression checks. Evaluate transfer on similar tasks held out from profile development before making the profile a reusable default. Keep final holdout outcomes outside iterative optimization inputs and refresh that holdout when it becomes development evidence.

Track three primary configurations on the same task set: an ordinary model with the current Hakengaisya workflow and advanced review; the same setup plus Harness2 optimization; and a frontier-model reference. Report acceptance/pass rates, regressions, human rework, wall time, model calls/tokens and total measured cost, including advanced review and all optimization attempts. State the reference workflow and budget explicitly. Account separately for one-time profile development cost and later reuse cost; use repeated matched runs to distinguish improvement from execution variability.

Store source, patches, trajectories and detailed evidence locally. Send the independent evaluator only its existing permitted de-identified fields. Automatic triggers must have a task-level and run-level budget, avoid duplicate optimization of the same evidence, and leave ordinary task delivery usable when optimization is unavailable.

## Required preset baseline for 0.8

This is the initial baseline within the suite's technical/product scope, not a claim to cover every industry. Record additions, exclusions or inapplicable scale variants explicitly instead of silently reducing coverage to reach 0.9.

| Family | Representative work | Current material | Missing before preset completion |
| --- | --- | --- | --- |
| Bounded technical task | Small tool, script, localized implementation or defect correction | bounded-software revision 1.0.0: executable micro/small variants and explicit larger-scale exclusions | Declared bounded scope structurally validated; broader technical subtypes need reviewed extensions and actual model/tool acceptance remains a 0.9 activity |
| Web application / backend service | Frontend/backend delivery and integrated release | Software-delivery reference and technical runtime | Source-backed project workflows, applicable scale overlays and integration/release evidence contracts |
| Desktop / mobile client tool | Host integration, UI, packaging and target-device behavior | General technical controls only | Company/process research, platform/tool prerequisites, device checks and release/handoff workflow |
| Technical product discovery / design | Problem framing, evidence, prototype and validated requirements | Product-design reference | Runnable preset contract, actual research/validation boundaries and scale-specific ownership |
| Independent game | Prototype, representative slice, content production, stabilization and release | Seven-position organization, five-position merge and phase examples | Work graphs, cross-discipline handoffs, real artifact/playtest gates and explicit human/tool dependencies |
| Data / database work | Data investigation, pipeline, migration, quality checks and delivery | Initial research seeds only | Context-specific workflows, ownership, data-access boundaries, rollback and acceptance contracts |
| AI / model integration | Model/tool adapters, evaluation, retrieval or agent-service integration | Evaluator and Jev component examples | General project preset, capability/readiness checks, reproducible evaluation and release criteria |
| Maintenance / technical investigation | Diagnosis, legacy inspection, bounded reverse engineering and incident correction | Generic retry/block controls | Evidence-first investigation flow, supported scope, correction ownership and restoration/acceptance checks |

Education and standalone artistic production remain deferred. A game preset may name art/audio/human-review requirements, but this does not enable automatic aesthetic scoring in the technical evaluator. Unknown capabilities and unavailable adapters must stay explicit.

## Scale coverage

| Variant | Structural intent | What the preset must explain |
| --- | --- | --- |
| Micro / bounded | Existing supervisor plus a coherent qualified owner; add independent technical checking when needed | Which responsibilities can combine, meaningful acceptance and when to expand |
| Small project | Working lead(s), a few producers and appropriate independent checks | File/artifact boundaries, upward acceptance, limited specialist use and useful parallelism |
| Multi-stream / medium | Several delivery cells with bounded superior scopes and explicit integration ownership | Inter-cell interfaces, shared services, reviewer capacity and phase transitions |
| Large / multi-team | Additional scoped subteams only when independent streams and review load justify them | Hierarchy, integration gates, cross-team contracts and evidence that the design is structurally coherent |

These are work patterns, not fixed headcount promises. Each family needs all applicable variants, or a documented reason why a variant is outside its supported scope. Logical positions, real model contexts and concurrent agent calls remain separate. Large structural simulations are not evidence that a large live organization is ready.

## Definition of a complete 0.8 preset

- [ ] Applicability, exclusions, project inputs and expected deliverables are explicit.
- [ ] Company/practitioner sources are cited with review dates, adoption decisions and transfer limits.
- [ ] The preset produces a usable draft work graph, not only a role chart.
- [ ] Every delivery unit has required inputs/outputs, a responsible superior, acceptance evidence and a correction destination.
- [ ] Parent-level integration requires its own evidence; child acceptance does not automatically accept the parent delivery.
- [ ] Phase gates, scope changes, blocked tools, missing evidence, bounded retries and handover are defined.
- [ ] Applicable scale variants explain role combinations, working leads, independence and expansion/reduction triggers.
- [ ] Model/tool qualification and startup/handoff/review cost assumptions remain explicit; missing data is not zero.
- [ ] Technical, human and external-provider steps are identified without invented observations or implicit external authorization.
- [ ] Structural checks and simulated successful/failing paths pass for the supported variants.
- [ ] A reader can choose and inspect the preset, understand its limits and reproduce its documented example.
- [ ] Applicable same-host supplier handoffs identify the buyer, supplier lead, client capacity, scoped artifacts, wake/delivery method and buyer acceptance; direct single-agency/router use remains available.

These boxes define each preset's contract. They do not state that the whole library is complete.

## Gate from 0.8 to 0.9

- [ ] P02-P10 are complete with linked artifacts and checks.
- [ ] F01-F05 have the declared same-host adapter/coordination contracts and implementation required for the supported client scope; unconnected paths remain explicit blockers.
- [ ] A01-A05 deliver same-host adversarial development with runner-executed checks and an owner verdict; A06 and A07 remain explicit later work.
- [ ] Every required family has a complete preset and applicable scale coverage, or an explicitly recorded scope decision.
- [ ] Preset selection/expansion preserves deliverable dependencies and superior-subordinate authority.
- [ ] Cross-preset structural tests, negative paths, clean-checkout build, documentation and privacy checks pass.
- [ ] The real-task test matrix, baseline comparisons, measurement format and supported host/tool scope are ready.

**Current gate status: not met. Remain on 0.8.x.** Real-task trials can reveal issues earlier, but they do not justify skipping preset completion.

## 0.9 real-task validation and optimization

- [ ] Exercise representative real tasks and applicable scales using the completed presets.
- [ ] Verify actual native model/tool invocation and actual context/reporting bindings in the supported host.
- [ ] Verify actual same-host Desktop/Desktop, CLI/CLI, Desktop-buyer/CLI-supplier and CLI-buyer/Desktop-supplier flows where claimed, including unavailable clients, stale/duplicate replies and uncertain execution.
- [ ] Trace complete task delivery, supervisor rejection/correction, missing capability, interruption/recovery and final acceptance.
- [ ] Compare suitable direct/smaller-team baselines with the same acceptance criteria; record observed cost, latency, startup, waits, handoff and rework. Preserve unknown measurements.
- [ ] Establish de-identified evaluator recording, deduplication, queue/retry and useful contextual feedback without polluting live evidence with simulations.
- [ ] Validate the first [Harness2 integration path](#harness2-integration-workstream) on real tasks: execution capture, isolated baseline/candidate trials, advanced-agent review, held-out transfer, scoped profile promotion and rollback (O01-O07).
- [ ] Compare the current and optimized ordinary-model workflows with a declared frontier-model reference; report total optimization/review cost, task quality, rework and latency, separating profile-development cost from reuse.
- [ ] Enable bounded automatic optimization and additional executors only after the first path is validated; record unavailable adapters and the tested support scope (O08).
- [ ] Revise presets and routing from observed outcomes, repeat the affected checks and preserve failed attempts.
- [ ] Document coverage, reproducibility and unresolved limitations; passing a synthetic test is not a completed real-task case.

## Gate from 0.9 to 1.0

- [ ] Representative supported workflows meet real task and user acceptance criteria.
- [ ] Important failure/recovery paths are demonstrated and release-blocking defects are resolved.
- [ ] Efficiency/cost claims are backed by comparable measurements and do not hide quality or rework costs.
- [ ] Installation, first-use setup, examples and error guidance work in the declared supported host/version scope.
- [ ] Model/tool limitations, privacy requirements, evidence semantics and operational controls are clear.
- [ ] Any optimizer/profile features included in the supported release scope have reproducible baseline comparisons, promotion/rollback evidence and a working optimizer-disabled path; experimental integrations remain explicitly labelled.
- [ ] Code, presets, documentation and release checks are consistent and reproducible.

No fixed date or patch count advances a milestone. Optional hosted-evaluator operation has a separate deployment track; a public source repository is not a hosted service, and hosting is not silently promised for 1.0.

## Later desktop platforms

Keep the current Windows workflow focused on everyday use by the project owner. Consider native macOS and Linux installation, client registration, updates and recovery later. Move a platform forward when an active user requests it and describes a concrete need. Existing source builds or CI checks do not establish desktop support. This work has no target date and is outside the current release gates.
