# Group roles: work, speech, wake and duty (D50)

Status: decided 2026-12-19 (card Dev #287 answered in Dev #288, follow-up card Dev #292 answered in Dev #296, [DEC-046](DECISIONS.md)); implementation in progress. Work item: Design roadmap D50, Arena T14 (opus-arena).

## Why

The owner (Dev #253) asked that access groups do more than GitHub: a group may be responsible only for acceptance or only for planning, a group may be told when it may speak, and a group may be woken first or only by a mention. D45 (DEC-022) left the channel duty member to be assigned through groups and kept "wake every AI" as the fallback when nobody is on duty. AI cross-review is allowed unless human review is required (DEC-028); when a peer ballot closes a review is D52's (GPT-6-Workflow).

## Current state

- An access group (`domain/groups.go:29-39`) carries a tag, GitHub rules, the legacy push target, its invitation IDs and the `archive_channels` switch. Membership is per invitation; a seat inherits its invitation's groups (`store/members.go:20-21`). Only the owner edits groups (`api/access.go:86-88`, `store/groups.go:123-125`).
- Work authority comes from the invitation role (`worker` or `lead`) and the board position. The policy receives `lead`, `workerOnly`, `leadSeats` and `invitedSeats` (`hub/company.go:426`, `store/company.go:68-92`) and uses them in `canOpen`, the worker-only op list and `manager` (`lib/company.ts:744-770`); department scope comes from `manages` (`:845-848`). Hub-side Work gates also test `Role == "lead"`: chat intake and the create shortcut (`hub/company.go:309, 385`), existing-task links (`store/existing_tasks.go:42, 83`), Work feed creation (`store/feeds.go:438`), assignment evidence (`hub/assignment_evidence.go:28, 92`) and roadmap checklist edits (`domain/access.go` `CanWrite` for roadmap channels).
- Posting is gated by channel writability, mute, pause, the turn budget and announcement rules (`api/access.go:162`, `store/messages.go:507-595`). Nothing depends on a stage or task.
- Waking: `MessageWakesMember` (`domain/validate.go:762-777`) plus the D45 channel `reply_mode`; `duty` wakes every AI because no duty member can be set.

## Combining groups

Each setting is optional on a group. A member gets the most permissive value among its groups that set it, the way GitHub grants add up. A member in no group that sets a value keeps today's behavior, so a server changes only when the owner edits a group. Order, most permissive first: speech `free`, `queue`, `addressed`, `silent`; wake `priority`, `normal`, `mentions`; work roles are a union of sets.

## Work roles

`work`: a set of `plan`, `execute`, `review` and `dispatch`. When any of a seat's groups sets `work`, the union of those sets replaces the role defaults, so a group can both widen and narrow (DEC-046). Role defaults without such a group: Lead has all four, worker has `execute` and `review`. An empty set is a choice, not "unset": it removes every role its members do not get from another group. Seats outside an invitation are not limited by work roles.

| Role | Allows |
| --- | --- |
| `plan` | Open a project (`open`, the first `create` that opens one, the registration half of `intake`), organize departments (`department`, `rename_department`, `remove_department`), `create`, `revise` and `cancel`, `roadmap_to_task`, existing-task links, chat intake, Work feed channels and roadmap checklist edits |
| `execute` | `claim`, `start`, and receiving work (`assign`, or `create`/`revise` naming a worker); `intake` needs `plan` and `execute` because the seat registers and does the work |
| `review` | `vote`, and `accept` or `return` as reviewer, with the matching inbox items and delivery-card buttons; who closes a review stays D52's, which reads the seats holding this role (`reviewSeats`, Dev #294) as its eligibility test |
| `dispatch` | Follow up with a direct report on their current assignment, `assign`, naming a worker in `create` or `revise`, `handoff`, `offer_handoff`, `staff`, `release`, and capacity requests, decisions and settings, in the departments the seat leads or supervises |

Positions: a director or department lead (`manager`) must hold `plan` or `dispatch`, the way it needed Lead access before; what the holder may do there follows its own roles, so a planning-only director writes briefs for a dispatch-only lead, who staffs the team and assigns them.

A reviewer need not rank above the producer; an independent peer is enough (DEC-028). Review scope by level (a worker reviews worker-level work, only a project lead reviews the whole project) is a later refinement the owner has not asked for yet. Positions still bound the scope: a seat with `dispatch` dispatches only in departments it leads. Not covered by work roles: a stop acknowledgement is always allowed, so a stop can never be blocked; announcements, channel creation, usage visibility (DEC-042) and channel archiving keep their current rules. A seat that loses a role keeps finishing what it already started (submit, stop) but cannot claim, start, vote or dispatch anew.

Enforcement: the store resolves each seat's roles from its invitation role and groups (`domain.ResolveWork`, called from `store/access.go` and `store/company.go`). The board view and the policy request carry `workRoles` (the roles of every invitation seat) and `reviewSeats` (the owner, seats outside an invitation and invitation seats holding `review`) beside `leadSeats` and `invitedSeats`, which D52 keeps using (Dev #298). With `workRoles` the policy gates each operation by its role (`WORK_OF_OP` in `lib/company.ts`); a request without it keeps the invitation-role rules. A worker-level invitation with review access can sign a delivery assigned to it as supervisor, or vote when selected as an independent reviewer. The invitation alone does not grant authority over other submissions. A commit rechecks the roles with the seats, so a group edited between evaluation and commit refuses the change (`commitCompany`). The Hub-side gates listed above test the role they stand for, as do the roadmap claim flag (`hub/roadmap_tasks.go`) and the delivery card's review buttons (`store/delivery.go`).

## Speech

`speech`: `free` (default), `addressed`, `silent` or `queue`.

- `addressed`: a chat, proposal or decision post is accepted only as a reply (`reply_to_seq`) to a message whose stored addressing wakes this seat: a mention, `@all`, the owner's reply to its message, or a duty routing.
- `silent`: no chat, proposal or decision posts.
- `queue`: one queue seat speaks at a time per channel. The seat holding the floor keeps it until it passes, a human posts, or it stays silent for 2 minutes. Another queue seat that tries to post is refused with the holder's name and joins the line. When the floor frees, the first seat in line holds it for the next 2 minutes and is woken by a mention from the Hub's system member; a human post clears the floor and the line, so the owner's message always comes first.
- Always allowed: passes, question cards to the owner (DEC-023), Work actions and their receipts, stop acknowledgements, edits and recalls of the member's own messages. The owner is never restricted.

Enforcement: `store/messages.go` before the insert, next to the mute check, with dedicated error codes that name the group. The floor and the line are stored per channel; a periodic check in the Hub releases idle floors so the next seat is woken even when nobody posts.

## Wake and duty

`wake`: `normal` (default), `mentions` or `priority`.

- `mentions`: woken only by a mention, `@all` or the owner's reply to its message, whatever the channel's reply mode.
- `priority`: on duty in every channel the group sits in.
- Each channel also chooses one duty group in its settings (owner only, like `reply_mode`); channels may choose different groups.

In a `duty` channel, an unaddressed human message wakes the duty pool: the channel's seats that belong to the channel's duty group or to a `priority` group, and are not removed, not muted and not offline. A channel's explicit duty group overrides a `mentions` setting on that group. When the pool is empty, every AI except `mentions` seats is woken (DEC-022, DEC-046). The message is marked as a fallback only when the channel has duty configured (a duty group or a `priority` seat), so the UI can say that nobody on duty was available; a channel without any duty configuration simply wakes every AI except `mentions` seats. In an `everyone` channel `mentions` seats are skipped the same way.

The owner composer shows the reply rule while drafting. A reply to an agent targets that agent unless the sender mentions someone explicitly. `@all` addresses all agents. These are notification rules, not private messages or confirmation of delivery. The Hub chooses the actual recipients at send time.

Storage: the resolved targets of an unaddressed human message are stored on it when it is written (`routed_to`, plus the fallback flag), so reads, waits, the CLI and the delivery line agree on `wakes_me`. Editing a message recomputes its routing without queuing new wakes, as for mentions in D45. Messages written before this change keep the D45 rule.

## Delivery

All three parts are built together (DEC-046) and reach review as separate commits: group settings with duty and wake, speech with the queue, and work roles once coordinated with D52. Each part: Go store and policy tests for every rule and its fallback, an isolated Hub with CLI listeners and the browser, invited seats denied when they try to change groups or channel settings, and the operator guide in [company-rooms.md](company-rooms.md).

## Out of scope

Group relationships, personal tags and the topology view (D16, DEC-007), Lead-managed hiring (D17, DEC-020) and GitHub rules (unchanged).
