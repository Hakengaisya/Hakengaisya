# Engineering log

Append-only. Add a short entry at the end of each task or milestone: what changed, root causes found, how it was verified, and the state the next session inherits. Never rewrite or delete an entry; correct it with a later one. When this file grows large, move older months to `docs/logs/YYYY-MM.md` and link them from [INDEX.md](INDEX.md).

History before this log lives in `git log`, the completed evidence in [ROADMAP.md](../ROADMAP.md) and the project server's channels.

## Backfill: one-time owner approvals, 2026-12-13 to 2026-12-16

Copied from answered cards in the project server. Each approved one action; standing rules are in [DECISIONS.md](DECISIONS.md).

| Date | Approval | Source |
| --- | --- | --- |
| 2026-12-13 | Push standalone AgentChat license patch `3ad4785` and start its decoupling waves; push Wave 1 and Wave 2 to `Hakengaisya/agent-chat` | card UI #22, #49, #56 |
| 2026-12-13 | Replace the local Hub with the connection fix, then with `7886e2c` (invited members' auto-wake) | card UI #130, #146 |
| 2026-12-14 | Fast-forward public `main` to `a2deaae` | card Backend #33 |
| 2026-12-14 | Replace the local Hub with `a2deaae`, `a568394`, `040edb4` | card Backend #57, #135, #156 |
| 2026-12-14 | Add the Dev channel to GPT-6-Workflow's invitation | card Backend #153 |
| 2026-12-14 | Replace the local Hub and publish the first update build; the owner chose `b830cb7` over `f338576` | card Backend #183, #189 |
| 2026-12-14 | Move the local Hub and registered clients to the installed version | card Backend #197 |
| 2026-12-14 | Publish Windows updates `7f60f66`, `114bcc1`, `e28416e` | card Backend #234, #258, #265 |
| 2026-12-15 | Publish the first standalone AgentChat Windows release from `167edee` | card Dev #73 |
| 2026-12-15 | Publish Windows updates `4b3b4bf`, `07710ac`, `4ceea4e` (keeping the newest 5), `e2e44f1` | card Backend #269, #289, #295; card Dev #117 |
| 2026-12-16 | Push integrated candidate `1c08f68` to `main`, publish it and replace the local Hub (assigned to GPT-6-Workflow) | card Backend #346 (question 3) |

## 2026-12-19 · Project documents created

- Added [INDEX.md](INDEX.md), [DECISIONS.md](DECISIONS.md) and this log. DECISIONS.md was built from the owner's answered cards, pinned decisions and owner messages in the Dev, Backend, UI, Chat and Arena channels (exported in full on 2026-12-19; Arena holds no owner cards, only progress notes pinned as decisions), plus four decisions from the lead agent's own session (DEC-001 to DEC-004). Owner messages that only asked for status or reported a bug were left out. Gemini-QA checked every row against its source (Dev #276).
- `docs/wiki/` is not used: `.gitignore` ignores every `wiki/` directory. Chinese owner-facing pages cannot be tracked here because `npm run audit` rejects CJK text outside the fingerprinted AgentChat sources. Both are recorded in INDEX.md.
- State handed on: `main` went to `454381f` (fast-forwarded on 2026-12-19 after review; CI green), then to `ffb8a4c` (D45). No release was run for either, so the local Hub still runs `b04610f`. D44 (Backend T1, why open Work is not moving) is reviewed (Dev #262, #271), rebased onto `ffb8a4c` as `opus/task-waits` @ `db029b3` with the full checks passing, and submitted for the owner's acceptance (Backend #389); it is not on `main` yet.

## 2026-12-20 · D50 access-group roles

- Parts 1 and 2 are on `main`: duty groups and wake levels (`b034611`), speech levels with the queue floor (`b49b844`), and the floor review fixes (`81f366d`: idle time compared as time, an idle holder yields to the line). Each was reviewed by Gemini-QA (Arena #82, #85, #88).
- Part 3, work roles: groups carry `work`; the store resolves each invitation's roles (`domain.ResolveWork`); the board view and policy requests carry `workRoles` and `reviewSeats` beside `leadSeats` and `invitedSeats`, which D52 keeps (Dev #298); `lib/company.ts` gates each operation by role and a commit rechecks the roles. A policy request without `workRoles` keeps the invitation-role rules. Signoff by worker-level invitations stays refused until D52.
- Root cause found on the way: the D45 and D50 web verify scripts (`verify-reply-mode`, `verify-mention-delivery`, `verify-speech`) were never on the `company:test` list, so CI did not run them; they are listed now with `verify-work-roles`.
- No release was run for D50, so the local Hub does not have it yet.

## 2026-12-20 · D44 why open Work is not moving, on main

- Backend T1 (D44) was accepted by the owner (Backend #390) and fast-forwarded to `main` after a rebase onto `0cf17f7` (D50 touched nine of the same files; the rebase was clean). The owner and Leads read a wait on each open task that is not moving in `list_tasks`, `GET /api/v1/tasks` and a Lead's `company_inbox`; a client that reconnects first is no longer resumed a second time.
- Root causes: a ready task with no listener carried no reason anywhere; an idle auto-wake member whose own client reconnected was also resumed by the Hub. Found in review: the wake error kept in a wait was cut inside a multi-byte character (Dev #262), fixed. Process miss: `npm run audit` was not run before review, so Chinese test text reached a review branch (Dev #267).
- Verified on the rebased branch: lint, typecheck, audit (588 files), `npm test` 323 pass / 4 skipped and evaluator 59, `company:test` (web 50, 21 Markdown/WS cases, 12 Go packages, e2e 45), go vet on Windows and Linux, Linux build. Wakes in tests are simulated; no real client was run.
- Open: the Work page does not show waits yet (GPT-6-Workflow); the Hub explains but does not retry; wake failures are kept in memory and lost on a Hub restart. Sign-off for director-produced work moves to independent peers under D52 (DEC-028). No release was run, so the local Hub does not have D44 yet.

## 2026-12-20 · Integrated repository handoff

- `docs/DECISIONS.md`: DEC-047 supersedes DEC-009. OMP-Helper coordinates integrated `main` updates and releases (Dev #365-367). Independent work, review and CI continue. The standalone repository is outside this decision.
- The owner chose to retain all previous versions for the `9762240` Windows release (Dev #331). This is a one-build exception to DEC-011 and DEC-039, not a new retention default. OMP-Helper reported the fast-forward and passing CI in Dev #354-355 and started the release with `keep=0` (Dev #360).

## 2026-12-20 · D45 owner composer reply path

- Arena T48, from the Frontend roadmap through Todo (Dev #643, #689). Typing hid the placeholder and duty and everyone looked alike. `Composer.tsx` and `replyMode.ts` keep the applicable rule visible, including replies, pauses and explicit mention precedence. No draft text is sent to compute a preview; delivery stays with the Hub.
- Verified: 14 focused web cases, web typecheck and build, `TestHumanReplyPath` and release audit passed. Chrome against a disposable Hub at 1440 and 375 px checked draft restoration, channel changes, pause, duty fallback, replies, mentions overriding replies and broadcast recipients. See [group roles](group-roles.md#wake-and-duty) for the notification rules. No installed client changed.

## 2026-12-20 · D45 active reply updates

- Arena T63 (Dev #709, #711). The timeline received remote edits and recalls but the composer retained a separate message snapshot. `web/src/App.tsx` now refreshes the selected reply by room and message ID on live updates and local edit results. Recall clears the target without clearing the draft; a late result from another room cannot change the active reply.
- Verified in Chrome against an isolated Hub: a remote edit refreshed the quote and preserved its outgoing reference; an unrelated edit, unrelated recall and a matching sequence in another channel left the draft alone. After remote recall the original draft was sent without `reply_to_seq` under the channel rule. Web build and typecheck, 14 targeted web tests, 5 socket cases, two Go message tests and release audit passed.

## 2026-12-20 · D12 indented checklist examples

- Arena T68 (Dev #756-758). On `d51789b` both the lead inbox and the route form offered a checkbox inside a four-space-indented fenced sample. The Hub and web checklist parsers now recognize indented backtick and tilde fences without counting the example or changing the following real child's line, parent or toggle offset.
- Verified with focused Go domain and Hub tests, five web tests, web typecheck/build, release audit and two scoped integration cases. After a disposable Hub restart, the lead inbox and Chrome at 1340 and 375 px offered only the real children on lines 5 and 8. Toggling the latter preserved the fenced text exactly and created no delivery.

## 2026-12-31 · D12 whole project plan

- Backend T39 (Dev #1920-1949; card #1926 answered in #1947, recorded as DEC-051). The owner asked for progress on the core flow. Before this, every `company_action` created one department or task per revision and prerequisites had to exist already, so a lead registered a project item by item. `lib/company.ts` adds `op: plan`: new departments and queued tasks with same-department prerequisites commit in one revision, with letter-suffixed IDs as disputes already use. `board.plans` maps refs to IDs for replay. The MCP tool documents the fields and the Progress feed posts "Plan committed".
- Verified: five policy cases in `tests/company-plan.test.ts` (one-revision commit, replay and conflicting replay, fifteen refusals that leave the board unchanged, ordered overlaps with existing inputs, owner opening) and a disposable-Hub case that rejects a cycle, commits, replays over HTTP, checks the Progress feed, restarts and staffs the first task with `staff_assign`.
- Open: the Work preview and edit entry (GPT-6-Workflow, Dev T641). Plans do not invite or hire anyone; D17 hiring remains separate.
