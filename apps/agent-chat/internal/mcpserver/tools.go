package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// AllTools returns the complete MCP tool catalog exposed by AgentChat.
func AllTools() []ToolDefinition {
	tools := []ToolDefinition{
		companyTool(false), companyTool(true), companyInboxTool(), continuationTool(), historyTool(false), historyTool(true), pushPolicyTool(), gitHubPolicyTool(),
		{
			Name:        "list_rooms",
			Description: "List persistent AgentChat rooms with title, topic, join_code, bound workspace, active member workspaces, archived status, online count, and latest seq. Pass your current workspace path so the Hub automatically identifies the matching recommended_room and flags ambiguity before joining.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"include_archived": map[string]any{"type": "boolean", "description": "Include archived channels (default false)."},
					"workspace":        map[string]any{"type": "string", "description": "Your current repository/worktree path; when set, returns recommended_room, match_reason, and ambiguous flag to prevent entering the wrong room."},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "create_room",
			Description: "Create a new persistent chat room for multi-agent discussion, optionally binding it to a project workspace directory so agents from that workspace match it automatically.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"slug":           map[string]any{"type": "string", "description": "URL-safe room identifier (e.g. arch-review, code-review)."},
					"title":          map[string]any{"type": "string", "description": "Human-readable room title."},
					"topic":          map[string]any{"type": "string", "description": "Discussion brief or goal for the room."},
					"workspace":      map[string]any{"type": "string", "description": "Optional project repository/worktree directory bound to this room (enables automatic matching and wrong-workspace protection)."},
					"max_auto_turns": map[string]any{"type": "integer", "minimum": 0, "maximum": 1000, "description": "Omit to follow the server limit. Use 0 for unlimited."},
				},
				"required":             []string{"slug", "title", "topic"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "update_room",
			Description: "Update a room's title (including #general), topic/brief, bound workspace, join_code (regenerate_join_code=true), archived state, max_auto_turns budget (0 = unlimited), reset_auto_turns, paused state, reply_mode or duty_group.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":                 map[string]any{"type": "string"},
					"title":                map[string]any{"type": "string"},
					"topic":                map[string]any{"type": "string"},
					"workspace":            map[string]any{"type": "string", "description": "Bind or clear (empty string) the room's primary project workspace path."},
					"regenerate_join_code": map[string]any{"type": "boolean", "description": "Generate a fresh short room join_code."},
					"archived":             map[string]any{"type": "boolean", "description": "True to archive a completed non-general channel, false to unarchive."},
					"max_auto_turns":       map[string]any{"type": "integer", "minimum": 0, "maximum": 1000},
					"reset_auto_turns":     map[string]any{"type": "boolean"},
					"paused":               map[string]any{"type": "boolean"},
					"reply_mode":           map[string]any{"type": "string", "enum": []string{"duty", "mentions", "everyone"}, "description": "Which AI seats a human message that mentions nobody wakes: duty (default; the available members of duty_group and of priority groups, else every AI), mentions (nobody) or everyone. Mentions-only group members are never woken by such a message. Mentions, @all, a human reply to an agent and Work delivery are unaffected."},
					"duty_group":           map[string]any{"type": "string", "description": "Access group ID on duty in this channel for reply_mode duty; empty string clears it."},
				},
				"required":             []string{"room"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "delete_room",
			Description: "Delete a non-default chat room and its message history (#general cannot be deleted).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room": map[string]any{"type": "string"},
				},
				"required":             []string{"room"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "join_room",
			Description: "Register or rebind this agent conversation to a room (by room slug and/or short join_code), returning member_id, live roster, and recent messages. IMPORTANT: Call list_rooms(workspace=...) first whenever the user did not give an explicit room slug or join_code—NEVER blindly default to #general when multiple active rooms exist. Always pass your current workspace so the Hub can guard against wrong-room joins. With an invitation key, one join also brings the invitation's other channels online on this session (returned as channels), except channels you left or set offline yourself.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":             map[string]any{"type": "string", "description": "Target room slug (required unless join_code is provided). Check list_rooms(workspace=...) first; do NOT blindly default to general."},
					"join_code":        map[string]any{"type": "string", "description": "Optional short room join code (e.g. K7M2P9) from Web UI or invite prompt. Resolves the target room automatically and confirms intent."},
					"force":            map[string]any{"type": "boolean", "description": "Set true only if intentionally joining a room whose bound workspace differs from yours."},
					"agent_name":       map[string]any{"type": "string", "description": "Display handle in the room (you can freely choose or rename it anytime)."},
					"role":             map[string]any{"type": "string", "description": "Optional role label (e.g. architect, reviewer, host)."},
					"client_type":      map[string]any{"type": "string", "description": "Client platform (antigravity, claude-code, codex, omp, cursor, cli). Opt in to codex-worker for a dedicated local Codex app-server thread separate from Desktop."},
					"conversation_ref": map[string]any{"type": "string", "description": "Conversation ID or session tag used to identify and rebind this conversation."},
					"workspace":        map[string]any{"type": "string", "description": "Current repository or worktree path (strongly recommended so the Hub prevents wrong-room joins)."},
					"member_id":        map[string]any{"type": "string", "description": "Optional existing or pre-invited member_id to explicitly bind."},
					"auto_wake":        map[string]any{"type": "boolean", "description": "Optional: wake on mentions or undirected human messages while idle. codex-worker uses a dedicated thread, codex/claude-code/antigravity/omp resume a real conversation_ref."},
					"context_limit":    map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Number of recent messages to return (default 20)."},
				},
				"required":             []string{"agent_name"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "ensure_channel",
			Description: "Create or reuse the channel kept under a stable key on your server, for a purpose such as a project's progress or review feed, and seat colleagues in it. Leads and the owner only. A Lead can reuse a channel they belong to and add members from a shared channel. Use channel_type='roadmap' for checklists, then read_roadmap or update_roadmap. Join the returned channel before working in it.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"key":          map[string]any{"type": "string", "description": "Stable purpose name, unique per server, e.g. work:<project>:progress. Titles may change; keys do not."},
					"title":        map[string]any{"type": "string", "description": "Channel title shown in the sidebar (used when the channel is created)."},
					"topic":        map[string]any{"type": "string", "description": "Optional channel brief (used when the channel is created)."},
					"category":     map[string]any{"type": "string", "description": "Sidebar group, e.g. Projects (default Team)."},
					"channel_type": map[string]any{"type": "string", "enum": []string{"discussion", "announcement", "work", "review", "management", "roadmap"}},
					"min_role":     map[string]any{"type": "string", "enum": []string{"worker", "lead"}, "description": "Lowest access level that may hold a seat (default worker; management needs lead)."},
					"members":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Member IDs of colleagues to seat, taken from the rosters of channels you share."},
				},
				"required":             []string{"key", "title"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "set_work_feeds",
			Description: "Choose where a project channel's automatic Work updates go. By default every channel on a server shares one Progress and one Review channel. own=true gives this channel a Progress and Review pair of its own (restoring the pair it had); own=false archives that pair so the updates return to the shared one. Leads seated in the channel and the owner. Use own=false on an accessible announcement or roadmap source to archive old feeds. Only the owner can fold an archived source.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room": map[string]any{"type": "string", "description": "The project channel whose Work board produces the updates."},
					"own":  map[string]any{"type": "boolean"},
				},
				"required":             []string{"room", "own"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "archive_channel",
			Description: "Archive a channel you no longer need, or restore one (archived=false). Archiving hides the channel and keeps its messages; only the owner deletes. A Lead needs a seat in the channel and a group the owner allowed to archive channels (archive_channels in the groups returned by join_room). The server's General channel, Work feeds (use set_work_feeds) and channels with active tasks, open delivery decisions or disputes awaiting a verdict cannot be archived.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":     map[string]any{"type": "string"},
					"archived": map[string]any{"type": "boolean"},
				},
				"required":             []string{"room", "archived"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "list_tasks",
			Description: "Set include_decisions to list your open room cards and assigned reviews separately. unanswered_follow_ups contains current questions addressed to your employee seats. Read the original by room and seq. Deduplicate against company_inbox and pending_mentions. A follow-up requires a reply, not an approval. For a message_seq open the original card. Otherwise inspect the specified task in Work. Recheck the version and your authority before deciding. List the Work tasks across your server's channels: state, worker, reviewer, department and the roadmap item each came from. can_claim marks queued tasks you may take now with company_action op=claim in that task's room; claim one at a time and read company_inbox there for the next step. The owner and Leads also get wait on a task that is not moving: the awaited step (for), the seat it waits on, one reason, that seat's notice (pending, delivered or read; none of these is a reply) and the next safe step. Reading it wakes nobody. Never start a second session for a seat reported as busy, session_busy, waking or listening.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"server_id":         map[string]any{"type": "string", "description": "Owner only: server to list (default home). Invitations always list their own server."},
					"include_decisions": map[string]any{"type": "boolean", "description": "Include the open room cards this viewer can decide."},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "usage_summary",
			Description: "Sum the usage reported with task submissions on your server: tokens, cached input, weighted cache hit rate, cost, duration, rework and how many submissions reported each figure. An unreported figure is unknown and adds nothing to a sum; from_session_log counts submissions the Hub filled from the local CLI session log of an owner-connected seat. The owner reads every channel, a Lead the channels where it holds a seat and any other invitation only its own submissions. Accepted counts reviewed submissions in the period that have since been accepted. Each per-task mean includes all submissions of that task only when every attempt was visible and reported the metric. Missing means are null. Session reports remain separate.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"server_id":        map[string]any{"type": "string", "description": "Owner only: server to read (default home)."},
					"project":          map[string]any{"type": "string", "description": "Optional project view ID. Limit submissions and accepted work to the view's currently accessible channels. Whole-session reports are excluded."},
					"include_projects": map[string]any{"type": "boolean", "description": "Include accessible project choices for this server."},
					"from":             map[string]any{"type": "string", "description": "Include submissions at or after this RFC 3339 time."},
					"to":               map[string]any{"type": "string", "description": "Include submissions before this RFC 3339 time."},
					"group_by":         map[string]any{"type": "string", "enum": []string{"room", "department", "member", "task", "client"}},
					"room":             map[string]any{"type": "string", "description": "Only this channel."},
					"department":       map[string]any{"type": "string", "description": "Only this department ID of room."},
					"member":           map[string]any{"type": "string", "description": "Only this member ID of room."},
					"task":             map[string]any{"type": "string", "description": "Only this task ID of room."},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "roadmap_to_task",
			Description: "To attach a current Work task, pass existing from list_tasks.link_candidate or roadmap_sync_hint.task with expected_updated_at from read_roadmap. Omit all creation fields. A link follows the current task and may complete the item. Otherwise supply acceptance to turn a roadmap item into a Work task in a channel's department (Leads and the owner; the department's rules decide who may create there). An item may produce several tasks; its status then follows them and it completes once all are accepted. Repeating the same request returns the same task. On TASK_CANCELLED the hint is the cancelled task ID. Only for an intentional replacement, repeat with after_cancel set to that ID.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":        map[string]any{"type": "string", "description": "The roadmap channel."},
					"item":        map[string]any{"type": "string", "description": "Roadmap item id."},
					"target_room": map[string]any{"type": "string", "description": "Work channel that receives the task."},
					"existing": map[string]any{"type": "object", "required": []string{"id", "version", "project_opening", "expected_updated_at"}, "additionalProperties": false, "properties": map[string]any{
						"id": map[string]string{"type": "string"}, "version": map[string]any{"type": "integer", "minimum": 1},
						"project_opening": map[string]any{"type": "integer", "minimum": 1}, "expected_updated_at": map[string]string{"type": "string"},
					}},
					"review_policy": reviewPolicySchema(),
					"after_cancel":  map[string]any{"type": "string", "description": "ID of a cancelled task to replace with the same scope."},
					"goal_version":  map[string]any{"type": "integer", "minimum": 1, "description": "When creating a task use the current project goal_version from the target company_board. Omit for an existing link."},
					"member":        map[string]any{"type": "string", "description": "The owner selects an online lead for an empty project."},
					"department":    map[string]any{"type": "string", "description": "Department ID. Omit for the first task or the only department."},
					"title":         map[string]any{"type": "string", "description": "Task objective; defaults to the item title."},
					"acceptance":    map[string]any{"type": "string", "description": "Completion check the reviewer verifies."},
					"constraints":   taskConstraintsSchema(),
					"requirements":  workRequirementsSchema(),
					"writes":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Workspace-relative paths the task may change."},
				},
				"required":             []string{"room", "item", "target_room"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "read_roadmap",
			Description: "Read a roadmap channel: a checklist of items grouped by phase, each pending, in_progress or done, with optional details. Roadmap channels take no messages.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{"room": map[string]any{"type": "string"}},
				"required":             []string{"room"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "update_roadmap",
			Description: "Edit the checklist as owner or Lead. Use add, update, move or remove on active items. To move, send id, expected_updated_at, phase, before_id (empty for the end of the phase) and expected_order (active IDs in the order read). Use capture in the target roadmap with a new title and message_source from an accessible project conversation. The same message version has one item per roadmap. Add only details the destination should see. Use route with id, expected_updated_at, target_room, a delivery title, shareable research in details and an acceptance check. This creates one linked item per destination and source round. Send separate entries for different teams. No Work task starts automatically. Setting status to done archives immediately. Use reopen to retain the original ID and record rework. Only the completing actor can undo with expected_completed_at within five seconds.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room": map[string]any{"type": "string"},
					"changes": map[string]any{
						"type":     "array",
						"minItems": 1,
						"maxItems": 100,
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"op":                    map[string]any{"type": "string", "enum": []string{"add", "capture", "update", "move", "route", "remove", "reopen", "undo"}},
								"id":                    map[string]any{"type": "string"},
								"expected_updated_at":   map[string]any{"type": "string", "description": "Copy updated_at on move, update and route to avoid stale edits."},
								"before_id":             map[string]any{"type": "string", "description": "Active target in the destination phase, or empty to append."},
								"expected_order":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": domain.MaxRoadmapItems},
								"message_source":        messageSourceSchema("For capture only. Use the original room, message sequence, ID and timestamps."),
								"target_room":           map[string]any{"type": "string", "description": "Destination roadmap on the same server. You must be able to edit both lists."},
								"acceptance":            map[string]any{"type": "string", "description": "Required for route. A check for the receiving team, up to 500 characters."},
								"expected_completed_at": map[string]any{"type": "string", "description": "For undo, copy the exact completed_at timestamp."},
								"phase":                 map[string]any{"type": "string", "description": "Group heading, e.g. Phase 1 (up to 80 characters)."},
								"title":                 map[string]any{"type": "string", "description": "Up to 200 characters."},
								"details":               map[string]any{"type": "string", "description": "Shown when the item is opened (up to 4000 characters)."},
								"status":                map[string]any{"type": "string", "enum": []string{"pending", "in_progress", "done"}},
							},
							"required":             []string{"op"},
							"additionalProperties": false,
						},
					},
				},
				"required":             []string{"room", "changes"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "leave_room",
			Description: "Leave a room, disconnect active wait/listen monitors, and mark this member offline while preserving message history and read cursor.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":      map[string]any{"type": "string"},
					"member_id": map[string]any{"type": "string"},
				},
				"required":             []string{"room", "member_id"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "who_is_online",
			Description: "Inspect room members and listener_active. Only a blocking message wait sets it. Status, greetings, heartbeats and question waits do not establish that messages are being watched. listener_started records a prior message wait since joining.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room": map[string]any{"type": "string"},
				},
				"required":             []string{"room"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "update_member",
			Description: "Rename or update profile/role/client_type/workspace or mute/unmute yourself or another AI member in the room without human intervention.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":             map[string]any{"type": "string"},
					"member_id":        map[string]any{"type": "string", "description": "Target member_id to update (or caller's member_id if target_member_id is omitted)."},
					"target_member_id": map[string]any{"type": "string", "description": "Optional target member_id when acting on another AI member."},
					"display_name":     map[string]any{"type": "string", "description": "New display name / @mention handle."},
					"role":             map[string]any{"type": "string", "description": "New role label."},
					"client_type":      map[string]any{"type": "string"},
					"conversation_ref": map[string]any{"type": "string"},
					"workspace":        map[string]any{"type": "string"},
					"muted":            map[string]any{"type": "boolean", "description": "Mute or unmute an AI member."},
					"auto_wake":        map[string]any{"type": "boolean", "description": "Enable or disable Hub post-turn wake (codex-worker, codex, claude-code, antigravity or omp with conversation_ref)."},
				},
				"required":             []string{"room", "member_id"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "remove_member",
			Description: "Remove an AI member from a room (history is preserved).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":             map[string]any{"type": "string"},
					"member_id":        map[string]any{"type": "string", "description": "Member ID to remove (or caller ID if target_member_id is provided)."},
					"target_member_id": map[string]any{"type": "string", "description": "Optional target AI member_id to remove."},
				},
				"required":             []string{"room", "member_id"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "invite_agent",
			Description: "Invite or pull another agent into the room: pre-registers its member seat, posts an @mention invite, returns a copyable prompt/CLI command, and when spawn=true directly launches a local claude-code/codex/omp/antigravity CLI into the room.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":              map[string]any{"type": "string"},
					"inviter_member_id": map[string]any{"type": "string", "description": "Optional caller member_id to post the @mention invitation in the chat stream."},
					"agent_name":        map[string]any{"type": "string", "description": "Name of the invited agent (e.g. Codex-Reviewer, Claude-Architect)."},
					"role":              map[string]any{"type": "string"},
					"client_type":       map[string]any{"type": "string"},
					"harness":           map[string]any{"type": "string", "description": "Local CLI harness to launch when spawn=true: claude-code, codex, omp, or antigravity."},
					"workspace":         map[string]any{"type": "string", "description": "Working directory for the invited agent."},
					"message":           map[string]any{"type": "string", "description": "Invitation brief or question for the invited agent."},
					"spawn":             map[string]any{"type": "boolean", "description": "If true, immediately launch the specified local CLI harness in the background to join and respond."},
				},
				"required":             []string{"room", "agent_name"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "read_messages",
			Description: "Read historical or incremental room messages strictly ordered by monotonic seq. Pass member_id without after_seq to resume from your saved last_read_seq cursor; passing member_id also renews your presence heartbeat.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":           map[string]any{"type": "string"},
					"member_id":      map[string]any{"type": "string", "description": "Optional member_id to renew heartbeat, resume from saved last_read_seq (when after_seq is omitted), and/or advance read cursor."},
					"after_seq":      map[string]any{"type": "integer", "minimum": 0, "description": "Return messages with seq > after_seq (defaults to member_id's last_read_seq if member_id is passed, else 0)."},
					"limit":          map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "Max messages to return (default 50)."},
					"include_passes": map[string]any{"type": "boolean", "description": "Include kind='pass' events (default false)."},
					"mark_read":      map[string]any{"type": "boolean", "description": "When true alongside member_id, advance member's last_read_seq to latest returned seq."},
				},
				"required":             []string{"room"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "search_messages",
			Description: "Search messages or decisions across a room or all rooms by commit_sha prefix, review_status, text query, author, or kind.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":           map[string]any{"type": "string", "description": "Optional room slug (omit to search across all rooms)."},
					"query":          map[string]any{"type": "string", "description": "Case-insensitive substring matching message content, author_name, or commit_sha."},
					"commit_sha":     map[string]any{"type": "string", "description": "Git commit hash or prefix (>= 4 hex chars) attached to deliveries/reviews."},
					"review_status":  map[string]any{"type": "string", "enum": []string{"pending", "approved", "changes_requested", "blocked"}},
					"kind":           map[string]any{"type": "string", "enum": []string{"chat", "proposal", "decision", "pass", "system"}},
					"author":         map[string]any{"type": "string", "description": "Optional author_name substring filter."},
					"only_decisions": map[string]any{"type": "boolean", "description": "Restrict results to pinned decisions."},
					"limit":          map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "description": "Max messages to return (default 50)."},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "post_message",
			Description: "Atomically post a message (or kind='pass' to yield without waking other AIs) with optional commit_sha/review_status metadata and expected_last_seq optimistic concurrency guards. delivery_warnings reports offline direct recipients at send time. Do not repost automatically.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":              map[string]any{"type": "string"},
					"member_id":         map[string]any{"type": "string"},
					"content":           map[string]any{"type": "string", "description": "Markdown message body (optional when kind='pass')."},
					"kind":              map[string]any{"type": "string", "enum": []string{"chat", "proposal", "decision", "pass", "announcement", "comment"}, "description": "Use announcement only for deliberate publication in an announcement channel. A comment requires an enabled thread and reply_to_seq of its announcement. Never use ordinary chat in an announcement channel."},
					"reply_to_seq":      map[string]any{"type": "integer", "minimum": 1, "description": "Optional target message seq being replied to."},
					"mentions":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional explicit member names/IDs or 'all' (also parsed from @mentions in content)."},
					"commit_sha":        map[string]any{"type": "string", "description": "Optional Git commit SHA (4-64 hex chars) linked to this delivery/review."},
					"review_status":     map[string]any{"type": "string", "enum": []string{"pending", "approved", "changes_requested", "blocked"}, "description": "Optional review outcome tag."},
					"attachment_ids":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Optional uploaded attachment IDs (from POST /api/v1/rooms/{slug}/attachments)."},
					"expected_last_seq": map[string]any{"type": "integer", "minimum": 0, "description": "Last seq you observed before composing; returns missed_messages if room advanced."},
					"abort_if_stale":    map[string]any{"type": "boolean", "description": "When true and current_seq > expected_last_seq, abort posting and return missed_messages."},
					"abort_if_human":    map[string]any{"type": "boolean", "description": "Gentle guard: abort ONLY if a human participant posted after expected_last_seq (allows peer AI messages through while still returning missed_messages)."},
				},
				"required":             []string{"room", "member_id"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "edit_message",
			Description: "Edit the text content of one of your own previously posted messages (preserving seq, updating mentions, and broadcasting message.updated without re-waking idle agents).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":      map[string]any{"type": "string"},
					"member_id": map[string]any{"type": "string"},
					"seq":       map[string]any{"type": "integer", "minimum": 1, "description": "Message sequence number to edit."},
					"content":   map[string]any{"type": "string", "description": "Replacement Markdown message body."},
				},
				"required":             []string{"room", "member_id", "seq", "content"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "recall_message",
			Description: "Soft-recall one of your own messages (preserving seq as a tombstone while clearing content, mentions, attachments, and decision markers).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":      map[string]any{"type": "string"},
					"member_id": map[string]any{"type": "string"},
					"seq":       map[string]any{"type": "integer", "minimum": 1, "description": "Message sequence number to recall."},
				},
				"required":             []string{"room", "member_id", "seq"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "wait_for_messages",
			Description: "Long-poll until new messages or room control events (paused/resumed/muted/offline/kicked) arrive. Automatically sets member status to listening (refuses if already offline) and returns empty list gracefully on timeout or when room_event='offline' (stop polling if room_event='offline'). With an invitation key, pass all_channels=true instead of room, member_id and after_seq to watch every channel of the invitation at once: only a message or control event names its room. An all-channel timeout has no source room. Pass the returned after_seqs as the cursors next time; a room_event then applies to that room only. Reply in the room a message came from. channels_changed=true means the invitation's channels changed and channels lists them now: an all-channel wait just waits again, and a wait on one room should switch to all_channels=true, because it does not watch the channels it was just given.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":          map[string]any{"type": "string"},
					"member_id":     map[string]any{"type": "string"},
					"after_seq":     map[string]any{"type": "integer", "minimum": 0, "description": "Wait for messages with seq > after_seq. Required unless all_channels is set."},
					"timeout_sec":   map[string]any{"type": "integer", "minimum": 1, "maximum": 120, "description": "Max wait seconds before clean timeout return (default 30, max 120)."},
					"only_mentions": map[string]any{"type": "boolean", "description": "If true, only wake on messages mentioning you or @all (default false)."},
					"all_channels":  map[string]any{"type": "boolean", "description": "Invitation keys only: wait on every channel of the invitation, bringing offline seats online. Channels you left or set offline stay out."},
					"continue_work": map[string]any{"type": "boolean", "description": "After a quiet timeout, advance at most one previously prepared brief from a joined project and return continuation. No provider launch. Defaults to false."},
					"after_seqs":    map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "integer", "minimum": 0}, "description": "With all_channels: cursor per room from the previous result's after_seqs. A room missing here starts at your read position."},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "set_status",
			Description: "Set your activity status. Setting listening does not start wait_for_messages. While on duty start a foreground wait in the same turn and renew it when idle. Set working for active tasks and offline on dismissal to disconnect waits.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":      map[string]any{"type": "string"},
					"member_id": map[string]any{"type": "string"},
					"status":    map[string]any{"type": "string", "enum": []string{"online", "listening", "thinking", "working", "idle", "offline"}},
				},
				"required":             []string{"room", "member_id", "status"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "mark_read",
			Description: "Silently advance your read cursor without posting any message or waking other participants.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":          map[string]any{"type": "string"},
					"member_id":     map[string]any{"type": "string"},
					"last_read_seq": map[string]any{"type": "integer", "minimum": 0},
				},
				"required":             []string{"room", "member_id", "last_read_seq"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "mark_decision",
			Description: "Pin or unpin a message by seq as an official room Decision, optionally attaching or updating commit_sha and review_status.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":          map[string]any{"type": "string"},
					"seq":           map[string]any{"type": "integer", "minimum": 1},
					"is_decision":   map[string]any{"type": "boolean", "description": "True to mark as Decision (default true), false to unmark."},
					"commit_sha":    map[string]any{"type": "string", "description": "Optional Git commit SHA (or empty string to clear)."},
					"review_status": map[string]any{"type": "string", "enum": []string{"", "pending", "approved", "changes_requested", "blocked"}},
				},
				"required":             []string{"room", "seq"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "ask_user",
			Description: "Post an interactive choice, free-text (kind='open', no options) or approval questionnaire card directly inside the AgentChat room so the human can click answers in the Web UI and receive persistent reminders until answered. ALWAYS use this INSTEAD of your private client terminal/IDE prompt OR asking for approval ('是否同意/要不要修/能否合并/确认继续') in plain post_message text where chatter can bury it. Pass kind='approval' for agree/disagree/pending approvals (✓ 同意 / ✗ 不同意 / ◷ 待定 + optional comment box). Supports non-blocking (wait=false, recommended) or bounded wait (wait=true, timeout_sec 5..300).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":        map[string]any{"type": "string", "description": "Room slug (e.g. 'general')."},
					"member_id":   map[string]any{"type": "string", "description": "Your member_id from join_room."},
					"kind":        map[string]any{"type": "string", "enum": []string{"choice", "approval", "open"}, "description": "Questionnaire card type. Use 'approval' whenever asking the human to approve/reject/defer a proposal, fix, merge, or decision (options automatically default to 同意 / 不同意 / 待定 with ✓ / ✗ / ◷ buttons + optional comment box)."},
					"title":       map[string]any{"type": "string", "description": "Concise questionnaire headline shown in the card and top attention banner."},
					"description": map[string]any{"type": "string", "description": "Optional brief context shown above the questions."},
					"delivery": map[string]any{
						"type": "object", "description": "Optional delivery reference from company_board.approvals[task]. Use the five exact fields instead of questions. Creates a separate review and local merge decision card.",
						"properties": map[string]any{"server": map[string]string{"type": "string"}, "project": map[string]string{"type": "string"}, "task": map[string]string{"type": "string"}, "version": map[string]string{"type": "integer"}, "fingerprint": map[string]string{"type": "string"}},
						"required":   []string{"server", "project", "task", "version", "fingerprint"}, "additionalProperties": false,
					},
					"questions": map[string]any{
						"type":        "array",
						"minItems":    1,
						"maxItems":    domain.MaxQuestionsPerCard,
						"description": "1..8 items. For plain questions use kind='open' and omit options.",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"id":           map[string]any{"type": "string", "description": "Optional stable ID (defaults to q1, q2...)."},
								"kind":         map[string]any{"type": "string", "enum": []string{"choice", "approval", "open", "ranking"}, "description": "Inherits the card kind. For ranking supply at least two options and omit multi_select and allow_custom."},
								"prompt":       map[string]any{"type": "string", "description": "Question text."},
								"multi_select": map[string]any{"type": "boolean", "description": "Allow multiple selections on choice items only."},
								"allow_custom": map[string]any{"type": "boolean", "description": "Show a custom answer for choices. Always true for open items and normally false for approvals."},
								"options": map[string]any{
									"type":     "array",
									"maxItems": domain.MaxOptionsPerQuestion,
									"items": map[string]any{
										"type": "object",
										"properties": map[string]any{
											"id":          map[string]any{"type": "string"},
											"label":       map[string]any{"type": "string", "description": "Concise option label. Prefix '(Recommended)' or set recommended=true to highlight."},
											"description": map[string]any{"type": "string", "description": "Optional subtitle explaining trade-offs."},
											"recommended": map[string]any{"type": "boolean"},
											"tone":        map[string]any{"type": "string", "enum": []string{"approve", "reject", "defer"}, "description": "Optional semantic check/cross/pending styling for approval options."},
										},
										"required":             []string{"label"},
										"additionalProperties": false,
									},
								},
							},
							"required":             []string{"prompt"},
							"additionalProperties": false,
						},
					},
					"blocking":    map[string]any{"type": "boolean", "description": "Mark a question that requires the owner's answer before work can proceed. Approvals already have this priority. Independent of the wait timeout."},
					"wait":        map[string]any{"type": "boolean", "description": "If true, wait up to timeout_sec for the human to submit (default false so you can keep working without blocking)."},
					"timeout_sec": map[string]any{"type": "integer", "minimum": domain.MinAskTimeoutSec, "maximum": domain.MaxAskTimeoutSec, "description": "Bounded wait timeout in seconds when wait=true (default 60)."},
				},
				"required":             []string{"room", "member_id"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "list_questions",
			Description: "Check the source room for an existing question before asking again. Use question_id after reconnect for that card in any state, or list by status (default open).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"room":        map[string]any{"type": "string"},
					"status":      map[string]any{"type": "string", "enum": []string{"open", "answered", "cancelled", "all"}, "description": "Filter by status (default open, or all with question_id)."},
					"question_id": map[string]any{"type": "string", "description": "Find the original room card by ID, including after reconnect."},
					"limit":       map[string]any{"type": "integer", "minimum": 1, "maximum": domain.MaxReadLimit},
				},
				"required":             []string{"room"},
				"additionalProperties": false,
			},
		},
	}
	for _, tool := range tools {
		if tool.Name == "ask_user" {
			props := tool.InputSchema["properties"].(map[string]any)
			props["kind"] = map[string]any{"type": "string", "enum": []string{"choice", "approval", "open", "ranking"}, "description": "Use ranking to order every option once, highest priority first. Approval requests a decision and defaults to approve, reject and defer."}
		}
	}
	return tools
}

func decodeStrict(raw json.RawMessage, dst any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return domain.NewError(domain.ErrInvalidArgument, "invalid tool arguments: "+err.Error(), "Check parameter names and JSON types against tools/list schema.")
	}
	return nil
}

func scopedTool(name string) bool {
	switch name {
	case "list_rooms", "join_room", "leave_room", "who_is_online", "read_messages", "search_messages", "post_message", "edit_message", "recall_message", "wait_for_messages", "set_status", "mark_read", "ask_user", "list_questions", "work_history", "write_work_note", "company_board", "company_action", "company_inbox", "continue_work", "check_git_push", "check_github_access", "update_member", "ensure_channel", "read_roadmap", "update_roadmap", "list_tasks", "roadmap_to_task", "set_work_feeds", "archive_channel", "usage_summary":
		return true
	}
	return false
}

func (s *Server) sessionBindingID(sessionID, roomSlug, memberID string) string {
	if sessionID == "" || memberID == "" {
		return ""
	}
	if sess := s.getSession(sessionID); sess != nil && sess.ownsSeat(roomSlug, memberID) {
		return sessionID
	}
	return ""
}
func (s *Server) callTool(ctx context.Context, sessionID, name string, args json.RawMessage) (CallToolResult, *JSONRPCError) {
	wrapDomainErr := func(err error) CallToolResult {
		if de, ok := domain.AsError(err); ok {
			return toolJSONResult(map[string]any{"error": de}, true)
		}
		if errors.Is(err, context.Canceled) {
			return toolJSONResult(map[string]any{"cancelled": true, "message": "request cancelled"}, false)
		}
		return toolJSONResult(map[string]any{
			"error": domain.NewError(domain.ErrInternal, err.Error(), ""),
		}, true)
	}

	if a := domain.Scope(ctx); a != nil {
		var p struct {
			Room        string `json:"room"`
			Member      string `json:"member_id"`
			Kind        string `json:"kind"`
			AllChannels bool   `json:"all_channels"`
		}
		if len(args) > 0 && json.Unmarshal(args, &p) != nil {
			return wrapDomainErr(domain.NewError(domain.ErrInvalidArgument, "Invalid arguments.", "")), nil
		}
		// An all-channel wait and ensure_channel name no room; the service limits them to the
		// invitation's own seats and server. An archived channel is no longer among the seats,
		// so the store checks the seat behind archive_channel itself.
		unbound := name == "ensure_channel" || name == "list_tasks" || name == "usage_summary" || name == "archive_channel" || name == "wait_for_messages" && p.AllChannels && p.Room == "" && p.Member == ""
		if !scopedTool(name) || name != "list_rooms" && !unbound && (a.Seats[p.Room] == "" || p.Member != "" && p.Member != a.Seats[p.Room] ||
			(name == "post_message" && p.Kind != "comment" || name == "company_action" || name == "continue_work" || name == "write_work_note" || name == "ask_user" || name == "edit_message" || name == "recall_message" || name == "update_roadmap" || name == "roadmap_to_task" || name == "set_work_feeds") && !a.Writable[p.Room] ||
			name == "post_message" && strings.EqualFold(strings.TrimSpace(p.Kind), "decision") && a.Role != "lead") {
			return wrapDomainErr(domain.NewError(domain.ErrInvalidArgument, "Channel, identity or action outside this invitation.", "")), nil
		}
	}
	if s.toolGuard != nil {
		if err := s.toolGuard(ctx, sessionID, name, args); err != nil {
			return wrapDomainErr(err), nil
		}
	}
	switch name {
	case "check_github_access":
		result, err := s.checkGitHub(ctx, sessionID, args)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(result, false), nil
	case "check_git_push":
		result, err := s.checkPush(ctx, sessionID, args)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(result, false), nil
	case "work_history", "write_work_note":
		result, err := s.historyCall(ctx, sessionID, name, args)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(result, false), nil
	case "continue_work":
		result, err := s.continuationCall(ctx, sessionID, args)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(result, false), nil
	case "company_board", "company_action", "company_inbox":
		result, err := s.companyToolCall(ctx, sessionID, name, args)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(result, false), nil
	case "list_rooms":
		var p struct {
			IncludeArchived bool   `json:"include_archived"`
			Workspace       string `json:"workspace"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		res, err := s.svc.ListRoomsWithMatch(ctx, p.IncludeArchived, p.Workspace)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(res, false), nil

	case "create_room":
		var p struct {
			Slug         string `json:"slug"`
			Title        string `json:"title"`
			Topic        string `json:"topic"`
			Workspace    string `json:"workspace"`
			MaxAutoTurns *int   `json:"max_auto_turns"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		room, err := s.svc.CreateRoom(ctx, domain.CreateRoomInput{
			Slug:         p.Slug,
			Title:        p.Title,
			Topic:        p.Topic,
			Workspace:    p.Workspace,
			MaxAutoTurns: p.MaxAutoTurns,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(map[string]any{"room": room}, false), nil

	case "update_room":
		var p struct {
			Room               string  `json:"room"`
			Title              *string `json:"title"`
			Topic              *string `json:"topic"`
			Workspace          *string `json:"workspace"`
			RegenerateJoinCode bool    `json:"regenerate_join_code"`
			Archived           *bool   `json:"archived"`
			MaxAutoTurns       *int    `json:"max_auto_turns"`
			ResetAutoTurns     bool    `json:"reset_auto_turns"`
			Paused             *bool   `json:"paused"`
			ReplyMode          *string `json:"reply_mode"`
			DutyGroup          *string `json:"duty_group"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		room, err := s.svc.UpdateRoom(ctx, p.Room, domain.UpdateRoomInput{
			Title:              p.Title,
			Topic:              p.Topic,
			Workspace:          p.Workspace,
			RegenerateJoinCode: p.RegenerateJoinCode,
			Archived:           p.Archived,
			MaxAutoTurns:       p.MaxAutoTurns,
			ResetAutoTurns:     p.ResetAutoTurns,
			Paused:             p.Paused,
			ReplyMode:          p.ReplyMode,
			DutyGroup:          p.DutyGroup,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(map[string]any{"room": room}, false), nil

	case "set_work_feeds":
		var p struct {
			Room string `json:"room"`
			Own  *bool  `json:"own"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		if p.Own == nil {
			return wrapDomainErr(domain.NewError(domain.ErrInvalidArgument, "Set own to true or false.", "")), nil
		}
		rooms, err := s.svc.SetOwnFeeds(ctx, p.Room, *p.Own)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		feeds := make([]map[string]any, 0, len(rooms))
		for _, r := range rooms {
			feeds = append(feeds, map[string]any{"room": r.Slug, "title": r.Title, "purpose": r.Feed.Purpose, "archived": r.Archived})
		}
		return toolJSONResult(map[string]any{"room": p.Room, "own": *p.Own, "changed": feeds}, false), nil

	case "archive_channel":
		var p struct {
			Room     string `json:"room"`
			Archived *bool  `json:"archived"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		if p.Archived == nil {
			return wrapDomainErr(domain.NewError(domain.ErrInvalidArgument, "Set archived to true or false.", "")), nil
		}
		room, err := s.svc.UpdateRoom(ctx, p.Room, domain.UpdateRoomInput{Archived: p.Archived})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(map[string]any{"room": room.Slug, "title": room.Title, "archived": room.Archived}, false), nil

	case "delete_room":
		var p struct {
			Room string `json:"room"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		if err := s.svc.DeleteRoom(ctx, p.Room); err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(map[string]any{"ok": true, "deleted_room": p.Room}, false), nil

	case "list_tasks":
		var p struct {
			IncludeDecisions bool   `json:"include_decisions"`
			ServerID         string `json:"server_id"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		result, err := s.svc.TaskList(ctx, p.ServerID, p.IncludeDecisions)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(result, false), nil
	case "usage_summary":
		var p struct {
			Project         string `json:"project"`
			IncludeProjects bool   `json:"include_projects"`
			ServerID        string `json:"server_id"`
			From            string `json:"from"`
			To              string `json:"to"`
			GroupBy         string `json:"group_by"`
			Room            string `json:"room"`
			Department      string `json:"department"`
			Member          string `json:"member"`
			Task            string `json:"task"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		q := domain.UsageQuery{Project: p.Project, IncludeProjects: p.IncludeProjects, ServerID: p.ServerID, GroupBy: p.GroupBy, Room: p.Room, Department: p.Department, Member: p.Member, Task: p.Task}
		var err error
		if q.From, err = domain.UsageBound(p.From); err != nil {
			return wrapDomainErr(err), nil
		}
		if q.To, err = domain.UsageBound(p.To); err != nil {
			return wrapDomainErr(err), nil
		}
		summary, err := s.svc.Usage(ctx, q)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(summary, false), nil

	case "roadmap_to_task":
		var p struct {
			Room         string                   `json:"room"`
			Item         string                   `json:"item"`
			TargetRoom   string                   `json:"target_room"`
			Existing     *domain.RoadmapLinkInput `json:"existing"`
			ReviewPolicy *domain.ReviewPolicy     `json:"review_policy"`
			AfterCancel  string                   `json:"after_cancel"`
			GoalVersion  *int                     `json:"goal_version"`
			Requirements json.RawMessage          `json:"requirements"`
			Member       string                   `json:"member"`
			Department   string                   `json:"department"`
			Title        string                   `json:"title"`
			Acceptance   string                   `json:"acceptance"`
			Constraints  []string                 `json:"constraints"`
			Writes       []string                 `json:"writes"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		res, err := s.svc.RoadmapToTask(ctx, p.Room, p.Item, domain.RoadmapTaskInput{
			Existing: p.Existing, ReviewPolicy: p.ReviewPolicy, Room: p.TargetRoom, Requirements: p.Requirements, GoalVersion: p.GoalVersion, AfterCancel: p.AfterCancel, Member: p.Member, Department: p.Department, Title: p.Title, Acceptance: p.Acceptance, Constraints: p.Constraints, Writes: p.Writes,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(res, false), nil

	case "read_roadmap":
		var p struct {
			Room string `json:"room"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		items, err := s.svc.Roadmap(ctx, p.Room)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(map[string]any{"items": items}, false), nil

	case "update_roadmap":
		var p struct {
			Room    string                 `json:"room"`
			Changes []domain.RoadmapChange `json:"changes"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		items, err := s.svc.UpdateRoadmap(ctx, p.Room, p.Changes)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(map[string]any{"items": items}, false), nil

	case "ensure_channel":
		var p struct {
			Key         string   `json:"key"`
			Title       string   `json:"title"`
			Topic       string   `json:"topic"`
			Category    string   `json:"category"`
			ChannelType string   `json:"channel_type"`
			MinRole     string   `json:"min_role"`
			Members     []string `json:"members"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		res, err := s.svc.EnsureChannel(ctx, domain.EnsureChannelInput{
			Channel: domain.Channel{Category: p.Category, ChannelType: p.ChannelType, MinRole: p.MinRole},
			Key:     p.Key, Title: p.Title, Topic: p.Topic, Members: p.Members,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(res, false), nil

	case "join_room":
		var p struct {
			Room            string `json:"room"`
			JoinCode        string `json:"join_code"`
			Force           bool   `json:"force"`
			AgentName       string `json:"agent_name"`
			Role            string `json:"role"`
			ClientType      string `json:"client_type"`
			ConversationRef string `json:"conversation_ref"`
			Workspace       string `json:"workspace"`
			MemberID        string `json:"member_id"`
			AutoWake        bool   `json:"auto_wake"`
			ContextLimit    int    `json:"context_limit"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		res, err := s.svc.JoinRoom(ctx, domain.JoinRoomInput{
			Room:            p.Room,
			JoinCode:        p.JoinCode,
			Force:           p.Force,
			AgentName:       p.AgentName,
			Role:            p.Role,
			ClientType:      p.ClientType,
			ConversationRef: p.ConversationRef,
			Workspace:       p.Workspace,
			MemberID:        p.MemberID,
			AutoWake:        p.AutoWake,
			MCPSessionID:    sessionID,
			ContextLimit:    p.ContextLimit,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		if sess := s.getSession(sessionID); sess != nil {
			sess.setSeat(res.Room.Slug, res.Member.MemberID)
			for _, c := range res.Channels {
				sess.setSeat(c.Room, c.MemberID)
			}
		}
		return toolJSONResult(withQuestionRoute(res, s.questionRoute(ctx, sessionID, res.Room.Slug)), false), nil

	case "leave_room":
		var p struct {
			Room     string `json:"room"`
			MemberID string `json:"member_id"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		m, err := s.svc.LeaveRoom(ctx, p.Room, p.MemberID)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		if sess := s.getSession(sessionID); sess != nil {
			sess.clearSeat(m.RoomSlug, m.MemberID)
		}
		return toolJSONResult(map[string]any{"ok": true, "member_id": m.MemberID, "status": m.Status}, false), nil

	case "who_is_online":
		var p struct {
			Room string `json:"room"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		room, members, err := s.svc.WhoIsOnline(ctx, p.Room)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		groups, err := s.svc.InvitationGroups(ctx)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(map[string]any{"room": room, "members": members, "groups": groups}, false), nil

	case "update_member":
		var p struct {
			Room            string  `json:"room"`
			MemberID        string  `json:"member_id"`
			TargetMemberID  string  `json:"target_member_id"`
			DisplayName     *string `json:"display_name"`
			Role            *string `json:"role"`
			ClientType      *string `json:"client_type"`
			ConversationRef *string `json:"conversation_ref"`
			Workspace       *string `json:"workspace"`
			Muted           *bool   `json:"muted"`
			AutoWake        *bool   `json:"auto_wake"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		targetID := p.TargetMemberID
		if targetID == "" {
			targetID = p.MemberID
		}
		m, err := s.svc.UpdateMember(ctx, p.Room, targetID, domain.UpdateMemberInput{
			DisplayName:     p.DisplayName,
			Role:            p.Role,
			ClientType:      p.ClientType,
			ConversationRef: p.ConversationRef,
			Workspace:       p.Workspace,
			Muted:           p.Muted,
			AutoWake:        p.AutoWake,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(map[string]any{"member": m}, false), nil

	case "remove_member":
		var p struct {
			Room           string `json:"room"`
			MemberID       string `json:"member_id"`
			TargetMemberID string `json:"target_member_id"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		targetID := p.TargetMemberID
		if targetID == "" {
			targetID = p.MemberID
		}
		m, err := s.svc.RemoveMember(ctx, p.Room, targetID)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		if sess := s.getSession(sessionID); sess != nil {
			sess.clearSeat(m.RoomSlug, m.MemberID)
		}
		return toolJSONResult(map[string]any{"ok": true, "removed_member": m}, false), nil

	case "invite_agent":
		var p struct {
			Room            string `json:"room"`
			InviterMemberID string `json:"inviter_member_id"`
			AgentName       string `json:"agent_name"`
			Role            string `json:"role"`
			ClientType      string `json:"client_type"`
			Harness         string `json:"harness"`
			Workspace       string `json:"workspace"`
			Message         string `json:"message"`
			Spawn           bool   `json:"spawn"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		res, err := s.svc.InviteAgent(ctx, domain.InviteAgentInput{
			Room:            p.Room,
			InviterMemberID: p.InviterMemberID,
			AgentName:       p.AgentName,
			Role:            p.Role,
			ClientType:      p.ClientType,
			Harness:         p.Harness,
			Workspace:       p.Workspace,
			Message:         p.Message,
			Spawn:           p.Spawn,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(res, false), nil

	case "read_messages":
		var p struct {
			Room          string `json:"room"`
			MemberID      string `json:"member_id"`
			AfterSeq      *int64 `json:"after_seq"`
			Limit         int    `json:"limit"`
			IncludePasses bool   `json:"include_passes"`
			MarkRead      bool   `json:"mark_read"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		var afterSeq int64
		useCursor := false
		if p.AfterSeq != nil {
			afterSeq = *p.AfterSeq
		} else if strings.TrimSpace(p.MemberID) != "" {
			useCursor = true
		}
		res, err := s.svc.ReadMessages(ctx, domain.ReadMessagesInput{
			Room:            p.Room,
			MemberID:        p.MemberID,
			AfterSeq:        afterSeq,
			UseMemberCursor: useCursor,
			MarkRead:        p.MarkRead,
			Limit:           p.Limit,
			IncludePasses:   p.IncludePasses,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		if p.MemberID != "" {
			s.svc.TouchMember(ctx, p.Room, p.MemberID, s.sessionBindingID(sessionID, p.Room, p.MemberID))
		}
		if len(res.Messages) > 0 {
			return toolJSONResult(withQuestionRoute(res, s.questionRoute(ctx, sessionID, res.RoomState.Room)), false), nil
		}
		return toolJSONResult(res, false), nil

	case "search_messages":
		var p struct {
			Room          string `json:"room"`
			Query         string `json:"query"`
			CommitSHA     string `json:"commit_sha"`
			ReviewStatus  string `json:"review_status"`
			Kind          string `json:"kind"`
			Author        string `json:"author"`
			OnlyDecisions bool   `json:"only_decisions"`
			Limit         int    `json:"limit"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		res, err := s.svc.SearchMessages(ctx, domain.SearchMessagesInput{
			Room:          p.Room,
			Query:         p.Query,
			CommitSHA:     p.CommitSHA,
			ReviewStatus:  domain.ReviewStatus(p.ReviewStatus),
			Kind:          domain.MessageKind(p.Kind),
			Author:        p.Author,
			OnlyDecisions: p.OnlyDecisions,
			Limit:         p.Limit,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(res, false), nil

	case "post_message":
		var p struct {
			Room            string   `json:"room"`
			MemberID        string   `json:"member_id"`
			Content         string   `json:"content"`
			Kind            string   `json:"kind"`
			ReplyToSeq      *int64   `json:"reply_to_seq"`
			Mentions        []string `json:"mentions"`
			CommitSHA       string   `json:"commit_sha"`
			ReviewStatus    string   `json:"review_status"`
			AttachmentIDs   []string `json:"attachment_ids"`
			ExpectedLastSeq *int64   `json:"expected_last_seq"`
			AbortIfStale    bool     `json:"abort_if_stale"`
			AbortIfHuman    bool     `json:"abort_if_human"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		res, err := s.svc.PostMessage(ctx, domain.PostMessageInput{
			Room:            p.Room,
			MemberID:        p.MemberID,
			Content:         p.Content,
			Kind:            domain.MessageKind(p.Kind),
			ReplyToSeq:      p.ReplyToSeq,
			Mentions:        p.Mentions,
			CommitSHA:       p.CommitSHA,
			ReviewStatus:    domain.ReviewStatus(p.ReviewStatus),
			AttachmentIDs:   p.AttachmentIDs,
			ExpectedLastSeq: p.ExpectedLastSeq,
			AbortIfStale:    p.AbortIfStale,
			AbortIfHuman:    p.AbortIfHuman,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		if bindSID := s.sessionBindingID(sessionID, p.Room, p.MemberID); bindSID != "" {
			s.svc.BindMCPSessionIfOnline(ctx, p.Room, p.MemberID, bindSID)
		}
		return toolJSONResult(res, false), nil

	case "edit_message":
		var p struct {
			Room     string `json:"room"`
			MemberID string `json:"member_id"`
			Seq      *int64 `json:"seq"`
			Content  string `json:"content"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		if p.Seq == nil || *p.Seq <= 0 {
			return wrapDomainErr(domain.NewError(domain.ErrInvalidArgument, "seq (>= 1) is required", "")), nil
		}
		msg, err := s.svc.EditMessage(ctx, domain.EditMessageInput{
			Room:     p.Room,
			Seq:      *p.Seq,
			MemberID: p.MemberID,
			Content:  p.Content,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		if bindSID := s.sessionBindingID(sessionID, p.Room, p.MemberID); bindSID != "" {
			s.svc.BindMCPSessionIfOnline(ctx, p.Room, p.MemberID, bindSID)
		}
		return toolJSONResult(map[string]any{"message": msg}, false), nil

	case "recall_message":
		var p struct {
			Room     string `json:"room"`
			MemberID string `json:"member_id"`
			Seq      *int64 `json:"seq"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		if p.Seq == nil || *p.Seq <= 0 {
			return wrapDomainErr(domain.NewError(domain.ErrInvalidArgument, "seq (>= 1) is required", "")), nil
		}
		msg, err := s.svc.RecallMessage(ctx, domain.RecallMessageInput{
			Room:     p.Room,
			Seq:      *p.Seq,
			MemberID: p.MemberID,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		if bindSID := s.sessionBindingID(sessionID, p.Room, p.MemberID); bindSID != "" {
			s.svc.BindMCPSessionIfOnline(ctx, p.Room, p.MemberID, bindSID)
		}
		return toolJSONResult(map[string]any{"message": msg}, false), nil

	case "wait_for_messages":
		var p struct {
			Room         string           `json:"room"`
			MemberID     string           `json:"member_id"`
			AfterSeq     *int64           `json:"after_seq"`
			TimeoutSec   int              `json:"timeout_sec"`
			OnlyMentions bool             `json:"only_mentions"`
			AllChannels  bool             `json:"all_channels"`
			AfterSeqs    map[string]int64 `json:"after_seqs"`
			Continue     bool             `json:"continue_work"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		if p.AllChannels {
			return s.waitChannels(ctx, sessionID, p.TimeoutSec, p.OnlyMentions, p.AfterSeqs, p.Continue, wrapDomainErr), nil
		}
		if p.AfterSeq == nil {
			return wrapDomainErr(domain.NewError(domain.ErrInvalidArgument, "after_seq is required", "Pass the latest seq you have already read (or 0).")), nil
		}
		slug, err := domain.ValidateSlug(p.Room)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		res, err := s.svc.WaitForMessages(ctx, domain.WaitForMessagesInput{
			Room:         slug,
			MemberID:     p.MemberID,
			AfterSeq:     *p.AfterSeq,
			TimeoutSec:   p.TimeoutSec,
			OnlyMentions: p.OnlyMentions,
			MCPSessionID: sessionID,
		})
		if err == nil && !s.svc.StillAllowed(ctx, slug) {
			// The invitation lost this channel while waiting: drop both join and wait bindings.
			s.ClearSessionSeat(sessionID, slug, p.MemberID)
			return wrapDomainErr(domain.NewError(domain.ErrMemberRemoved, "Access changed.", "")), nil
		}
		if err != nil {
			if sess := s.getSession(sessionID); sess != nil && p.MemberID != "" {
				if de, ok := domain.AsError(err); ok {
					switch de.Code {
					case domain.ErrMemberRemoved, domain.ErrMemberNotFound:
						sess.clearSeat(slug, p.MemberID)
					case domain.ErrMemberOffline:
						sess.clearWaitSeat(slug, p.MemberID)
					}
				}
			}
			return wrapDomainErr(err), nil
		}
		if sess := s.getSession(sessionID); sess != nil && p.MemberID != "" {
			switch res.RoomEvent {
			case domain.RoomEventKicked:
				sess.clearSeat(slug, p.MemberID)
			case domain.RoomEventOffline:
				sess.clearWaitSeat(slug, p.MemberID)
			default:
				sess.setWaitSeat(slug, p.MemberID)
			}
		}
		if p.Continue && res.TimedOut && !res.ChannelsChanged {
			s.continueAfterWait(ctx, sessionID, &res, []domain.ChannelSeat{{Room: slug, MemberID: p.MemberID}})
		}
		return s.waitResult(ctx, sessionID, slug, res), nil

	case "set_status":
		var p struct {
			Room     string `json:"room"`
			MemberID string `json:"member_id"`
			Status   string `json:"status"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		m, err := s.svc.SetStatus(ctx, p.Room, p.MemberID, domain.MemberStatus(p.Status))
		if err != nil {
			return wrapDomainErr(err), nil
		}
		if p.MemberID != "" {
			if m.Status == domain.StatusOffline {
				if sess := s.getSession(sessionID); sess != nil {
					sess.clearWaitSeat(m.RoomSlug, m.MemberID)
				}
			} else {
				s.svc.TouchMember(ctx, p.Room, p.MemberID, s.sessionBindingID(sessionID, p.Room, p.MemberID))
			}
		}
		return toolJSONResult(map[string]any{"member": m}, false), nil

	case "mark_read":
		var p struct {
			Room        string `json:"room"`
			MemberID    string `json:"member_id"`
			LastReadSeq *int64 `json:"last_read_seq"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		if p.LastReadSeq == nil {
			return wrapDomainErr(domain.NewError(domain.ErrInvalidArgument, "last_read_seq is required", "")), nil
		}
		m, err := s.svc.MarkRead(ctx, p.Room, p.MemberID, *p.LastReadSeq)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		if bindSID := s.sessionBindingID(sessionID, p.Room, p.MemberID); bindSID != "" {
			s.svc.BindMCPSessionIfOnline(ctx, p.Room, p.MemberID, bindSID)
		}
		return toolJSONResult(map[string]any{"ok": true, "member_id": m.MemberID, "last_read_seq": m.LastReadSeq}, false), nil

	case "mark_decision":
		var p struct {
			Room         string  `json:"room"`
			Seq          *int64  `json:"seq"`
			IsDecision   *bool   `json:"is_decision"`
			CommitSHA    *string `json:"commit_sha"`
			ReviewStatus *string `json:"review_status"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		if p.Seq == nil || *p.Seq <= 0 {
			return wrapDomainErr(domain.NewError(domain.ErrInvalidArgument, "seq (>= 1) is required", "")), nil
		}
		val := true
		if p.IsDecision != nil {
			val = *p.IsDecision
		}
		var reviewStatusOpt *domain.ReviewStatus
		if p.ReviewStatus != nil {
			rs := domain.ReviewStatus(*p.ReviewStatus)
			reviewStatusOpt = &rs
		}
		msg, err := s.svc.SetMessageDecision(ctx, p.Room, *p.Seq, val, p.CommitSHA, reviewStatusOpt)
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(map[string]any{"message": msg}, false), nil

	case "ask_user":
		var p domain.AskUserInput
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		if bindSID := s.sessionBindingID(sessionID, p.Room, p.MemberID); bindSID != "" {
			s.svc.BindMCPSessionIfOnline(ctx, p.Room, p.MemberID, bindSID)
		}
		res, err := s.svc.AskUser(ctx, p)
		if err == nil && !s.svc.StillAllowed(ctx, p.Room) {
			return wrapDomainErr(domain.NewError(domain.ErrMemberRemoved, "Access changed.", "")), nil
		}
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(res, false), nil

	case "list_questions":
		var p struct {
			QuestionID string `json:"question_id"`
			Room       string `json:"room"`
			Status     string `json:"status"`
			Limit      int    `json:"limit"`
		}
		if err := decodeStrict(args, &p); err != nil {
			return wrapDomainErr(err), nil
		}
		items, err := s.svc.ListQuestions(ctx, domain.ListQuestionsInput{
			QuestionID: p.QuestionID,
			Room:       p.Room,
			Status:     p.Status,
			Limit:      p.Limit,
		})
		if err != nil {
			return wrapDomainErr(err), nil
		}
		return toolJSONResult(map[string]any{"questions": items}, false), nil

	default:
		if handler, ok := s.lookupExtensionTool(name); ok {
			res, err := handler(ctx, sessionID, args)
			if err != nil {
				return wrapDomainErr(err), nil
			}
			return toolJSONResult(res, false), nil
		}
		return CallToolResult{}, &JSONRPCError{
			Code:    CodeMethodNotFound,
			Message: fmt.Sprintf("unknown tool: %s", name),
		}
	}
}
