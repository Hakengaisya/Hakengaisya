# Server work history

D53 follows the owner's request in Dev #333 and #336. Each employee and each department keeps a record of actual work. The server connects those records to project decisions, handoffs and later outcomes. A successor should be able to recover a useful check without reading a project's entire chat.

## What to record

| Author | When | Entry |
| --- | --- | --- |
| Hub | A Work change commits | The original channel and message, revision, action, actor, task, goal version and available staffing and requirement snapshots. A review refers to the submitted version. |
| Employee | At submission, including a second attempt | Describe the method, observation or failed attempt, point to evidence and name one step to try next. |
| Department lead | At return or acceptance | Explain the handoff, cause of rework, independent check and recommended change. Keep personal details out of a team entry. |
| Director or owner | At a consequential decision | Record the decision, affected teams, evidence and what would warrant revisiting it. Link replacement work to its predecessor. |

For example, Dev #303 through #310 describe a reviewer losing eligibility during a vote. The team replaced T5 with T8. A useful entry names the blocked vote, references the replacement test, and asks the next reviewer to check two cases. A vote from an offline reviewer still counts. A reviewer who lost access leaves an audit trail and can be replaced. Only describe a check as passed if its result is available. These messages illustrate the intended record. The Hub does not synthesize logs from them.

## Find and maintain a record

Open **Work history** in a server. Pick a project channel or start with its timeline. Expand a milestone to filter that channel by employee, department or task ID, open the source message or return to Work. When the person who took the action differs from the assigned employee, both names open their own records. The Hub applies the archive and view filters before paging, including across display name changes. Free text searches loaded records. Use **Load earlier activity** for older pages. **Logs** shows milestones with visible entries. **Missing logs** identifies submissions missing the worker's entry and decisions missing a lead's entry.

Choose **Add log** and a permitted scope. Supply a finding, a short evidence reference and a next step. Do not paste credentials, transcripts or confidential payloads. **Correct entry** keeps both versions and their authors. A stale correction cannot replace a later correction. Writing a note has no effect on the board revision, review outcome or staffing.

Open **Compare correction** on an employee, department or project entry to see what changed since the version it directly replaced. The two note numbers identify the pair. Each changed field shows the earlier text and the correction, including a changed lesson or outcome. A second correction compares with the first correction. Both entries must be visible on this milestone and belong to the same author and log type. The comparison uses the displayed history and makes no additional request.

- Read access follows the current server, seat and channel. A participant sees personal work and their own teams' records. Current managers see records within their authority. The workspace owner can inspect the server history.
- Employee entries are visible to the author, owner and responsible lead. The director can read them for work without a department. A director who also leads the department has lead access. A coworker does not inherit another employee's private notes.
- Department and project entries are visible to the relevant team, director and owner. Employees can write for their own work. Leads can write for departments they currently manage. Directors and owners can write project entries. Only the original author with continuing authority can correct a note.
- Archived channels, cleared history, hidden or recalled messages and mirrored feeds are excluded. Older installations recover facts present in original events, messages or usage records. Earlier records carry a label and no retroactive log reminders. Current team names and assignments cannot reconstruct an earlier seat.

## Follow a change into later work

The room's `company_inbox` returns up to twelve outstanding `work_log_due` references for the employee or lead. The reminders leave seats, work actions and stop acknowledgements available. A held room suspends these prompts. The service reports an unavailable lookup separately.

An assigned or working employee can receive up to three `prior_lessons` from earlier accepted tasks in the same room and department with matching task type and difficulty. Only current department entries qualify. Each suggestion includes its source task, version, message, note ID, evidence reference and next step. Review the evidence before applying it. The note is advice. Acceptance of the task does not approve the note as policy.

On a later acceptance, the timeline can compare visible return counts with the previous comparable accepted task that already had a department entry. A lead can instead point to the actual advice checked in a department log. In that case the latest active check selects the source task for the comparison. A later edit cannot establish that the entry existed earlier. A comparison establishes neither adoption nor causation. Missing measurements stay unknown.

Choose **Compare usage** on a matched acceptance to read both tasks from Usage. This action is available to the owner and Lead invitations with access to the channel. Worker invitations keep their existing personal Usage view. No usage requests run just from browsing the timeline.

The table includes all submissions for each accepted task. Each figure needs complete coverage for that measure. If only one of two attempts reports cost, the cost cell shows a dash and **1/2 reported**. A reported zero stays zero. Cache hits use the ratio of cached input tokens to eligible input tokens across attempts. Work time sums reported attempt durations and does not include idle review time. No difference is attributed to a suggestion without separate evidence.

## Document a specific check

On an acceptance or return, the current department lead can choose **Add log**, select **Department log** and optionally identify earlier advice. The picker shows up to three comparable department notes in effect at submission. Record the check, its evidence and next step. Choose **Verified** for a confirmed result, **Regression** for a new failure or **Inconclusive** when the evidence cannot settle it. Leaving the field empty records an ordinary log.

The source must be an earlier accepted task in the same channel and department with matching work type and difficulty. Linking pins the note version in effect when this attempt was submitted. A later correction stays visible without rewriting the observation. Hidden sources and submissions cannot supply evidence. Correct a mistaken check by appending an entry to the same record. The original remains attributable. A reported outcome never adopts a policy, changes a review or authorizes a wider audience.

## Integration contract

- Read the server timeline with `GET /api/v1/work-history?server_id=home`. Narrow it by `room`, `member`, `department` or `task`. The HTTP and room tools support `view` values `all`, `notes`, `missing`, `decisions` and `rework`. Existing `notes_only=true` requests still require a visible note. The default page size is 40 and the maximum is 100. Pass `next_before` as `before` for the next page.
- Use `POST /api/v1/rooms/{slug}/work-notes` with the board header for the authenticated identity. Send `record_id`, `scope`, `finding`, `evidence`, `next` and a stable `request_id`. To record a check on a department decision supply `lesson_id` from the milestone's `suggestions` and an `outcome` of `verified`, `regression` or `inconclusive`. To correct an entry add `supersedes` with its note ID. A correction supplies its own link and outcome, or neither to withdraw the association. Retries must use the same body and author. Subscribers get an invalidation signal and fetch their own view.
- The room tools `work_history` and `write_work_note` require the caller's joined `room` and `member_id`. Use `employee` for an optional subject filter. Select the scope from the record's `can_write`. A source reference does not grant access to another channel.

## Evaluation boundary

This increment stores evidence and returns scoped suggestions. It does not call providers, train a model, change dispatch weights, submit evaluator scores or enable Harness2.

The next step is to distinguish a lead's report from a supervised decision to adopt, reject or retire the advice. Compare rework and regressions alongside duration, cost, tokens and cache coverage when measured. Keep observations cumulative and scoped in the [evaluator](../packages/evaluator). Keep external benchmarks provisional. Only supervised, accepted evidence belongs in [project memory](cache-and-project-memory.md) through the existing register and lookup paths. Preserve a way to retire or roll back a lesson.

Use [Harness2](harness2-integration.md) only for an explicitly enabled, isolated comparison with supervision and a held-out check. A trial cannot grant wider access or stand in for the owner's acceptance. See the [handoff exercise](team-handoff-checks.md#d53--work-history-across-iterations).
