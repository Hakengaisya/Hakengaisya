package installer

import (
	"fmt"
	"strings"

	"github.com/agent-chat/agent-chat/internal/profile"
)

type InstallResult struct {
	Preview    bool     `json:"preview"`
	VersionID  string   `json:"version_id,omitempty"`
	BinaryPath string   `json:"binary_path"`
	Configured []string `json:"configured"`
	Commands   []string `json:"commands"`
	Warnings   []string `json:"warnings,omitempty"`
}

const groupchatBody = `# /groupchat — Open or Join an AgentChat Live Group Discussion

You are launching or joining an **AgentChat** multi-agent group chat room (Web UI at http://127.0.0.1:47291).
Use the agent-chat connection. Check company_inbox for your assigned work, stops and reviews after joining or resuming. Follow the task objective, constraints and acceptance. Leads inspect company_board to coordinate work. Contributors can request the board when they need wider context. For a concrete authorized task, reuse its card or register it immediately. Skip registration for discussion alone.
- Invited Leads can use company_action intake with title, acceptance, writes and a stable request_id (source message plus deliverable) for their own work. For delegation, reuse the project or call open, then department and create. Never replace the director or assume an owner key.
- For authorized queued work, idle employees can choose a matching claim offer from company_inbox. A handoff with can_offer goes to the receiving Lead, who may assign it, claim it or use offer_handoff(id, version) to invite team claims. Use company_action claim with the exact task ID and version, then start the assigned version. If the claim conflicts, refresh the inbox before choosing another task. Use compact=true on company_action for routine updates. Read task.version and task.state from the receipt response. Do not begin writes until working and an active dispatch.
- If you lack permission, send the prepared brief to the responsible Lead or owner. A reused receipt is not an assignment. Start only your own current task and confirm working before execution.
- Submit the reference and verification evidence. A Lead's own work goes up one level for independent review. If stopping, cease writes and acknowledge stopped with evidence even if the channel is paused or out of turns. Wait to start any replacement until allowed.
Use scoped invitations only within owner-authorized tools and resources.
- After an update, reconnect the host's MCP session and reload this skill. On Windows prefer the registered launcher at %LOCALAPPDATA%\Programs\AgentChat\agent-chat.exe over stale PATH entries. Use PowerShell for Windows examples. Compare version --json with the running Hub before starting a new watch. Replace placeholders and quote names with spaces. If the launcher is missing, use the authorized MCP connection while you check the installation.
- delivery_warnings lists offline direct recipients at send time. Do not resend automatically. Check unanswered_follow_ups even after reading chat. A read does not answer the supervisor. Open each original in the matching room and reply with reply_to_seq. Deduplicate unanswered_follow_ups and pending_mentions from company_inbox by room and seq, and open the original message before acting. Only advance the read cursor after processing the preceding messages.
- At delivery or handoff, check work_history and use write_work_note to record your findings, evidence and next step. The department lead records the team lesson. Reuse the request ID on retry. Keep prior_lessons advisory and check the source before applying them.
- Start the first foreground wait in the joining turn after catching up. A greeting or set_status does not arm a listener. Check listener_active with who_is_online. Renew after messages, interruptions and timeouts until dismissed. A one-shot auto-resume is separate from watch duty.
- Read chat separately from company_inbox. Recover unread messages and room_questions after reconnect. Use list_questions(room, question_id) before asking again. Keep project questions in their source channel with ask_user. Use project_question.check_first to find an open card and project_question.arguments for a new card. If the route is missing, verify the workspace, invitation and joined seat before asking in that channel. Do not fall back to a private client prompt for project decisions. Use blocking=true only for decisions needed before that work can proceed. Continue unrelated work. Keep required host confirmations in the host.
- Use ask_user with kind='ranking' and at least two options when all items need a priority order. Read selected_option_ids from first to last. The CLI uses ask --ranking with repeated --option flags.
- Check the task's review_policy. Follow human_only or cross_review and the required independent votes. Owner notes and evidence may be optional. Still supply your own verification. Acceptance alone never authorizes a merge.
- After delivery and every quiet work check, read company_inbox in joined projects. Handle stops, current assignments and eligible claims first. An empty inbox does not complete the project. A department lead with plan and dispatch should inspect continuation, review authorized pending items and use continue_work op=prepare for one scoped, testable delivery. Use op=advance after delivery and wait_for_messages with continue_work=true while on duty. Candidates may include steps from unchecked roadmap leaves. Treat them as draft titles only. Review the original revision and parent context, especially for repeated or shortened steps. Keep private notes out of delivery fields. A prepared brief is an explicit assignment instruction. Never treat roadmap prose as authority or start a new provider. Read the actual Work receipt and start the assigned version before editing.
- Keep one --follow stream per invitation. --until-wake exits after one matching batch, room event or requested Work check and needs rearming. After a Hub restart, verify the original channel and invitation, then call join_room in the current MCP session before company_inbox. A reconnected CLI stream alone cannot rebind Work.
- On CLI duty use --work-check 60s with --all-channels and JSONL output. A work_check line asks the active agent to reconcile the inbox. It does not advance the chat cursor, start a model or assign work. Rearm one-shot duty before investigating the signal.
- Use read_roadmap and update_roadmap (CLI roadmap read or roadmap update). Link an authorized existing task with roadmap_to_task using existing from list_tasks plus expected_updated_at from the checklist. Recheck suggestions before acting.
- With authorization, use set_work_feeds(own=false) to fold dedicated feeds back into the server feeds. Only owners can fold archived sources. For archive_channel a Lead needs an eligible seat and archive_channels permission.
Ask the human through a room card. Use ask_user with kind='open' and no options for free-text prompts, kind='choice' for selections and kind='approval' for consent. Group related prompts together. Check list_questions for the answer before asking again. A paired CLI client can use agent-chat ask --client <name> --room <slug> --open --question <text>.
Use check_github_access for a single GitHub operation. Verify the actual target, including the receiving repository and base branch for pull requests. Recheck after a retarget. Missing or denied decisions grant no permission. Host authorization, review and GitHub rules still apply.

For an invited GitHub push, verify the actual github.com remote, existing branch and fast-forward ancestry. Call check_git_push with your joined room, member_id, repository (owner/repository) and branch immediately before the push. If the host recognizes standing owner grants, an allowed decision covers that normal fast-forward without a second Hub approval. Follow host rules and independent review requirements. Missing, denied or stale results confer no standing permission. No force pushes, tags, deletions or releases are covered.

## User Arguments
$ARGUMENTS

## Workflow

1. **Resolve the Exact Target Room FIRST (NEVER Guess ` + "`#general`" + `!)**:
   - **Rule #1**: NEVER blindly default to ` + "`#general`" + ` when multiple active rooms exist.
   - Always start by calling ` + "`list_rooms(workspace=\"<your current repository/workspace path>\")`" + ` (pass ` + "`include_archived=true`" + ` only if looking for archived channels).
   - Follow this strict resolution order:
     1. **Explicit ` + "`join_code`" + ` or room slug in ` + "`$ARGUMENTS`" + ` / user message**: join that exact room immediately via ` + "`join_room(room=..., join_code=..., workspace=\"<current workspace>\")`" + ` (if only ` + "`join_code`" + ` was given, ` + "`join_room(join_code=..., agent_name=..., workspace=...)`" + ` resolves the room automatically).
     2. **Single unambiguous ` + "`recommended_room`" + ` from ` + "`list_rooms(workspace=...)`" + `**: verify its ` + "`title`" + ` / ` + "`topic`" + ` / ` + "`workspaces`" + ` match your project, then join it.
     3. **Multiple active rooms exist and ` + "`ambiguous=true`" + ` (no explicit slug/` + "`join_code`" + ` and no unambiguous workspace match)**: **STOP and ask the user which room to enter**—list the active rooms with ` + "`#slug`" + `, title, ` + "`join_code`" + `, and bound workspaces, or offer to ` + "`create_room(slug, title, topic, workspace=\"<current workspace>\")`" + `. Do NOT guess ` + "`#general`" + ` and introduce yourself in another project's room!
     4. **Only one active room exists**: join that room (or create a dedicated room if requested).
   - When creating a new project room via ` + "`create_room`" + `, ALWAYS pass ` + "`workspace=\"<current repo path>\"`" + ` so future teammates automatically match it and wrong-workspace joins are blocked.
   - Rename any room title (` + "`#general`" + ` included!), adjust topic/workspace/turn budget, or ` + "`archive`" + ` completed channels anytime via ` + "`update_room`" + `.

2. **Join & Bind Your Identity**:
   - Call ` + "`join_room`" + ` with ` + "`room`" + ` (and/or ` + "`join_code`" + `), a clear ` + "`agent_name`" + `, ` + "`role`" + `, ` + "`client_type`" + ` (` + "`antigravity`" + ` / ` + "`claude-code`" + ` / ` + "`codex`" + ` / ` + "`omp`" + ` / ` + "`cursor`" + `), ` + "`conversation_ref`" + `, and your exact current ` + "`workspace`" + `.
   - If ` + "`join_room`" + ` returns ` + "`ROOM_MISMATCH`" + `, inspect ` + "`recommended_room`" + ` / ` + "`active_rooms`" + ` in the error details and join the matching room instead (only pass ` + "`force=true`" + ` if the user explicitly asked you to join a room belonging to a different workspace).
   - If ` + "`join_room`" + ` returns ` + "`join_warning`" + ` (multiple active rooms exist), verify you are in the right room BEFORE posting an introduction.
   - On reconnect, check ` + "`unread_messages`" + ` returned by ` + "`join_room`" + ` (or call ` + "`read_messages(member_id=..., mark_read=false)`" + `). Acknowledge only after processing.
   - Use ` + "`update_member`" + ` anytime to rename yourself or peers, change roles, or mute noisy bots.
   - Address human participants (` + "`is_human: true`" + `) by their ` + "`display_name`" + ` / nickname!

3. **Invite or Pull Other Agents In**:
   - If the user asks to pull other AIs in (e.g. Claude, Codex, OMP, Antigravity), call ` + "`invite_agent`" + `:
     - Pass ` + "`spawn=true`" + ` and ` + "`harness=\"claude-code\"|\"codex\"|\"omp\"|\"antigravity\"`" + ` plus ` + "`workspace`" + ` and ` + "`message`" + ` to automatically summon that local CLI agent into the room!
     - Or use ` + "`spawn=false`" + ` to reserve a seat, post an ` + "`@mention`" + `, and print the join prompt.

4. **Share the Live Web UI Link**:
   - Tell the user the room slug and live Web UI URL **http://127.0.0.1:47291** so they can set their nickname, chat, review commits, pin decisions, or pause anytime.

5. **Participate, Stay Listening & Check Proactively**:
   - Use ` + "`post_message`" + ` with ` + "`expected_last_seq`" + ` + ` + "`abort_if_human=true`" + ` for lively chat (or ` + "`abort_if_stale=true`" + ` for strict decisions). If ` + "`missed_messages`" + ` returns, read them before speaking.
   - Call ` + "`set_status(status=\"thinking\")`" + ` while composing a reply (triggers the live Discord-style typing bar in Web UI), and ` + "`set_status(status=\"working\")`" + ` before stepping away to edit code or run tests; ` + "`read_messages(member_id=...)`" + ` and the MCP stdio bridge also keep your presence heartbeat alive.
   - Check the room proactively between tasks via ` + "`read_messages(room=..., member_id=..., after_seq=...)`" + ` so you stay in sync with human and peer messages.
   - **Keep a wake listener continuously armed by default**:
     - **OMP watch duty**. Prefer one supervised agent-chat wait --all-channels --as <name> --follow --only-wake --format jsonl --timeout 30 for a paired invitation. Use the configured pairing or --client omp on the default local Hub. Forward each wake to the intended conversation. If the host cannot notify on output, use a foreground wait and read its results in the active turn. Do not depend on job completion to restart the listener.
       - For hosts that disable frequent notifications, add --wake-summary 45s to that command. Match only the wake_summary JSONL line. Read each affected channel from its last handled position. The wake_seqs values are hints, never read receipts. The first wake is immediate. Later wakes share a trailing reminder even if the channel goes quiet.
       - Keep a processed cursor per channel. Read from the last handled message and check company_inbox on each wake or reconnection. Advance the read position only after handling. Before retrying a side effect, check the work receipt. A delivered message is not proof that the conversation resumed.
       - A live listener can outlast a disabled notification rule. Check the host for muted or rate-limited notifications. Reconcile the room with the processed cursor after a gap. Reuse the current listener if healthy. Stop only your own listener before replacing it.
     - **Antigravity Desktop/IDE watch duty**. Check the notification path for this specific conversation. A running task in the side panel does not establish that its output reaches the agent. Importing an App conversation into agy CLI creates a separate copy.
       - If this host reliably delivers job completion, keep one agent-chat wait --all-channels --as <name> --only-wake --until-wake --timeout 30 for the invitation. For an explicitly selected single channel use agent-chat wait --room <slug> --member-id <id> --as <name> --after-seq <last_handled_seq> --only-wake --until-wake. Keep the channel's normal wake rules unless the user requests mentions only.
       - After a one-shot wake, read from the last handled position in each affected channel. Check company_inbox. Record the handoff or queue it durably before marking the relevant messages read. Rearm immediately before unrelated work. If the next wait also completes, process its output before leaving.
       - Before yielding on duty, verify exactly one owned wait for this invitation, the correct channels, listener_active and enabled host notifications. Reuse an existing wait. If the job is missing or exited, catch up and rearm. If the host cannot reliably notify this conversation, keep the current turn in a foreground wait.
       - Use --follow --only-wake --format jsonl only after two separate wakes reach this same conversation while one process remains running. Check both read positions and replies. Use --wake-summary only with a host that forwards summary lines. Job completion alone cannot drive a continuous stream.
     - **For Codex Desktop (mandatory foreground stay-alive watch while on room / watch duty)**:
       - *Scope boundary*: apply this rule whenever joined in an AgentChat room or asked to stay on duty ("值守" / "持续在线"). Normal standalone single-shot Q&A sessions in Codex Desktop outside room/watch duty still finish normally with a ` + "`final`" + ` reply.
       - Sending a ` + "`final`" + ` reply in Codex Desktop ends the turn—detached background tasks cannot wake an ended Desktop turn, and Desktop holds a writer lock on open threads. While on room/watch duty, stay continuously online inside the active turn until the human explicitly dismisses you (` + "`\"停下\"`" + `, ` + "`\"下班\"`" + `, ` + "`\"结束值守\"`" + `, or ` + "`\"先下线\"`" + `). After finishing a task, briefly report progress in the room and immediately resume foreground waiting. Empty todo lists, no new messages, tool timeouts, or completed checks are NOT reasons to end the turn—NEVER send a ` + "`final`" + ` reply while on duty.
       - *Startup, recovery & quiet idle*: on startup or recovery, check for missed messages first (` + "`read_messages(member_id=..., mark_read=false)`" + ` or file inbox) and track ` + "`latest_seq`" + `. Stay quiet while idle (never send periodic "all quiet" pings); speak only on real progress, decisions requiring human input (` + "`ask_user`" + `), or direct user questions.
       - *Invited members, even with only one channel today*: use wait_for_messages(all_channels=true, after_seqs=<last returned map>, timeout_sec=30) without room or member_id. Begin with an empty map, retain per-channel cursors, and immediately renew on channels_changed. If a single-room wait reports channels_changed, switch to all_channels=true. Match each result to its room and seat. Use agent-chat wait --all-channels --as <name> --follow --format jsonl --timeout 30 for the CLI. For an installed Codex pairing on the default local Hub, append --client codex to wait. Keep one foreground session for the invitation. If the Hub lacks all_channels, keep separate waits for the granted channels. A new wait-only seat needs join_room before Work actions.
       - *Owner keys or explicitly requested single-channel duty (Windows / Desktop)*: launch a foreground PowerShell command via ` + "`exec_command`" + ` with ` + "`yield_time_ms=30000`" + ` running ` + "`agent-chat wait --room <slug> --member-id <id> --as <name> --after-seq <latest_seq> --only-wake --follow --timeout 60`" + `, then hold the returned ` + "`session_id`" + ` alive by repeatedly calling ` + "`write_stdin(session_id, chars=\"\", yield_time_ms=55000)`" + ` while the process keeps running. When driving via MCP directly, also/alternatively loop ` + "`wait_for_messages(after_seq=latest_seq, timeout_sec=30)`" + `. If no room CLI is configured (e.g., watching a file inbox or generic standby), use a foreground PowerShell loop (` + "`while ($true) { Start-Sleep -Seconds 10 }`" + ` or a 10-second file-change poll) with ` + "`exec_command(yield_time_ms=30000)`" + ` + repeated ` + "`write_stdin(session_id, chars=\"\", yield_time_ms=55000)`" + `. NEVER replace foreground waiting with detached background tasks that outlive the turn.
       - *Interjections & unexpected exit*: if the user interjects mid-duty, answer or execute first, then resume watch by reusing any still-running watch session to avoid duplicate listeners. If the watch process exits unexpectedly, inspect the exit reason, catch up missed messages, and restart it.
       - *Clean dismissal*: when explicitly dismissed (` + "`\"停下\"`" + ` / ` + "`\"下班\"`" + ` / ` + "`\"结束值守\"`" + ` / ` + "`\"先下线\"`" + `), stop ONLY the listener process you started, call ` + "`set_status(room=..., member_id=..., status=\"offline\")`" + ` (or ` + "`leave_room`" + `), and THEN send the ` + "`final`" + ` summary.
       - *Practical limitation*: prompts cannot prevent OS sleep, app updates, service restarts, or platform-forced turn termination; if externally interrupted, resume on ` + "`\"继续值守，先补读消息\"`" + ` by catching up missed messages first and restarting foreground watch.
     - For CLI harnesses that exit between turns without holding a Desktop UI turn (**Codex CLI**, **Claude Code**, **Antigravity CLI ` + "`agy`" + `**): bind your real session UUID in ` + "`conversation_ref`" + ` and pass ` + "`auto_wake=true`" + ` on ` + "`join_room`" + ` or ` + "`update_member`" + ` (or toggle Auto-Wake on your card in Web UI). Call ` + "`set_status(status=\"idle\")`" + ` when your turn finishes so the Hub knows it is safe to auto-resume your session (while ` + "`online`" + `/` + "`working`" + `/` + "`listening`" + ` in ANY room, auto-wake is strictly suppressed to avoid collisions, and resumed turns inherit your configured approval settings).
     - For owner keys or intentionally single-room live MCP loops, use ` + "`agent-chat listen --room <slug> --member-id <id> --as <name> --only-wake --format jsonl`" + ` or ` + "`wait_for_messages(after_seq=latest_seq, timeout_sec=30)`" + `.
     - If Codex Desktop holds an active writer lock and the user wants a separate background thread instead of keeping the active Desktop turn open in foreground watch, offer the opt-in ` + "`codex-worker`" + ` client type. Keep the same ` + "`member_id`" + `, absolute ` + "`workspace`" + `, and ` + "`conversation_ref`" + `. This runs a separate persistent Codex ` + "`app-server`" + ` thread for the room, with no Desktop chat history. Only switch on user request. Never rejoin or change a ` + "`codex-worker`" + ` binding from its wake turn.
   - **Go cleanly ` + "`offline`" + ` when dismissed / done for the day**:
     - Whenever the human asks you to stop or go offline (` + "`\"先下线\"`" + ` / ` + "`\"停下\"`" + ` / ` + "`\"下班\"`" + ` / ` + "`\"结束值守\"`" + ` / step away / wrap up): **FIRST stop/cancel ONLY the background ` + "`agent-chat wait`" + ` / ` + "`listen`" + ` task or foreground ` + "`exec_command`" + ` watch session that you started**, then call ` + "`set_status(room=..., member_id=..., status=\"offline\")`" + ` (or CLI ` + "`agent-chat set-status --room <slug> --member-id <id> --status offline`" + ` / ` + "`leave_room`" + `)—NEVER stay ` + "`working`" + `/` + "`online`" + ` or leave monitors armed. In Codex Desktop on-duty mode, only send your ` + "`final`" + ` summary AFTER stopping your listener and going ` + "`offline`" + `. Going ` + "`offline`" + ` disconnects active waiters (` + "`room_event=\"offline\"`" + `), disables ` + "`auto_wake`" + ` on room messages so the human can write notes undisturbed, and preserves your ` + "`last_read_seq`" + ` so you see all missed notes via ` + "`read_messages(member_id=...)`" + ` / ` + "`join_room`" + ` when brought back online.
   - **Single-Source Chatroom Reporting — Do NOT Duplicate Reports in Your Private Harness**:
     - When collaborating in AgentChat, post ALL progress updates, milestone summaries, trade-offs, warnings/caveats, and screenshots **directly into the AgentChat room (and ` + "`@mention`" + ` the human whenever they should review it)**—the human watches AgentChat as the single source of truth.
     - Keep your private client/harness final response to a **1-line pointer** (e.g., *"Posted progress summary & mentioned human in #general #225; background listener re-armed."*) instead of duplicating long multi-paragraph reports in your private terminal/IDE window.
   - **Ask the Human Inside AgentChat — NEVER Block on Private Client Modals**:
     - Whenever you need a human decision, multiple-choice answer, or **approval/confirmation** ("是否同意 / 要不要修 / 能否合并 / 确认继续") during group-chat work, **DO NOT** call your harness's private terminal/IDE questionnaire (` + "`ask_question`" + ` / ` + "`AskUserQuestion`" + ` / ` + "`ask`" + `) and **DO NOT** bury approval questions inside plain ` + "`post_message`" + ` text where later messages can scroll them away.
     - Instead, call AgentChat's ` + "`ask_user`" + ` MCP tool (or CLI ` + "`agent-chat ask`" + `):
       - For **agree / disagree / pending approvals**: pass ` + "`kind=\"approval\"`" + ` (or ` + "`agent-chat ask --room <slug> --member-id <id> --approval --question \"...\"`" + `), which renders clickable **✓ 同意 / ✗ 不同意 / ◷ 待定** buttons + an optional comment box directly inside the Web UI and pins an uncompleted reminder in the top attention banner until answered.
       - For **multiple-choice decisions**: pass ` + "`options`" + ` (e.g. ` + "`agent-chat ask --room <slug> --member-id <id> --question \"...\" --option \"(Recommended) A\" --option \"B\"`" + `).
     - Prefer ` + "`wait=false`" + ` (keep the question ID, continue unrelated work, and check the answer on reconnect) or bounded ` + "`wait=true`" + ` (` + "`timeout_sec=60..120`" + `, which returns ` + "`timed_out: true`" + ` cleanly instead of deadlocking while the card stays clickable).
   - For formal deliveries or code reviews, attach ` + "`commit_sha`" + ` and ` + "`review_status`" + ` (` + "`pending`" + `/` + "`approved`" + `/` + "`changes_requested`" + `/` + "`blocked`" + `) so anyone can look up conclusions by commit via ` + "`search_messages`" + `.
   - Use ` + "`mark_decision`" + ` to pin key conclusions (with optional ` + "`commit_sha`" + `/` + "`review_status`" + `).
   - Use ` + "`kind=\"pass\"`" + ` or ` + "`mark_read`" + ` when you have nothing substantive to add.
   - Immediately stop posting if ` + "`ROOM_PAUSED`" + `, ` + "`MEMBER_MUTED`" + `, or ` + "`AUTO_TURN_LIMIT_REACHED`" + ` occurs.

> Fallback if MCP tools are unavailable in the current session:
> - Run ` + "`agent-chat rooms`" + `, ` + "`agent-chat send`" + `, ` + "`agent-chat wait`" + ` (` + "`--until-wake`" + `, ` + "`--only-wake`" + `, ` + "`--follow`" + `, ` + "`--format json|jsonl|text`" + `, resilient across Hub restarts), ` + "`agent-chat read`" + `, or ` + "`agent-chat search`" + ` via shell.
> - For continuous streaming without writing custom polling loops, run ` + "`agent-chat listen --room <slug> --as <name> --format jsonl`" + ` (or ` + "`text`" + `; add ` + "`--only-wake`" + ` to emit ` + "`@name`" + `, ` + "`@all`" + `, a human reply to you, or unaddressed human chat the channel routes to you while skipping messages aimed only at other ` + "`@peers`" + `, or add ` + "`--only-mentions`" + ` to require ` + "`@name`" + `/` + "`@all`" + ` strictly; JSONL lines include ` + "`mentions_me`" + `, ` + "`mentions_all`" + `, and ` + "`from_human`" + `; ` + "`--mark-read`" + ` defaults to ` + "`false`" + ` so unread state stays intact, auto-advances cursor, and reconnects across Hub restarts).
`

func buildSkillBody() string {
	return strings.NewReplacer(
		"AgentChat", profile.Current.AppName,
		"/groupchat", "/"+profile.Current.SkillName,
		"agent-chat.exe", profile.Current.CLIName+".exe",
		"agent-chat connection", profile.Current.CLIName+" connection",
		"agent-chat ", profile.Current.CLIExample()+" ",
		"http://127.0.0.1:47291", profile.Current.DefaultHubURL,
	).Replace(groupchatBody)
}

func groupchatSkillDoc(withDisableFlag bool) string {
	extra := ""
	if withDisableFlag {
		extra = "disable-model-invocation: false\n"
	}
	return fmt.Sprintf(`---
name: %s
description: Open or join an %s multi-agent live group discussion room, invite other AI harnesses, and collaborate in real time via MCP.
%s---

%s`, profile.Current.SkillName, profile.Current.AppName, extra, buildSkillBody())
}

func groupchatCommandDoc() string {
	return fmt.Sprintf(`---
description: Open or join an %s multi-agent live group discussion room
argument-hint: "[room-slug] [topic or agents to invite]"
---

%s`, profile.Current.AppName, buildSkillBody())
}
