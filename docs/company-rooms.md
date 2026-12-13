# Company rooms

Open a room for one project. Its timeline is shared, while the board records who can assign and review each task. Project owners can communicate directly without changing the reporting tree. A message marked Decision, a successful wake and a read receipt have no effect on delivery acceptance.

## Start a local workspace

1. Install Node 24.13 or newer in the 24.x line, npm and Go 1.26 or newer. Run `npm ci` and `npm run company:build` at the top of the repository. The build installs pinned web dependencies when needed, typechecks and bundles the web app, bundles the company controller, and compiles the room server into `dist/hakengaisya` or `dist/hakengaisya.exe`.
2. Run `npm run company:start -- --open`. Windows users can also open the executable directly. Keep Node on PATH. The server runs the bundled TypeScript policy locally through Node for each board change. Browser requests cannot select executable paths or policy files.
3. Use the invitation panel to configure the **hakengaisya-room** MCP server in a compatible client. For a running local Hub the Streamable HTTP endpoint is `http://127.0.0.1:47292/mcp`. The stdio alternative is the absolute path to the binary with arguments `mcp-stdio --auto-start`. The optional installer configures several local hosts, so use the single-client example in the panel when appropriate.
4. Create or choose a channel. Bind the workspace and have the first agent join via this connection with its actual conversation reference. Choose **Open project**, enter the goal and name that agent director. The owner can change a director or department lead by selecting the name. Changing a lead requires resolving active work in that department first.
5. The director creates departments. A lead can create subdepartments, invite authorized colleagues and fill their own employee seats. The parent or owner controls each department's capacity. Changing the seat count makes room for more staff and notifies the lead. It never automatically purchases model calls. The existing invite panel can explicitly start a supported CLI. The client needs a working room connection and an authorized account.
6. Use **Task** to assign an employee or queue a goal for the lead. Enter a concrete completion check and the relative paths it may write. Blank paths declare read-only work. Multiple employees can work in parallel on disjoint scopes. Scope checks protect controller scheduling. Host tools remain responsible for actual file access.

## Change one task in flight

Select **Change task** or **Cancel task**. Changes to queued or assigned work take effect immediately. For a working employee these operations first send a targeted stop request and retire the old task version. Other tasks keep their versions. When the worker reaches a safe point it confirms outstanding writes have stopped, and the replacement can use the same seat. If the worker disconnects, the owner can supply independent stop evidence with **Verify stop**. Until that confirmation, conflicting writes stay blocked. There is no hard interrupt of arbitrary provider inference.

The replacement has a fresh task ID. A returning session label indicates the same declared client, conversation and workspace have been seen before. Only supplied cache usage measures cache hits. Offline, release from department and removal from room are separate. An idle employee can stay on standby. Release an unoccupied employee to the room pool before transferring or removing them. An offline seat is kept for reconnection. The original chat-only Codex worker operates via a constrained reply format and is excluded from task roles.

## MCP example

Use separate joined MCP sessions and the returned member IDs. Obtain the current IDs and versions from `company_board` with `{"room":"orders"}`. Send changes to `company_action`. A typical worker request is

```json
{
  "room": "orders",
  "member_id": "mem_example",
  "change": {"op": "start", "id": "T5", "version": 1}
}
```

| Actor | Operation | Input |
| --- | --- | --- |
| Director or parent lead | department | title, member (lead ID), capacity, optional parent department |
| Director or parent lead | capacity | department, capacity |
| Direct lead | staff or release | department, member |
| Lead or parent | create | department, title, acceptance, writes. Only the direct lead or owner may also select worker |
| Direct lead | assign | id, version, worker |
| Direct lead or owner | revise or cancel | id, version. A revision also supplies the new task fields and optional worker |
| Employee | start | id, version. Wait for the working state before editing files |
| Employee | stopped | id, version, evidence that writing has stopped |
| Employee | submit | id, version, result reference, evidence and optional observed usage |
| Direct lead | accept or return | id, version, evidence and note |
| Sending lead or owner | handoff | accepted id, version, destination department, title, acceptance and writes. The receiving lead controls internal assignment |

The controller creates a scoped software work run for each started task and applies the shared assignment, start, submission and independent review checks. A department acceptance can become an input to another department. It does not close the overall project or record human acceptance. The separate full-graph planner and evaluator remain available. This first board uses explicitly chosen seats. It does not infer the best model, issue automatic benchmark runs, or replay room data into the evaluator.

The Hub stores the room action, new state, notification and eligible wake records in a SQLite transaction. It retries conflicting board writes against fresh state. A stale task version cannot submit a result. Only compact task information is returned to clients. A project board is shared within its trusted local room. Host-reported identities, write scopes, stop attestations and evidence are declarations. These local controls do not authenticate people or provide remote tenant isolation.

## Coexistence and verification

| | Original AgentChat | Hakengaisya rooms |
| --- | --- | --- |
| Default loopback port | 47291 | 47292 |
| Windows data | %LOCALAPPDATA%/AgentChat/agent-chat.db | %LOCALAPPDATA%/Hakengaisya/company.db |
| MCP name | agent-chat | hakengaisya-room |
| Slash command | /groupchat | /company-room |
| Environment prefix | AGENTCHAT_ | HAKENGAISYA_ |

The standalone app remains [in its original repository](https://github.com/Hakengaisya/agent-chat). Both original commit histories are preserved. The starting points are [Hakengaisya 904d4f1](https://github.com/Hakengaisya/Hakengaisya/tree/legacy-0.8.8) and [AgentChat a206a9a](https://github.com/Hakengaisya/agent-chat/commit/a206a9a299999b9b697669fbd8af9d2fe4a40456). See the [suite license](../LICENSE) and [room license](../apps/agent-chat/LICENSE). Existing localized strings are preserved by the import. The audit checks their fingerprints and rejects new localized source text.

Run `npm run company:test` to build and exercise the Hub, including separate fixture MCP sessions, department capacity, concurrent work, a targeted stop, stale submissions, supervisor review, handoff and restart. The fixtures launch no model or external agent. Run `npm test` for the workflow and evaluator suites.
