# Delivery and redirection checks

## What the owner should see

Two leads are preparing one release. Team A owns packaging and Team B owns a migration test. While both teams are working, the owner changes the packaging requirement to preserve the previous build for rollback. The packaging lead must acknowledge the change. The migration test can keep running if its inputs are unchanged. The owner sees which team is affected, who is responsible, what can be reused and what check proves the new result.

Use a disposable project for the first run. Give each participant a separate, scoped identity. Leave real clients, credentials and working repositories unchanged. Run a live case only with authorization for the clients, workspace, checks and provider costs involved. Record simulation, observed client behavior and owner acceptance separately.

## D52 · Director delivery and review access

1. Have a director register, start and submit a task under the default policy. Check Work with no eligible peers. Invite an independent Lead and verify the inbox and the action on the same task. Confirm the author and owner cannot sign it themselves. Confirm no owner questionnaire appears.
2. Require ten named reviewers at 80%. Stop at nine votes, then observe eight approvals in ten. Repeat with seven approvals. Check the responsible reviewer, dissent, version, correction and evidence. A stale retry must leave the recorded outcome intact.
3. Link a card for merge permission before the last vote. Restart the Hub. Confirm that a passing vote grants no permission and that a return expires any earlier grant. Revoke a peer's review role and check both the inbox and a direct request. Remove a reviewer after the first of two votes. Have two remaining peers decide the same submitted version. Verify the excluded evidence and confirm that temporary disconnection alone does not cost a valid vote.
4. Recheck an old director submission with a peer policy and an existing owner assignment. For a full old ballot, confirm a previous vote once. Compare the original journal, history and new receipt. Separately exercise explicit human review and delegated supervisor review.

## D05 · Choose an employee from a queued request

1. Queue a chat request while one employee is busy and another team is working. Check the picker as owner and receiving lead. Another lead, a worker and a supervisor without dispatch should have no topology assignment button.
2. Open the picker from a project filtered to one channel. Verify it starts empty and the busy employee cannot be selected. Expand the comparison on a narrow display. Choose an available employee, cancel and confirm the board revision stays the same.
3. Keep a draft open while a worker claims the task. Verify the draft cannot override the claim. Repeat with a channel hold and a goal change.
4. Confirm a valid assignment. After a restart the task should still be **Not started**, with the original message and intended worker. Have the worker start it and compare the other dispatches. Record live client and deliverable checks separately.

## D05 · Delayed topology confirmations

1. Open a queued v1 task under channel goal v2. Delay the unchanged assignment request after confirming. In a second session, change only the channel goal to v3. Release the original request and check for a refusal with no board revision, event, notice or dispatch. Reopen under v3 and confirm that the task still uses v1.
2. Repeat in separate trials with a new overlapping write reservation, a paused channel and a consumed final chat turn. Verify the untouched assignment after resuming. Hold a seat approval the same way.
3. Check a hold introduced after policy evaluation at the transaction boundary. Keep the ordinary owner controls and the verified stop receipt working under their existing rules.

## D03 · Trace a request from topology

1. Queue a task from a chat message. Attach it to the second item on a list that a worker cannot see. The owner should see both links and the worker should see only the chat link. Check that inspecting the task leaves the worker's read position unchanged.
2. Edit the message and create another task from the new version. Only the first task should show the edit warning. Verify the jump selects the correct message after a restart and task replacement. Recall the message and confirm both links to it disappear.
3. Use **Open checklist item** on a narrow display. Confirm that the exact entry expands, even when the list was the last active channel. Verify that reopening the entry for another round hides the old link.

## D13 · Goal versions across teams

1. Start both teams on v1. Change packaging and the channel goal together. In topology, confirm both original tasks still show v1, the channel shows v2 and only packaging has a proposed v2 replacement. Check that the worker projection contains no goal text.
2. Reopen the temporary Hub before confirming the stop. Verify both versions persist. Confirm the stop and select **tasks on earlier goals**. Check that only migration matches, its dispatch is unchanged and it is still working. A closed input must stay out of the count.
3. Change only the channel goal between selecting **Change task** and loading Work. The old selection must leave the draft closed. Check another channel with the same ticket number and a different goal history.

## D10 · Automatic Work feeds

1. Open shared and project-specific Progress and Review feeds with owner, lead and worker fixtures. Verify the directory and invitation access agree. All four feeds should remain readable with manual posting disabled.
2. Try posting an ordinary message and a question through the Hub fixtures. Verify the message list and room counters are unchanged. Submit a Work task and confirm its automated review notice still arrives.
3. Create an ordinary Review channel with the same title. Verify both invited roles can discuss a task there. Toggle comments in an announcement channel and check publication and comment permissions independently of chat restrictions.

## D42 · Foreground wait recovery

1. In an isolated Hub, start a wait while the presence check is collecting active sessions. The current waiter must remain listening. Disconnect the editor while that wait is active. Verify the next directed message arrives and the read marker stays unchanged.
2. Close the editor connection between single-channel polls. Repeat after a stale timeout. Use the current invitation to wait by member ID and display name. Verify delivery from the saved read cursor without copying an expired session or launching another process.
3. Repeat after a deliberate offline request, departure and access removal. Verify the excluded seat stays out, a sibling channel still receives its own messages and stale grants cannot revive a seat. Record client processing separately from Hub delivery.
4. Let a standalone CLI seat time out. Start a single-room CLI wait by name and by ID. Verify that only the unread message arrives and the same seat retains its binding. Check custom references, managed workers and MCP requests separately. None can claim the standalone CLI recovery path.
5. In a disposable Windows profile, put an inert file named `hakengaisya-room.exe` ahead of the installed launcher on the process PATH. Check the install preview and Setup warning. Verify the other file is untouched, the update panel discloses no local directory and the warning clears when the installed launcher takes precedence on a fresh start.
6. Restart an isolated Hub with a task in progress. Verify the original invitation receives chat while a fresh MCP session gets a `join_room` hint from Work. Rejoin the same channel, check the member ID and compare the inbox dispatch, board revision and read position with the originals. Keep the same foreground watch throughout.
7. Put the Windows fixture in a directory with spaces. Inspect a new skill, MCP initialization, join guidance and the connection dialog. Confirm a PowerShell watch calls the installed launcher even with the inert copy first on PATH. Verify the invited prompt contains no expanded user path. Check the CLI example has just one active command and no spawn side effect.

## D54 · Preview access removal

1. In an isolated Hub, give one invitation two direct channels. Give one project dedicated feeds and keep the server's shared pair. Open its owner-only preview. Removing that project should show its own feeds under **Would lose access** and the other channel and shared pair under **Would keep access**.
2. Check a director who also leads a team, a worker with an outstanding review and a second server with the same display name. Only affected positions should appear. Select the entire invitation, a single direct channel and a local agent. Check the last-channel case on a narrow display.
3. Verify no write request, wake, role change or board revision during inspection. Fold the dedicated feeds in the fixture. Confirm the stale preview closes and the refreshed channel set survives restart.
4. Use matching employee and channel names on two servers. Open the affected Work board from each preview and confirm the server and channel. Test a director with no open tasks. Remove an invitation from the fixture snapshot or switch the preview selection while the check is pending. The old link must not navigate. Verify no grant, task or client change.

## D54 · Revoked invitation handoff

1. In a disposable Hub, give one invitation both director and lead positions. Put the intended successor on the team. Confirm that previewing and going back change nothing. Promote the successor to both positions and verify the staff vacancy. Restart. The former key must fail and a new invitation with the same name or conversation must have no inherited authority.
2. Repeat with no successor and then one successor. Verify temporary owner coverage. Submit two identical confirmations concurrently and verify a single handoff. Change a task or a candidate between preview and confirmation, then force a late transaction failure. Check all channel seats, credentials, positions and event records for partial changes.
3. Dismiss a worker before start, during execution and during review. Check queue recovery, retained authorship, original review evidence and a write conflict across teams. Verify unrelated work continues. Confirm the stop only after checking the original client. Check that neither a claim nor a direct dispatch can bypass the lock.
4. Remove a supervisor during execution and during review. Confirm that an independent reviewer can sign the original submission and a departed vote stays excluded. Owner-only work must still require the owner.
5. Remove one channel while a listener is active. Check its typing indicator and wait end while other channels keep their grants. Repeat with a higher role floor and dedicated Progress and Review feeds. Lowering the minimum role must leave the grant closed.
6. Preview two former invitations, including a pre-marker seat. Exclude ordinary offline people, current invitations, local agents and other servers. Release only the selected seat. Check the remaining seat, any live grants, prepared briefs and the original author in Work history.
7. Dismiss an invitation after removing one channel. Verify that only its own former seats are offered, those choices start unchecked and no active seat can be omitted. Repeat with an unrelated former seat, a changed invitation link and a seat that became active after preview. A director may take one top-level team. Check that a second team disables the same successor until the first choice is cleared.

## D54 · Model directory and current work

Use two servers with identically named connections. Submit a task in one, take a second task and verify the original direct review remains visible after restart. Request a change to a different employee. Check the outgoing stop and incoming reservation separately and confirm the other server is unchanged. Verify the channel turn count, missing data and views on a phone. Invitations cannot read the owner directory.

## Roadmap and Todo ordering

1. Open the same list in two windows. Reorder within a group and move across groups. Include interleaved groups, an archived row, an unnamed group and a linked item. Verify the observer sees the new order and cannot move a row with read-only access.
2. Drag while drafting a title and details. Confirm the draft survives, the destination is correct and only the position and phase have been saved. Try Escape, touch cancellation, keyboard placement, scrolling at both edges and reopening the list.
3. Race two moves, then submit a bad anchor or a stale timestamp. Verify only a current request commits, with the same Work links and archive intact. Restart and check the order.
4. Prepare a delivery and route a separate item, then reorder each inside its group. Confirm the prepared delivery stays ready and the route retains the original source. Change the phase or text and check that stale work is held. Test duplicate and zero positions in a disposable legacy list, with an archive entry and a separate group named General.

## D39 · Wake receipts in topology

1. Give a disposable seat an unread wake notice. Inspect as owner, lead, the intended recipient and another employee. Verify no launch or cursor move on inspection. Use a controlled runner to check an active attempt, failure and exit without a read.
2. Reopen a database after an interrupted attempt. Confirm the unconfirmed status and compare with a current live run. Select a different channel and check the filter. Open the original message or the visible question for a hidden answer. Verify that reading through the notice clears it.
3. Check the phone layout and verify no raw diagnostics, attempt or session IDs, prompt or answer text appear in the response.

## D26 · Windows repair and relocation

In a temporary profile, install the built package. Remove its private Node executable, repair from the same package and verify the version ID stays the same. Check a corrupt active pointer, a second version, rollback and rejection of a broken runtime. Move the original download and launch the installed copy. The test retries a temporarily locked source directory for a bounded period and checks both paths after the move.

Hold a disposable staging directory open without delete sharing. Keep it locked beyond the first five delays, then release it during the retry window and verify the entire version arrives. Check that a slow payload read cannot trigger a late move. Simulate a ten-second Node cold start and a stalled retry. The two attempts share one 20-second probe budget. Repeat with a persistent lock, a competing destination and modified staged contents. Failures must leave the original version selected. Never test against a live installation.

## D10 · Preview invitation changes

1. Edit a temporary worker and add Plan and Review groups. Confirm both roles appear, the roadmap permits editing and a lead-only channel remains locked. Remove the groups and verify the worker defaults return.
2. Choose Team lead and a group with an explicitly empty Work list. Verify read-only roadmaps, the separate announcement publishing right, chat restrictions and the number of linked feeds. Check a narrow display.
3. Cancel and compare the invitation with its starting state. In a disposable Hub, save one change and compare the resolved roles and channel access with the preview. Replace a group during editing and check the warning before saving.

## D50 · Channel roles in topology

1. Check an employee, a lead, a seat with no explicit grant and a chat-only client. Compare owner, lead and employee views. Verify an explicitly empty group differs from a role set hidden from the viewer. Switch between projects and check that no grant from another channel appears.
2. Submit a delivery and remove Review from the assigned supervisor in the fixture. Confirm the ticket is blocked without losing its producer, evidence or version. Restore Review and check that the warning clears. A peer ballot and an owner decision should not report this warning.
3. Change Execute after work starts and verify submission and stop acknowledgement still work. Test the role display at phone width. Inspecting roles must not change them.

## D49 · Answer a waiting participant

1. Give two channels matching task IDs and notice sequences. Have both employees wait for different questions. Check the count, search and channel filters as the owner. Select the only match on a phone. Verify that the notice and question links highlight different messages in the right channel.
2. Compare the lead and employee snapshots. Keep question text, wake diagnostics and session data out of topology. Verify the graph leaves read positions unchanged. Answer one question and confirm the original assignment remains active. Request a stop on the other task and check that the stop takes priority.

## D06 · Redirect an assignment from topology

1. Select a running task as the owner. Open the revision draft and dismiss it. Check that the board revision and selected channel are unchanged. Repeat from an employee invitation and verify the shortcut is absent.
2. Save one change while another team works. Wait for the stop acknowledgement before checking the proposed worker and recorded conversation continuity on the replacement. Verify the other team's original dispatch and the replacement link after a restart. No private bindings or receipt notes should appear in topology.
3. Start an assigned task while a revision draft is open. Confirm that the old draft cannot be saved. Reopen it from the current version. Check a different worker, an unrelated prior session and a missing stop receipt separately.

## D12 · Work plan editor

1. On a disposable project, open **Plan project** as owner and as a planning lead. Set a director, a parent department and a child. Add tasks, checks, paths, work profiles and one same-team dependency. Verify both the outline and the narrow section menu. **Review plan** must leave the board and roster unchanged.
2. Try a dependency cycle, an invalid path, overlapping writes without a dependency and a duplicate department name. Open a validation issue and correct it. A rejected transaction must preserve all draft fields. Retry the same contents and inspect the stable request ID. Change the draft and check for a new ID.
3. Confirm once and verify the complete plan, exact queue and single board revision. No worker may start automatically. Access as an unrelated employee must not expose the planning controls. Change the project goal in a second window before confirmation. Check that the original editor needs a fresh review.
4. Reopen Work after restart. Use **Project plans** to reach each formal task. Assign one through **Add and assign**, revise or cancel another as owner and verify the corrected target remains reachable. Preserve the normal stop, review and handoff rules.

## D09 · Staff capacity

1. Add a child team with one employee and a spare seat. Confirm both leads are excluded. Assign the employee in a second visible channel and check the first team's available count. Submit for review, mute a seat and hold the channel in turn. Confirm the seat limit is unchanged.
2. Request two more positions. Check the current and proposed totals as owner, requesting lead and parent. Confirm the employee and an unrelated lead see no pending total in topology. No viewer should receive the reason in this projection.
3. Restart the Hub, approve once and verify the total refreshes while an existing task stays active. On a narrow screen open the correct team in Work.
4. In a nested department, verify that **Review request** opens the current request for the parent supervisor or owner. More senior leads outside this direct relationship must have no decision button. Check that opening, choosing a decision and going back leave the board unchanged.
5. Withdraw and request the same total with a different reason during review. The earlier approval must become unavailable. Decline the new request with a reason. Check direct capacity editing, held channels and return to the same department. Confirm no staff or session was added.
6. Select **Add employee** from a team with one vacancy. Check the owner, receiving lead, parent lead and worker. Verify there is no default employee, invite action or automatic launch. Disconnect a selected employee and reconnect. Require a fresh choice.
7. Submit two different employees for the same vacancy. Release the second request after the first commits. Check one new staff member and one board event after restart. Verify the original tasks and their dispatches are unchanged.
8. From a full team, open **Release** for one free employee. Check that only the owner and department lead with dispatch access can open this confirmation. Go back, then release and restore the same employee in another session. The earlier form must expire. Reopen, test an offline employee and race the owner and lead. Verify exactly one release, unchanged staff limit, preserved channel seat, no changes to other teams and successful reuse after restart. Test assigned, working, review and pending replacement holds.
9. Invite two employees with the same display name in one channel. Check the suffix in People, the reporting tree, the employee selector, the confirmation dialog and the saved notice. Release one employee and restore the same seat. Assign a task and confirm its worker after refresh. Include an employee with no namesake in a second channel and check that the suffix stays local. Test identical short suffixes and a name that matches a generated label. In Work compare **Assigned to** and **Start** on the same ticket after refresh and after opening it from topology. A review wait should use the reviewer's label. If the seat is missing, retain the name supplied with the wait.
10. In **Tasks** search for the same suffix and compare the summary, expanded wait, reviewer and **Open in Work**. Check a namesake with no task, then remove their access in a fixture and refresh. Exclude inactive grants, hidden channels and other servers. Verify ordinary HTTP and MCP task reads retain their prior shape and no extra wait is visible to an employee.
11. With a lead and worker in Tasks, remove only the idle namesake on an isolated Hub. Check the active channel in Work without a reload, then refresh Work status. Restore a namesake, delay a member read and remove the namesake again. Neither the older response nor a channel switch may restore stale staff. Confirm that no chat history was fetched for a same-channel roster refresh and that notice cursors, assignments and other conversations stayed unchanged.
12. Move an invitation between two channels while a second edit is pending. Verify the changed rosters reflect the channels held at each commit, including linked feeds. An unchanged shared feed receives no roster event. Repeat an identical save, reject an invalid channel and force an isolated database commit failure. None should publish a roster change.
13. Leave one department running while the other has an approved vacancy and a queued task. Select a free employee from **Assign**. Check the reporting line and projected staff count on desktop and narrow screens. Go back without saving, then race two requests. Only one board revision may add the employee and assign the task. Check delivery without start, restart, employee start, direct review and the first team's unchanged dispatch.
14. Repeat with an unmet input, overlapping writes, a stale capacity decision, a new goal and a worker already assigned by another project. Verify no partial placement, hidden project details or new permissions. Check that a parent cannot staff a child department on supervisory authority alone.
15. Compare candidates for an open position. Check a returning employee with comparable local history, a new employee with work only in a different department, a named reviewer, a second seat for an occupied conversation and a person busy in a different channel. Confirm that unrelated work, model names and client references stay private. Select an available row, check the draft, then go back. The board must stay unchanged. Remove a grant, change the task or fill the vacancy before confirming and verify that stale evidence cannot place anyone.

## D07 · Reporting lines and handoff responsibility

1. Give the director a top-level department, a second lead a child team, and assign work to a child employee. Check the direct supervisor and upward path. A director leading the parent appears only once. A missing or cyclic parent should stop the path without inventing a manager.
2. Hand off an accepted delivery. Inspect the sending and receiving leads, worker and current review status. Follow a supervisor to their own seat. Verify the same view as an employee in the authorized channel and use a narrow viewport.

## D43 · Replaced inputs in topology

1. In one department, queue two tasks on the same input. Revise the working input, then confirm the stop. Verify the graph shows the original dependencies and just one distinct replacement line. The downstream tasks stay blocked.
2. Replace the input again, then accept the replacement. Check the inspector points to the latest confirmed ticket and opens the correct room. Reject missing or cyclic links and mismatched departments. Check narrow and desktop screens.
3. Verify the inspector shows a single muted label on an online seat and preserves both offline and muted when both apply.

## D42 · Delivery positions in topology

1. Use two visible channels and one hidden channel. With an employee's all-channel wait open, check the Listening filter and deliver a directed question. Confirm the employee remains assigned while the delivery position leads the read position.
2. In People, verify the owner and responsible lead can see the figures and another worker cannot. Switch the channel filter and check that a gap in another channel is not attributed to this one. Mute and disconnect a seat in the test fixture.
3. Rejoin after restart, mark the question read and watch the receipt change without opening a new client. A read alone must not clear the unanswered question.

## D47 · Seat decisions in Tasks

1. Request an increase for a child department before assigning any tasks. Only the owner and the direct supervisor with dispatch access should see **Seat request** under **For you**. Check that hiding Review but keeping Dispatch preserves the request. Removing Dispatch should hide it.
2. Search by department name, ID and requester. Change the project channel filter and check the count. On a narrow screen, follow the request to its exact department. Opening the row leaves the request pending. Add an idle namesake and verify the requester matches Work even with no tasks. Search by the seat suffix and open the department using the keyboard. Remove the namesake and confirm the plain name returns. Repeat for a direct review. A linked question must keep its original author.
3. Pause and resume the channel. Reopen after restarting the fixture Hub. Confirm that a withdrawal, approval or decline clears the item. A second decision must not commit after the first.

## D47 · Personal questions in Tasks

1. Address a follow-up to an employee. Mark it read, restart and open **Tasks → For you** as the worker, supervisor, another employee and owner. Check that only the recipient sees the outstanding reference. A question must not change the approval count.
2. Reuse a message number in a second channel. Check separate links, unread-first ordering, channel and task filters, reply, recall and removal on submission. Verify that a personal question contains no message body and its links open the original channel.

## D46 · Follow up from topology

1. Inspect a running task as the owner, the direct supervisor with dispatch access, a lead from a different team and the worker. Only the first two should see **Follow up**. Check a nested department where the worker leads that team. Pause the channel and take the worker offline in separate trials.
2. Choose a project and a channel. Open and cancel the draft. Confirm that Work has the original revision. Send a question explicitly, return to the selected task and compare all dispatches. Check that the draft closes without a second post.
3. Mark the message read, restart and open the oldest unanswered reference. A reply from another employee must leave the count alone. A direct reply from the recipient clears it. Recall that reply and check that the count returns. Stop and replace the task. Confirm that the replacement starts with no inherited questions.
4. Change the target as the board loads and again with the draft open. The first stale selection should fail before the draft opens. The second must disable sending and preserve the typed question.

## D46 · Recover unanswered questions

1. Send a follow-up before start, then start and add 13 more. Mark all read, restart the disposable Hub and rejoin. Check that the assigned worker receives 12 oldest references with a continuation flag. The board retains the three recent items and a separate list of outstanding references.
2. Check that an unrelated message or another employee's reply does not clear the target's question. A direct visible answer clears it. Recall the answer and verify that the reminder returns. Verify no chat body, new wake or dispatch change.
3. Expand older questions on a narrow screen. Stop or replace the assignment and verify the new worker and unrelated teams get no old requests.
4. Have the owner and a lead ask about the same task. Add a namesake for that lead. Filter by the lead's suffix and then by project owner. Remove the namesake and verify the refreshed label. Check that listing the references does not mark messages read. Use the keyboard to open the correct message in each channel.

## D08 · Compare employees before assignment

1. Create comparable deliveries in a disposable channel. Give one employee a reported zero cost, another a shorter duration and another no measurements. Keep one employee busy and one on the review panel.
2. In **Assign**, order by cost, time, input, accepted work, resubmission share and cache rate. Verify that missing values sort last, ties keep the original team order and coverage reflects accepted work with complete data.
3. Filter to available employees and check the separate assignment selector. No comparison action should preselect an employee, reserve work or submit a change. Check a stale response after a role change and verify another department cannot see private evidence.
4. Submit separate pages from two employees for review. Queue a task covering both pages and a task outside those paths. Inspect the first task in Work, HTTP and MCP across a restart. Check both reviews are identified separately and the unrelated task remains available. Accept one page and return the other while keeping the assignment dialog open. Verify the selector refreshes after each decision without submitting or preselecting anyone.
5. Have the director lead two top-level departments. Submit a delivery in one and compare the director for a queued task touching the same files in the other. Check for a generic review hold, no outside review ID in the employee field and no outside usage. Verify independent work remains available. Accept the original submission through an independent vote and check that the hold clears without assignment.
6. As the original planner, compare a prepared brief with one matching accepted delivery, another difficulty and an overlapping review. Reconnect and compare again. Check coverage, unknown values, the plan hold and the producer's reservation. Verify no source text, file paths, other departments, conversations or raw usage events are returned. Check worker and peer denial, stale IDs after reassignment and withdrawal, unchanged chat cursors and an empty Todo.

## D14 · Reported usage for a handoff or replacement

1. Compare a cross-team delivery as the owner and as an employee who submitted only one side. Use distinct token counts, one missing measurement and a retry. Verify rate denominators, retry counts, coverage and the absence of the other employee's totals.
2. Delay one usage response during a pending stop. Verify that no request is made for the proposal. Confirm the stop, release the delayed response and open the replacement. The earlier pair must not appear. A missing result should be labeled separately from a measured zero.

## D48 · Handoff and revision comparisons

1. Accept work from one department and hand it to another. Revise the receiving task. Compare its accepted source, then its immediate predecessor. Check the two pairs, workers, teams, goals, evidence and changed paths. A missing source or mismatched predecessor must not generate a comparison.
2. Revise a working task. Check the proposed change while the employee is stopping. Confirm the stop and ensure that the old view closes, the replacement appears and the new comparison includes the stop evidence.
3. Check the field filter and Escape on desktop and a narrow viewport. Switching channels or replacing a task must not reuse a previous selection. No local files, external page, command or credentials are needed to show a comparison.
4. Change two words in a long objective and one number in an acceptance check. Confirm only those edits are marked and both texts retain all spaces and punctuation. Toggle **Highlight edits** and **Changes only** independently. Check repeated words, multiline values, unbroken scripts and an oversized record. Confirm the task version, acceptance, identity and path checks are unaffected.
5. Swap two rules and leave a third in place. Review a pending change, a replacement and a handoff. With **Changes only** enabled, check the number and movement of each swapped rule. The unchanged rule keeps its number without a movement label. Add and remove a rule, try a long line at 375 px and verify that reordering file paths or inputs alone still leaves those fields unchanged.
6. Open **Return** at 375 px on a task with two long constraints that share the same opening words. Select the second and check the complete text against the numbered task card. Cancel and reopen to confirm the acceptance default. Submit the second rule with evidence. Verify the next worker gets that exact text in the correction. A changed task version or review must disable an open return.
7. Give two upcoming plans the same title but different saved goals. In Work, compare each one with the latest version as owner and responsible lead. Verify the two original versions, reasons, numbered criteria and moved rules. Open a new goal while viewing the comparison and check that it closes. Remove a history record or viewer access and confirm no new request is made to fetch it. Check keyboard, narrow layout and unchanged pauses.

## D54 · Model directory

1. Create disposable servers with same-name invitations and separate effective groups. Start no real clients. Verify that only an authenticated owner can open the directory, that unbound invitations have no model claim and that equal names and configured models retain distinct records.
2. Check one invitation across multiple channels and grant it review-only work and silent speech in the fixture. Inspect the channel restrictions, filter by server and group, then remove one grant. Verify the other server is unchanged and the removal survives a restart.
3. Inspect the response for workspace, credentials, member and conversation identifiers. Confirm no chat content, history or model request is involved. Repeat the layout check on a narrow screen.

## D12 · Roadmap delivery drafts

1. Add a pending entry with prose, nested checks, a checked parent, a repeated leaf label and a fenced example. Verify source line numbers, parent labels and incomplete leaves in both the planning inbox and Route to roadmap. Test a long title and a list with more than three leaves.
2. Select a leaf, edit the title, then update the source from another client. Confirm the dialog retains the local edit and disables submission. Reopen, write destination-safe details and an acceptance check, then route. Verify that no private notes moved, no task started and no duplicate is suggested for the same round.

## D55 · Independent Todo lists

1. Prepare two deliveries for a list that still has a Todo and one for a different empty list. Inspect as lead. Verify the empty list is ready and both deliveries for the other list remain on hold. Repeat with a queued Work item or an assignment to the lead. Existing actionable Work takes precedence.
2. Advance concurrently and verify that only the eligible list receives a single assignment. Repeat from a quiet wait across a restart. Verify the original Todo, other active dispatch and read position are unchanged. Inspect again and confirm the original pending Todo is still the next action.

## D56 · Quiet continuation

1. Use a disposable Hub with a joined lead, two workers and separate source and Todo channels. Prepare a pending item with an exact revision and scope. Verify an inbox read and a plain timeout create nothing. Rejoin after restart, enable continuation on an all-channel wait and send no chat. Verify one Todo, one source route, one assigned Work ticket and a separate worker start.
2. Prepare a second delivery. Accept the first using an independent reviewer with continuation enabled. Confirm the first receipt and the next assignment remain separate. Reopen the Hub and inspect both links. Check no automatic task consumed unread chat or created a provider wake.
3. Exercise concurrent advances, interrupted final link insertion, retries and a withdrawn plan. Check pauses, turn limits, access loss, changed source, existing Todo, missing execution authority and overlapping parent paths during review. An unrelated ready employee should keep moving.
4. In Work, inspect the same prepared brief as owner, planner, another lead and an employee. Only the owner and responsible planner should see it. Confirm listener status is separate from readiness. Move the worker to review, narrow its roles, edit the source and remove checklist access. Check that reading never creates work or advances the chat cursor.
5. With one-shot CLI duty, deliver a real mention when the work check is due. The mention must win. A quiet check must carry no message text, cursor or seat ID. Test host notification and active-turn resumption separately.
6. Take the only prepared worker offline and leave a separate source item open. Inspect, read the lead inbox and repeat an opted-in quiet wait across a restart. Check that all show the same held brief, reason and independent draft without copying source prose, creating tasks or filling Todo. Pause the source or remove access and check that its suggestions disappear. Bring the worker back and confirm that the original brief takes priority exactly once.
7. Populate three checklists in reverse channel order. Compare item IDs in the inbox, inspection and the first two all-channel waits across a restart. Check that each list supplies its first item before any second item. Move the fifth item to the top and confirm only the affected list changes. Remove a grant or pause a list and check that the remaining eligible lists fill the available slots.
8. Inspect a ninth checklist and its sixth pending item. Confirm the item can be pinned to a revision across restart. Edit the item and check that the old revision yields no draft. Verify that an inaccessible, paused or already delegated item never falls back to suggestions from another list. Reject filtered advances and withdrawals even with a valid plan. Check the normal inbox and quiet wait retain their original choices.
9. Prepare routine testing work, replay it with reversed field order and restart. Verify the same plan ID and one Todo. Check the employee inbox, dispatch, review and work history. Reject incomplete or changed requirements before any work is created. Verify a subsequent plan without requirements still defaults to standard implementation work.
10. Prepare two distinct task rules. Retry with surrounding whitespace and verify that reversing their order requires a new plan. Reject invalid entries and more than 12 rules. Restart and dispatch on a quiet wait. Check the worker and reviewer see both rules in order, with no management instruction in the dispatch or rule text in Upcoming work. Return against the second rule. Check the employee receives that same criterion and both original rules on restart of the assignment.
11. Put a read-only task in review. Prepare matching work and verify the hold shows the original task ID in Work and topology. Add a different brief for the same Todo list and restart. Check a quiet wait and a delivery separately. Only the independent brief should get a Todo and assignment. The review and the held source must remain unchanged. Repeat with a pending replacement, whitespace differences and reordered write paths.
12. Fill a disposable Todo list with 499 completed rows. Check that the list can still take one delivery. At 500 rows a pending entry comes first. Once every entry is complete, verify the full list holds its plan, another list can advance and all completed rows remain intact across restart.
13. Compare paths using the same lowercasing as the controller. Test dotted capital I, final and nonfinal Greek sigma, and combining marks. An equivalent path must hold a duplicate task or an overlapping directory. Check that a distinct spelling still dispatches, an original review remains unchanged and the worker sees the exact requested paths.
14. Reject blank controller labels and acceptance text above 500 UTF-16 units before saving. Verify a valid boundary delivery after restart. Load an older brief that exceeds the limit, check its hold in Work and verify that the next independent plan still dispatches without rewriting the older one.
15. Make two same-title plans, edit the second source and reconnect as the original lead. List plans and withdraw only the affected ID. Verify that the first entry is still next and the board has not advanced. Repeat with 21 plans and a withdrawn cursor. Check a different lead, a worker and a lead who lost source access. Work and topology must still omit plan IDs and checklist references.
16. Prepare a delivery that requires an unaccepted result. Verify the hold in Work, topology and the lead's inbox without creating a Todo. Check repeated inputs, another department, a retired input and a replacement. Reconnect and dispatch an independent item first. Accept the prerequisite with continuation enabled and check the original assignment, evidence and one correct Todo link at start.
17. Prepare two deliveries and disconnect the first worker. Reassign that plan to an available member of the same team, then rejoin. Check the position, inputs, constraints and scope. Reject a stale ID, a different planner, a paused source, a busy or ineligible worker and extra fields. Compete a reassignment against advance. Verify one assignment, one Todo and no stale edit after moving back or recreating the plan.
18. Hold the first of two deliveries. Restart and check that only the second can advance. Confirm a stale ID, another lead and an employee cannot change the hold. Replay prepare and reassign the paused brief. Check that the hold survives and remains visible. Resume without overriding the current Todo or starting any worker. Race a hold with dispatch and verify that only one commits.
19. As a local owner, prepare two identically titled rows using a test planner. Check the source and destination, cancel with Escape, then confirm the first pause. Verify owner-only controls do not appear for other roles. Rejoin, let the other brief advance, reassign the paused one and verify each side can release only its own pause. Check the old confirmation after a changed plan, including a source rename. Repeat at 375 px and with the keyboard. No board write or read receipt should accompany a pause.
20. Change the proposed employee on one of two owner rows with matching titles. Give the new employee a namesake. Cancel and confirm separately at 375 px. While the dialog is open, disconnect the proposed worker or edit the board. Verify no stale confirmation succeeds. Try a worker and an unrelated lead. Check that both pauses survive an authorized change, then reconnect and verify delivery once with the right constraints and inputs.
21. Open **Change employee** at desktop width and 375 px. Check that only expanding **Compare employees** reads the report. Sort a measured zero ahead of missing cost, check the original seat and filter a review reservation. Verify that no one is selected by default and an explicit selection survives filtering. While a response is pending, close the dialog or change the roster. Check that the old evidence stays hidden and the plan, board and Todo remain unchanged.
22. Rejoin as a lead with a paused delivery whose first input is pending and whose second has been superseded. Use `continue_work` with `op=inputs` on that plan. Check both saved IDs, the proposed replacement and the board revision. Reject obsolete handles, another department, a revoked source and extra fields. Compare chat cursors, plan, board and Todo before and after. Verify that a stopping successor stays separate from eligible replacements.
23. Replace a cancelled prerequisite with its verified successor on a plan with two inputs and two pauses. Race two edits using the same plan ID and revision. Check only one succeeds, the old ID expires and both pauses, the other input, employee and scope survive. Reject a stale revision, another team, a stopping successor and a different task. Restart and verify order. After releasing the pauses and accepting all prerequisites, check that dispatch uses only the new input and the unaffected one.
24. From **Upcoming work**, search a cancelled prerequisite ID. Open its original history with Enter and inspect the replacement. Revise the replacement during execution. Verify the stop link remains until acknowledgement, then check that only the latest verified successor appears. Try a disconnected chain and a disputed or different department. No navigation changes the plan, pauses or Todo.
25. Give a lead planning and dispatch roles without execution. Queue a task in an empty department and prepare independent work for a staffed sibling. Verify the preview, a quiet check after restart and a delivery check. Restore execution or connect a qualified employee before committing and verify the queue takes priority. Keep a pending handoff first while another review reserves its writes. Open it for claims and check the independent plan can advance without releasing that reservation. Also test overlapping plan writes, the same team and a busy lead. An independent assignment must leave the earlier task unchanged and create only one linked Todo.
26. Leave a queued task without an eligible executor and a visible roadmap item without a plan. Compare the inbox, filtered inspection and a quiet foreground check across restart. Expect the same queued ID and version with scoped planning options. Restore execution or present an unopened handoff and verify options disappear. Confirm unchanged chat cursors and no Todo until the lead scopes a delivery for an available employee.
27. Join three projects from one planning session. Put a staffed queue between two unstaffed queues in channel order. Check that a quiet all-channel wait surfaces the staffed queue, with and without roadmap options. Compare the cursors with an ordinary wait. Disconnect and restore the employee, then restore execution for the lead. Check stable tie ordering, unchanged single-project results and at most one new assignment per check.
28. With an unstaffed queue in a sibling department, leave an existing Todo on the prepared list. Check that inspection, inbox and quiet waits identify the same pending item across restart. Restore staffing or add an overlapping queued task to check priority. Revoke the Todo grant and verify the ID disappears. On a separate authorized run, complete the existing item and verify exactly one new Todo and assignment.
29. As a local owner, open a plan's **Existing Todo** with Enter. Skip completed or archived entries and expand the first unfinished ID even when two titles match. Reorder those entries and repeat with Space at 375 px. Delay the response across a reordering or navigation away. Reject stale references, changed revisions and paused destinations. Keep item IDs and titles out of queue and topology previews. Verify no Todo, plan or task changed.
30. Make two queued tasks depend on the same input, then a third depend on both. Prepare several plans, including two with the same title and one paused. Open both **Change task** and **Cancel task** on the first input. Verify direct and indirect plans appear once, a direct match wins over a longer path, and the other department cannot see the plans. Check live withdrawal, stale versions, retry, delayed responses and a narrow viewport. Close without committing and compare the board, queue and checklist.
31. As a local owner, preview a new goal with two departments, a current plan on both pauses and an earlier plan. Check both the goal form and the optional goal update in **Change task**. Verify counts, saved versions and pauses. Change the goal in another session, reject the stale form and preserve the draft. Confirm no impact data reaches other seats and no pending brief changes automatically.
32. Revise a project goal twice. Check the earlier version pairs in Work, reporting tree, People and the planner's recovered plan list. Include a plan with two pauses. Check the badges survive restart, no current plan gets a warning and a same-goal reporting change retains its original explanation. Search by saved version and verify a draft open across another revision cannot reassign a stale plan.
33. Prepare two equal titles with different instructions. Change one source, restart and rejoin as the original planner. Read a single `op=brief` with the exact plan ID. Verify the saved source stamp, original details, order of checks, pinned inputs, task profile, writes, goal versions and pauses. Reject an unrelated planner, an obsolete session, revoked grants, extra fields and a consumed plan. Confirm the listings and previews omit private content and that the chat cursors are unchanged.
34. Save a plan with both pauses and revise the project goal. Read the single saved brief and try to confirm it with a removed field, another session, a changed board or a retired input. Verify rejection. Race two confirmations of the unchanged brief and check only one fresh plan ID. After restart release the owner and lead pauses separately. Check the next quiet assignment uses the new goal, the original worker and unchanged instructions. Verify no other plan moved.
35. With two pauses on a delivery, change its goal and one earlier input in the same owner revision. Verify neither standalone change can bypass the other check. Keep the reviewed brief intact. Confirm all retired input pairs together. Test repeated IDs, an unknown replacement, a stopping successor and an unrelated field. Race two submissions, rejoin, release each pause and accept the replacement. Check the next dispatch contains the original unaffected input and only the accepted replacement.

36. Pause one plan as owner and as lead. Revise one input and the goal together, then cancel another input. In Upcoming work, verify the primary hold, saved goal, both original tasks and the verified replacement. Search for each visible ID and use Enter to open the matching history or active card. Check another lead and an employee cannot see the preview. Repeat after a restart. Verify that confirming the replacements clears the old links without clearing either pause.

## D04 · Project views

1. Create two servers with same-name channels. As the authenticated local owner, group three eligible channels in one server. Verify that a different server, an announcement, a roadmap and a shared feed cannot be added.
2. In another browser open a worker invitation for just one channel. Check the project name, count, reporting tree, dependency graph and People details. The worker should see no hidden channel name, task, employee, edit revision or unrelated view.
3. Edit the view from two clients. Check the second edit is rejected after the first saves. Verify the name update, removal of a channel and loss of access on live clients. Restart the disposable Hub and confirm the retained project ID and membership. Compare assignment state and read cursors before and after.

## D02 · Work topology

1. In a disposable Hub, give one employee seats in two channels and another employee the same display name. Add a nested department and an employee outside the team. Check the reporting tree, then count invitations in People. Prepare a ready item and a held item for one employee. Search for the title and check the employee details, the blocking task link and the cross-channel reservation after switching projects. Withdraw one plan and refresh. No other namesake should inherit it. Check the unprivileged employee view separately. With a submitted task and a ready plan visible, assign that employee in another channel. Limit the project to the first channel. Check the row still shows the reservation, the other channel name is absent, and releasing the assignment restores availability without changing either plan.
2. Give two channels an identically numbered ticket. Submit one, start the other, and open each from its diagram. Check the channel, version and responsible employee. The first submission must remain visible during execution of the second.
3. Queue a task with an input, another with a write conflict, and a handoff from an accepted ticket. Check edges, status filters, wait reasons and the links to Work. Pause a channel and verify that idle employees there are unavailable unless another visible seat is usable.
4. With the page open, start a pending assignment and change a listener. Confirm the inspector updates without losing selection. Test a narrow viewport, keyboard controls, reconnect, access removal, a restricted invitation and a second server. Verify hidden seats and client diagnostics never appear in the response.
5. Prepare two assignments in separate channels for the same employee. Keep one channel free of tasks and reserve the employee in the other. Verify the owner and lead can filter ready and held briefs and see a separate reservation warning, including in a one-channel project view. Check that an unrelated lead and an employee see no briefs. Open the correct Work board on a phone, then withdraw one brief and advance the other. Confirm no duplicate task or staff count.
6. Use a disposable embedded router to compare the Work queue and topology. The authenticated owner and responsible planner should see the same prepared title. An unrelated lead, an employee and a request without an authenticated viewer should see no prepared data. Keep the reporting tree available wherever the router already permits it.
7. Delay the first Upcoming work response with at least eight prepared deliveries. From topology open the waiting task, a regular task and the department on separate visits. Check the target heading stays visible at desktop and phone widths. Repeat while scrolling, opening a form or changing the target. Check for no jump back on the first response or on later refreshes.
8. Open a cancelled task from **Tasks → Closed** below eight live cards. Hold the first task list and the first plan list. Release each response in both possible orders on separate visits. At 375 px and desktop widths check that both history sections open and the target heading remains visible at each step. Try a wheel gesture between arrivals, a visit without plans and a later refresh. Check normal browser scroll anchoring returns after the initial loads.
9. Put two plans with the same title, worker and department in an eight-plan queue. Combine **Ready** or **Held** with a name, obstacle or task ID. Match one owner source title and one short reference, then check the same private search gives no match to a planner. Check ordering, a live hold, the exact confirmation target, keyboard reset and the empty state at 375 px. Verify no filter-triggered read, board change or dispatch.

## D18 · Usage by project

1. Create overlapping project views with visible, restricted and unrelated channels. Record two attempts in one channel with paired cache and input counts, a second ticket with the same ID in another channel, and one unreported submission. Verify the cache denominator, rework and cost coverage.
2. Check totals as owner, lead and worker. Drill down through the department, employee and task. Compare the same report over HTTP and MCP. Check whole-session usage is absent from project totals even when a synthetic session is counted separately.
3. Narrow the selected view and revoke an invitation. Old results and hidden names must disappear. Verify the time range, desktop and narrow layouts, and that selecting a project makes no changes to usage collection.

## D53 · Project history across channels

1. In a disposable Hub, put two public boards and one restricted board in a project. Interleave their events with another project. Reuse the same ticket number in all four channels. Verify timeline order and page boundaries for a restricted member, a manager and the owner.
2. Check the decision, rework, missing log and personal note filters. Confirm private employee notes remain hidden even if a project view includes their channel. Try selecting a channel outside the project.
3. Edit the project between pages, revoke access and restart the Hub. Verify the page scope changes, no old records survive in the refreshed selection and the remaining project names match the viewer's permissions.

## D53 · Work history across iterations

1. Create two departments and two employees in one team. Submit a proof with one missing row. Confirm the submitter sees a reminder and writes an employee log. Check the lead can read it while the other employee and the unrelated department cannot.
2. Return the proof, correct it and accept the new version. Add a department entry to the acceptance and correct the entry. Check source messages, both versions, the original team name and the two submission attempts. Repeat the same request and verify only one entry exists.
3. Rename the team, assign the same type and difficulty to the second employee and restart the disposable Hub. Check the inbox contains the corrected team suggestion, evidence and source. Check that no personal note or obsolete advice traveled with it.
4. Accept the second task without rework. Check that the comparison shows one return then zero. A different task type should receive no suggestion. Remove lead authority and verify that private employee entries and writes are no longer available to the former lead.
5. As the lead, link a department check on the second acceptance to the version used at submission. Correct the original advice and check that the link keeps that exact earlier version. Try an employee note, a later suggestion and one from another department. All three must be rejected. Change the reported outcome from verified to inconclusive, restart the test Hub and check that the original is still readable.
6. Correct one log twice, changing evidence and then the finding. Open **Compare correction** with the keyboard on each version. Check the note numbers, changed fields only and the original text on either side. Repeat at 375 px with a long evidence reference and a changed lesson outcome. No extra request or board edit should occur. Refresh after another correction, then remove access to the log. The comparison must disappear with it.
7. Repeat with the offline and revoked reviewer cases in [server work history](server-history.md). Keep live observations and owner acceptance separate from fixture results.

## D47 · Check who needs to act

1. Create a question, a blocking clarification, an approval and a ranking. Check the first three in Open, the full set in For you and search by author and channel. Loading the list must leave read cursors intact. Answer one card and cancel another. Restart and find only the remaining cards.
2. Create a human-only delivery without a card, then attach a decision card. Check that the owner sees exactly one entry. For delegated work the assigned reviewer sees review and the owner sees merge permission. Confirm a peer ballot alone never becomes a human review.
3. Compare owner, invited reviewer and worker on desktop and at 390 pixels. Open the source question from Tasks and submit an answer. Open a linked delivery's task by ID. Verify access to both channels, then remove a role or grant. Check for stale links and repeated decisions after a revision. A listing does not approve anything.

## D40 · Start an Antigravity CLI chat

1. In a disposable workspace, use a fixture executable with a controlled PATH. Verify that only the owner can start a channel chat. Reject inactive channels, duplicate names, a supplied session ID and models or efforts outside the input contract.
2. Check the stream has one user event on stdin and no channel prompt, keys or conversation history in arguments. Require a successful final result, matching UUIDs and the correct sequence. Verify malformed, mismatched, denied and oversized output leaves the first attempt offline and unbound.
3. Restart the temporary Hub. Address the worker in the same channel and check the CLI receives the private ID, the reply links to the trigger and the read cursor advances only after a valid reply. Verify two seats cannot claim the same CLI thread.
4. For a separately authorized live test, record the client build, model and cost limit. Use an empty folder, a private test channel and synthetic text. Check the readiness receipt, a second reply and restart. Test any paired MCP workflow independently with the intended permissions. Never count a fixture or an imported App conversation as evidence of a live CLI turn.

5. For the separate **People** switch, prepare a disposable pairing and a fixture App conversation. Start with an unrelated CLI ID and verify no automatic selection. Try an exact match and a different imported copy. A different ID needs explicit confirmation. Check active waits, stale selections, another invitation, a reserved thread, a pinned assignment and concurrent attempts. Verify a successful switch keeps role and cursors after restart and never triggers a provider run.

## D49 · Check listening and room decisions

1. Join a disposable room, post a greeting and send a heartbeat. Set the status to listening. Confirm that no message wait is active in People or the roster. Waiting for a questionnaire alone must give the same result.
2. Read backlog, then hold a message wait. Check the active listener from a second seat. Cancel one of two overlapping waits, deliver a message to the other and verify the transition. Rejoin after going offline and verify the next wait.
3. Ask for a project decision with a room card. Reconnect and restart the test Hub. Find the same open card in the sender's inbox, check a second seat has no copy in its inbox and answer once. Retrieve by ID, mark the reply read, then retrieve it again. Check an unrelated room and a cancelled card.
4. While an employee waits for a room answer, open the exact question from Work. Check the message sequence separately from the task notice. Confirm the answer leaves the dispatch intact. Remove dispatch from a supervisor but retain review. A follow-up should fail while the assigned review still succeeds.
5. Verify the People panel on desktop and a narrow viewport. Keep a live Desktop turn and a resume after the turn ended as separate tests. A browser check or MCP fixture does not prove either.

6. In a disposable Hub, use an invitation with two channels. Let a one-shot wait exit on a targeted message without marking it read. Start a continuous wait and verify the unacknowledged event returns. Mark just that sequence read. Send a wake to each channel and verify the same stream reports both and the read positions remain independent.
7. In a supervised client, compare a real notification with the correct conversation's reply or receipt. Check the notification rule separately from process health. Never infer that a completed turn resumed from the CLI test.

8. Enable wake summaries on a disposable invitation. Check the first wake is immediate, several rapid events in two channels produce one trailing summary and a quiet channel needs no extra event to flush. Confirm no body or member ID is emitted. Remove a channel during the interval, verify the obsolete hint disappears, and verify the remaining seat can replay unread work after restart. Check normal streaming separately.

9. For Antigravity App or IDE, record the original conversation, whether the host reports completion or live output and the last handled sequence per channel. Observe two genuine, separated wakes and their handling. A job that finished before handoff must be rearmed. A running job with muted notifications needs foreground fallback. Keep an imported CLI conversation separate from this evidence.

## D42 · Recover a missed request

Send one directed review request after its recipient has left the previous turn. Keep the sender connected. Run this once with a foreground wait in progress and again after the client has finished its turn. Treat CLI resume as a third case.

| Observation | Required evidence |
| --- | --- |
| Posted | Channel and sequence number from the Hub |
| Delivered | The intended seat received that sequence through a client transport |
| Read | A read receipt from that seat covers the sequence |
| Claimed | The task version is assigned to that seat |
| Replied | A response from that member refers to the request |
| Accepted | The authorized reviewer accepted the submitted version against its criteria |

1. Show the sender and authorized supervisor a pending state when the employee goes offline with an undelivered request. Never infer the employee read the message from a successful send or a process exit.
2. On reconnect show one actionable reference to the original review. Check the message cursor independently of the Work inbox. Opening the summary must leave unread messages unchanged.
3. Replay the event twice. The reminder stays unique. Acknowledging the correct request clears it. A later request remains visible.
4. Repeat with a recalled message, a paused channel, a removed grant and a different server containing a similarly named member. Hide inaccessible details and preserve every unrelated cursor.
5. Check the outcome after restarting the local Hub. A retry that starts a new model turn must follow the owner's wake settings and provider limits. Avoid duplicate work when a thread is already active.

## D46 · Follow up without replacing an assignment

Start three tasks with different leads and write scopes. Open **Work** as the owner or the employee's direct supervisor. Choose **Follow up** on one active task. The question is visible in the source channel and only the assigned employee is mentioned. Use **Change task** for any revision to the brief. A follow-up keeps the current assignment, write scope and review authority.

1. Record the task ID, version, worker and its pinned goal version. The MCP action is `follow_up` with `id`, `version`, `worker`, `goal_version`, `note` and a stable `request_id`. Reuse that ID on retry. Simultaneous sends from the same supervisor should produce one event and one message.
2. Inspect the targeted employee's `pending_mentions`. The `follow_up` reference carries the original task and goal versions. Check the current dispatch and any stop request before responding. Use `reply_to_seq` with the original message number. The other two dispatches should be unchanged.
3. Check the task card before delivery, after a wait, after marking the message read and after an explicit reply. The client cursors are channel high-water marks. Only a visible direct response from that worker supplies the reply link. Test an unrelated post, a reply by someone else and a recalled reply.
4. Restart the test Hub and replay the same request. A changed note with the original request ID must fail. Stop or revise the task while the form is open and confirm that an old draft cannot target the replacement. Confirm no second worker starts while the original conversation is busy.

The card displays the three most recent follow-ups. Older messages stay in the channel. The [Orca orchestration guide](https://orca.dev/docs/cli/orchestration) informed the distinction between assignment and conversation. Check live session resumption separately with an authorized client.

## D43 · Change one team's goal

1. Record the goal, hard constraints, acceptance criteria and decisions as revision 1. Capture both task versions, owners, clients and scope. Ask A and B to begin. Keep an evidence reference for each.
2. Change one criterion for A. Save revision 2 with the author and reason. Preserve revision 1 for audit. Show which inputs and dependants changed before redirecting work.
3. Require A's stop acknowledgement. It describes work already performed, artifacts that can be reused and outstanding writes. Release the overlapping scope only after the acknowledgement. Record whether the original session was available, resumed or replaced.
4. Attempt to submit A's old version. Reject it with a reference to the new version. Show that B retains its task, assignee, work and review history. If an actual dependency changed, identify it and stop treating B as an independent control.
5. Exchange the package between leads. The receiving lead can reject a failed criterion with evidence. The producing lead routes the correction within the department. Record the failing version, requirement, check, affected scope, responsible role and any dissent. Leave uncertain causes open. Escalate unresolved disagreements to the owner under the applicable review policy.
6. Recheck the corrected result. Record reviewer acceptance, owner acceptance where required, and merge permission independently. No review outcome runs a merge.

### Verify a returned delivery

Use a disposable project with two workers. Assign a task with a constraint to the first worker. Have the direct supervisor return its submission against that constraint with reproducible evidence. Confirm the worker cannot sign off. The next worker should see the selected criterion and evidence after claiming. Check the correction in the start dispatch, submit the corrected result and review again. The owner should see both decisions, the respective versions and the original votes. Confirm the second worker did not receive the review archive. A delivery card return should also invalidate any earlier merge permission.

The underlying compliance monitor requires an isolated context outside the production and acceptance hierarchy. A Work review records a specific supervisor's decision. A separate monitor would need an explicitly assigned seat, scoped read access, an audit trigger and a path to alert that supervisor without taking over review. These checks do not enable that role.

### Keep three decisions separate

| Decision | Rule | Negative check |
| --- | --- | --- |
| May this person inspect the source? | Enforce the current channel, role and artifact permissions before retrieval. | Hiding an item in the interface alone cannot pass this check. A revoked grant must also fail on direct retrieval. |
| What enters their context by default? | Keep authorized goals, constraints and acceptance criteria exact. Summarize routine activity and include permitted evidence references. | A long log cannot evict a binding constraint. The supervisor can request authorized detail without receiving every raw trace. |
| Who answers for this result? | Route acceptance to the named supervisor and keep independent review separate from production. | Seeing an artifact grants no approval power. A producer cannot accept its own work. |

A manager's authority to inspect evidence does not require that evidence to enter every prompt. Record the source and revision of each summary. A changed goal invalidates the affected summary, even when the newly generated text looks similar.

### Repeat the local exercise

Build the integrated Hub with `npm run company:build`, then run the following check from the repository root.

```sh
node --test --test-name-pattern="a revised chat request" tests/company-room.e2e.ts
```

The test opens a private temporary database and five invited MCP sessions. The owner records version 1 with constraints, criteria and a decision, then saves version 2 with a revision to a single task. A worker receives the scoped check and version number. The director sees the current project requirements. The owner can inspect the original version, updated criterion, task reference and reason after restart. The test driver writes two small JSON artifacts under the temporary folder. A packaging request starts in chat, is claimed, changes while the second team works, and remains stopped across a Hub restart. The test rejects an unrelated employee's stop acknowledgement, a repeated acknowledgement and the obsolete submission. It verifies that the same worker receives a new dispatch, the second worker keeps the original dispatch and the receiving lead assigns the accepted package for independent verification.

This exercises actual Hub requests, policy decisions, SQLite persistence and file checks. The driver stands in for model clients. A passing run supplies no model timing, token savings or human approval.

### Verify goal changes and correction costs across two departments

Run the second exercise against the integrated build.

```sh
node --test --test-name-pattern="a two-team goal change" tests/company-room.e2e.ts
```

Four invited MCP sessions work in two departments. The owner revises the index and goal together. The other employee keeps the original paper check, dispatch and goal v1 while the first department stops its writes. After the Hub restarts, the original lead reviews the saved brief and explicitly selects the new index. The next quiet check waits for its acceptance before creating one linked Todo. The direct lead returns the proof against its second constraint. The next dispatch carries the exact criterion and evidence. Only the receiving lead or owner may place the handoff with a printing employee.

The fixture reports these synthetic measurements to check accounting per accepted result. The corrected proof includes both submissions.

| Delivery | Submissions | Input tokens | Reported seconds |
| --- | ---: | ---: | ---: |
| Replacement index | 1 | 450 | 10 |
| Corrected proof | 2 | 1,000 | 25 |
| Unchanged paper check | 1 | 550 | 13 |
| Printing handoff | 1 | 400 | 9 |

No cost is reported. These measurements verify attribution and retry totals only. Model timing, real session reuse, cost savings and owner acceptance remain unverified.

## D44 · Recover a missed Work notice

Use a disposable Hub and simulated runners. Lose a timer after committing an assignment. Check that a disabled loop leaves it untouched and concurrent checks claim one undelivered notice. Reopen the store, inspect the receipt and compare the worker's task version and read positions. A simulated process start alone does not complete work.

Check separately for an active listener, sibling turn, live or unknown MCP connection, pending timer, conflict backoff, cooldown, revoked work role, muted or offline member, exhausted room, pause, cancellation, shutdown, unrelated chat and a notice that was already delivered. Check stop and direct-review targets. A failed attempt, silent exit or unknown outcome must produce no second launch.

## D44 · Check a resume after restart

Use disposable Hub stores with a fake runner. Restart after a failed start, a nonzero exit, an interrupted attempt and an exit without a read receipt. Check the notice ID, wait reason and unread cursor. A restart or pause toggle must not start the same notice again. A fresh eligible notice must still reach one client. Race two attempts on the same trigger and try a late result after a rebind. An unattempted trigger should still recover. Confirm that raw diagnostics and client prompts never enter the attempt record.

For an interrupted worker, request a manual wake. Verify the first request and force alone never launch it. Confirm the exact prior attempt as owner, and check a second confirmation, a changed notice and a paused channel. Run the original and replacement conversations with separately controlled exits. An old exit must leave the replacement working. For an unchanged binding with a newer notice, fail the first exit and observe one wake for the newer notice.

## D44 · Inspect a stalled task

Open **Tasks** as a project owner or Lead and select **Blocked**. Expand a task to inspect the current step, the person responsible, a suggested next action and the most recent available notice. **Open in Work** shows the same explanation on a matching assignment. Ordinary waits, including a busy turn or a pending resume, remain in **Open**. A notice marked read is a channel cursor, separate from any response or acceptance.

Prepare work held by a matching task. Give a second channel the same task number. As the owner and lead, open the hold from Work and from the reporting tree. Verify the correct task receives keyboard focus, the chat cursor stays still within the channel and no action opens. Change the task before the destination loads and check for a stale link notice. Repeat with a ready row and a missing reference.

1. Start a task, let the turn end without a submission and check that Work identifies the idle worker. Leave a draft open while pausing the channel. The explanation should change and the draft should survive.
2. Reconnect, mark the seat offline and check the next action. Open the notice. Check the room and sequence, including a second project with the same task ID. A version or assignee change must hide the earlier explanation.
3. Check the employee view independently. No wait details, blocked filter or supervisor-only refresh should appear. Loading the view and refreshing it must not send a message, resume a session or change an assignment.

## Compare the result

Use the existing **Usage** report to inspect the completed task and its retries. Limit the view to the final submission and confirm that the task still counts but its partial measurements drop out of each mean. For a project-wide comparison, record revision work under different task IDs and reviewer calls separately. The submission report cannot attribute those costs automatically.

Run the same small task with the same allowed clients, model settings, inputs, time budget and checks. Keep first-run and warm-session results separate. Record the number of comparable runs and any differences in access or provider conditions.

- Measure time to the first useful response from the original request. Exclude launch and presence events.
- Record failed checks, rework cycles, discarded outputs, duplicate launches and the work B retained.
- Divide observed input and output tokens, including retries and review, by the number of accepted deliverables. Record cache usage separately using the provider's definition. Show unknown when no deliverable was accepted or usage is unavailable. Report coverage alongside every estimate.
- Keep observed local evidence separate from external benchmarks and synthetic fixtures. One demonstration establishes behavior for the tested configuration. It cannot establish general savings.

These checks use the existing work on interruption, team memory, review and the evaluator. They do not commission a new statistics dashboard or require a fixed number of model vendors.

## Reuse decisions

- Use each installed CLI's supported connection and resume interface. Do not copy another client's login store. [T3 Code's Codex integration](https://github.com/pingdotgg/t3code/blob/main/docs/user/providers-codex.md) illustrates using the CLI's own sign-in.
- Evaluate permission filtering before priority selection, with a record of sources, as described by [CEMAF](https://github.com/drchinca/cemaf). Test critical constraints at different positions in long inputs. [Lost in the Middle](https://aclanthology.org/2024.tacl-1.9/) motivates those checks without defining a universal context limit.
- Prefer reproducible checks and independently recorded objections. [Research on correlated model errors](https://arxiv.org/abs/2506.07962) motivates measuring missed defects even when different models agree.
- Evaluate new components against Windows setup, offline operation, licensing, failure recovery and measurable benefit before adopting a dependency. [Git worktrees](https://git-scm.com/docs/git-worktree) share repository data. Keep remote participation and untrusted execution behind D22 and A07 in the [adversarial development plan](../ROADMAP.md#adversarial-development-workstream---required-in-08). No new remote service or sandbox is enabled by this plan.
