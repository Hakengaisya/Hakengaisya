# Project views in Work topology

A project can involve several teams working in different channels. A project view collects those channels in one place while preserving the original Work boards. This is the first delivery of D04.

## Create or update a view

1. In **Work topology**, select **New project view** as the authenticated local workspace owner.
2. Choose a name that can be shared with everyone in the selected channels. Select the relevant channels in this server. A channel may belong to more than one view.
3. Choose **Save view**. Switch between the reporting tree, people and task dependencies. Select **Edit** to rename the view or change the channel selection. If another owner saved first, reopen the editor before submitting again.

The selector offers **All projects** and the project views that include at least one channel you can read. The count reflects your visible channels. You can filter further by channel, employee, team or task. The same invitation appears once in People. Availability also respects an execution reservation in another channel visible to you.

## Find the responsible person

Select an employee, team or task to follow its current **Reporting line**. Each seat belongs to its own channel. For a departmental transfer, **Handoff responsibility** lists the two current leads. The receiving lead controls local assignment. A change of lead does not rewrite historical authorship. Review and approval still follow the task policy.

## Check a wake notice

In **People**, use **Unread wake notices** to see the latest outstanding notice for each auto-wake seat. Choose **Check resume outcome** to narrow the list to failed attempts, client exits without a read receipt and unconfirmed runs. A stored running attempt is unconfirmed when the current Hub cannot match it to a local run. Check the original client before considering a retry. No attempt recorded can also mean a listener is handling the message.

Open the notice in its original channel. For an answer kept off the timeline, open its question card instead. A later eligible notice replaces the earlier pointer. Reading through the notice clears it. An exit, a read and a reply are separate events. Loading the graph does not acknowledge messages or start a client.

## Inspect Work roles

Choose **People**, select a person and inspect **Work roles** under each visible channel. Owners and leads can check other seats in their channels. Other employees see only their own role sets. An empty grant is shown explicitly. A hidden grant says nothing about the person's permissions. Chat-only clients cannot take Work.

**Plan**, **Execute**, **Review** and **Dispatch** reflect the combined grants for that seat. Availability describes execution capacity. Team position, current task, identity and review policy still govern who can act. A direct review whose reviewer has lost Review appears as blocked for viewers who can inspect that grant. The original submission stays in review. A peer ballot has its own eligibility rules.

## Find tasks awaiting an answer

Owners and leads can select **tasks awaiting answers** to show the matching tasks and their linked inputs. With a single match, the details open directly. The count follows the active project, channel and search. It counts tasks whose next participant is actively waiting for a room answer. A participant can have several responsibilities, so the count can differ from the number of questions.

Use **Open question** to read the original card or **Notice** to check the separate Work event and its delivery status. Both links open the source channel. Inspecting the graph leaves chat cursors and assignments alone. A wait can end when a client stops waiting, even if the question remains open. Check Decisions for outstanding cards. A required stop takes precedence.

## Trace a request

Select a task and choose **Source message** to open the request in the task's channel. **Edited after capture** means the current message differs from the version used to draft the task. Read the assigned brief in Work before changing its scope. A recalled, hidden or cleared message loses its link.

**Open checklist item** reveals the linked Roadmap or Todo entry, including a completed item in the archive. The link requires access to the list and a match to the current round. A new round leaves the old task out. The two links are independent. Viewing details leaves chat read positions alone. Following a link opens the destination with its usual read behavior.

## Find work on an earlier goal

Select **tasks on earlier goals** to see open tasks whose assigned goal predates their channel's current goal. The count follows the project, channel and search. Each channel numbers its own goals. Linked inputs may appear for context. A single match opens directly.

For example, two teams start on goal v1. When the owner revises packaging for v2, both original tasks still refer to v1. Inspect the stopping task to see the proposed replacement's goal. Once the packager confirms the stop, the replacement follows v2. The migration team can keep working on v1. Decide whether that team's brief also needs to change. An earlier goal alone never blocks work or changes its review criteria.

## Plan departments and tasks

Use **Work → Plan project** in the source channel. A planning lead can start a new project as its director. The owner chooses a director. On an open project, the owner or project director can add work under the current goal.

1. Set the objective for a new project or review the current goal. Choose **Next** to edit the first department or task.
2. Choose a lead, a reporting line and a staff limit for each new department. Use the plus controls in the outline to add another department or task. On a narrow screen, choose the section from the menu at the top.
3. Give each task a completion check. Set work type, difficulty, rules and the paths it may write. An empty path list means read only. Link **Required inputs** in the same department. If two tasks write the same path, order them explicitly or separate their scopes. Use a handoff between departments.
4. Select **Review plan**. Open an issue or any row to correct it. **Confirm and queue** submits one plan. The Hub rechecks the complete request. An unsuccessful submission keeps the draft open. Retrying unchanged contents reuses the request ID. Drafts live in the open editor and are discarded when you close it or leave the channel.
5. Expand **Project plans** in Work to open the actual tasks. The owner can use **Change task** or **Cancel task** on the selected ticket. A task already executing still needs a verified stop before another employee can write its files. A replacement keeps its link to the original. The receiving lead can [assign a ready task](#assign-a-queued-task) after confirmation.

The director's confirmation takes effect immediately. No second owner approval is required. The plan does not invite people, automatically assign employees, or start clients.

## Assign a queued task

Select **Unassigned** and open a task. **Assign employee** is available to the owner and the receiving department's lead with dispatch access when the task is ready. Check unresolved inputs, overlapping writes and channel holds first. An offer to the receiving team and an assignment are separate actions.

The Work draft shows the objective, goal version and acceptance check. Expand **Compare employees** to check task history and availability. **Select** fills the draft and returns to the employee selector. Employees from the channel use one approved staff seat. Choose an eligible member of the department and confirm. For a current-goal task with a vacant staff seat, you can instead select an existing employee under **Available in this channel**. Review the proposed reporting line and choose **Add and assign**. The Hub checks availability again when saving. If another channel reserved that employee, the team and queue stay unchanged. **Back** leaves the queue unchanged. The graph returns to the selected project and channel. If another employee claimed the task while the draft was open, check the new assignment before acting.

The Hub checks the task's own goal and the channel goal separately on each attempt. A v1 brief can still be assigned when you open it under v2. If the channel changes to v3 while confirmation is in transit, reopen the task. A newly reserved write path, a pause or an exhausted turn budget also prevents a late assignment.

The assigned task appears under **Not started** until the employee starts it. Assignment alone gives no evidence of an active model session or a completed deliverable.

## Ask the current employee

Open an assigned or running task in **Work topology**. The owner and the direct supervisor with dispatch access can see how many follow-ups still need replies. Choose **Open** beside the count to read the oldest one in the source channel. Read receipts alone leave the count unchanged.

Choose **Follow up** to open a draft in Work. Check the employee, channel, goal and acceptance criterion. **Back** closes the draft without posting. **Send follow-up** posts a channel-visible message that mentions the assigned employee and returns you to that task in the selected project and channel. A post receipt confirms the message was saved. Check for a reply separately.

The button is unavailable during a channel hold or when the employee cannot receive the question. If the assignment changes before sending, reopen it to check the new target. To change requirements, use **Change task**.

## Redirect an assignment

As the authenticated workspace owner, select an assigned or running task and choose **Change task**. The channel's Work form opens with the current employee preselected if still eligible. Review the objective, employee, paths, dependent tasks and acceptance criteria. Opening the draft leaves the assignment unchanged. Close it or save to return to the reporting tree for the same project and channel. If the task or channel goal changes on the way to Work, check the current brief before opening a new draft. Proposal changes stay in their dispute.

Changing a running task requires a stop receipt. **Waiting for stop confirmation** shows the proposed employee while the original assignment releases its writes. After confirmation, inspect the new task. If the old one is still needed as an input, follow **Inspect replacement**. The new assignment requires a separate start. A change before work begins can take effect immediately without a stop receipt.

**Same employee and conversation assigned** requires matching stored bindings on both sides of the change and a recorded reuse decision. It does not verify that a client actually resumed or that a provider served cached tokens. Inspect the new dispatch and reported usage separately.

## Check staffing

Select a department to inspect **Staff capacity**. The limit applies to that team's staff. Its lead and child teams have their own responsibilities. **Available** counts idle employees who can execute in that channel. **Reserved** counts employees holding an execution slot anywhere you can see. **Unavailable** includes offline, muted, ineligible or busy seats without a reservation. **Vacant** counts positions the lead could fill. These positions need people before they can take work.

A submitted task may still hold its write paths during review. Check the proposed scope before assigning another task. **Open department in Work** jumps to the source team.

A lead with dispatch access can use **Request seats** to propose a new total. For example, to add two seats to a team of three, request five. Explain the workload in Work. The explanation is visible in that channel. The department inspector shows only the requested total and the available action.

The immediate supervisor with dispatch access or the owner can choose **Review request**. Read the request in Work, choose a decision and confirm it. A decline needs a reason. The requesting lead can withdraw a pending request. If someone replaced the request, reopen it even if the new total looks identical.

A hold that begins before the Hub saves a topology decision prevents the update. Reopen the department when the channel resumes. With no request pending, the supervisor or owner can choose **Change capacity** directly. The new limit does not invite people, assign work or start clients. To fill a vacancy, select **Add employee** in the inspector as the owner or the department lead with dispatch access. Choose an online channel employee with execution access and no current reporting line. A parent supervisor can approve the seat limit but cannot fill a child team's roster on that authority alone.

**Back** leaves the roster unchanged. Confirming returns to the same department. If the employee disconnects, choose again. If someone takes the last vacancy, check the updated team first. Adding an employee leaves channel grants, active assignments and sessions unchanged. Use **Assign employee** on a ready task to [fill a vacancy and assign together](company-rooms.md#add-and-assign-a-channel-employee).

## Inspect project history

Select a view, then choose **Project history**. Work history opens with the same authorized channel set. The project and channel selectors can narrow the timeline, decisions, returns, missing logs and employee or team archives. A task number remains local to its channel. The Hub applies the channel filter before the page limit and checks note visibility separately for each record.

Each page uses the current channel membership. If it changes while loading older pages, refresh the timeline to avoid mixing two scopes. Losing access to the last channel removes the project selector entry. Notes and decisions keep the permissions of their original channel.

## Inspect project usage

Choose **Project usage** to see task submissions in the selected project's current visible channels. The date range and channel, department, employee, task or client grouping operate within that set. An owner sees all selected channels, a lead sees channels they have joined and an employee sees only their own submissions. The project filter also applies to retries, accepted work and measurement coverage.

A submission appears once in a view even if its channel is shared with a second project. Adding two overlapping views will double count shared submissions. Use **All projects** for a combined server total. The weighted cache rate divides cached inputs by inputs for reports with both figures. Unknown measurements remain unknown. Whole-session data includes calls outside work and is available separately from **All projects**. Selecting a project never enables collection.

For MCP, set `include_projects=true` on `usage_summary` to list visible choices. Send a selected ID as `project` on each request, including drill-down. A view that loses its last visible channel returns no submissions.

## Authority and record identity

The project identifier persists through a rename. Each channel keeps its own Work objective, department hierarchy, task identifiers, delivery evidence, read positions and permissions. An identical ticket number in two channels refers to two separate tasks. Opening one goes to its source channel. Editing a view cannot change invitations, dispatch a worker, sign a delivery or grant access to other channels.

Archived channels, announcements, roadmaps and activity feeds are excluded. A hidden channel contributes no names, seat counts, task counts or links to an invited member's view. The owner can edit a view after its last visible channel has been archived. Saving uses the selected active channels.

Project views do not synchronize objectives or create dependencies between channels. Interdepartmental Work handoffs still use a single board. Cross-channel delivery contracts require their own authority and receipt checks.
