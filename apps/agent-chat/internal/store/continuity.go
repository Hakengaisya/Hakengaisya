package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const continuitySchema = `
CREATE TABLE IF NOT EXISTS prepared_work(
    plan_id TEXT PRIMARY KEY,
    access_id TEXT NOT NULL REFERENCES workspace_access(id) ON DELETE CASCADE,
    project TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
    source_id TEXT NOT NULL REFERENCES roadmap_items(id) ON DELETE CASCADE,
    round INTEGER NOT NULL,
    todo_room TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
    brief TEXT NOT NULL,
    UNIQUE(source_id,round)
);
CREATE INDEX IF NOT EXISTS work_plan_owner ON prepared_work(access_id,project);
CREATE TABLE IF NOT EXISTS withdrawn_work(
    source_id TEXT NOT NULL REFERENCES roadmap_items(id) ON DELETE CASCADE,
    round INTEGER NOT NULL,
    PRIMARY KEY(source_id,round)
);
`

func verifyWorkBrief(ctx context.Context, tx *sql.Tx, p domain.PreparedWork, session string) (string, error) {
	a := domain.Scope(ctx)
	if a == nil || a.Seats[p.Room] != p.MemberID || session == "" || p.TodoRoom == p.SourceRoom {
		return "", badInput("Check the project, roadmap and Todo channels.")
	}
	name, ok, err := planningAccess(ctx, tx, a, p.Room, p.SourceRoom, p.TodoRoom)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", domain.NewError(domain.ErrPermissionDenied, "Project or checklist access changed.", "")
	}
	var stamp string
	err = tx.QueryRowContext(ctx, `SELECT i.updated_at FROM roadmap_items i
        JOIN rooms src ON src.slug=i.room_slug
        JOIN rooms dst ON dst.slug=? AND dst.server_id=src.server_id
        JOIN rooms project ON project.slug=? AND project.server_id=src.server_id
        JOIN members m ON m.room_slug=project.slug AND m.member_id=?
        WHERE i.room_slug=? AND i.id=? AND i.status='pending' AND i.archived_at='' AND i.rework_count=?
        AND src.channel_type='roadmap' AND dst.channel_type='roadmap'
        AND m.mcp_session_id=? AND m.status<>'offline'
        AND NOT EXISTS(SELECT 1 FROM rooms r WHERE r.slug IN (src.slug,dst.slug,project.slug)
            AND (r.paused OR r.archived OR (r.max_auto_turns>0 AND r.auto_turns_used>=r.max_auto_turns)))
        AND NOT EXISTS(SELECT 1 FROM roadmap_routes WHERE (source_id=i.id AND round=i.rework_count) OR target_id=i.id)
        AND NOT EXISTS(SELECT 1 FROM roadmap_task_links WHERE item_id=i.id AND round=i.rework_count)
        AND NOT EXISTS(SELECT 1 FROM roadmap_messages WHERE item_id=i.id)`,
		p.TodoRoom, p.Room, p.MemberID, p.SourceRoom, p.Item, p.Round, session).Scan(&stamp)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if err != nil || parseTime(stamp).IsZero() || !parseTime(stamp).Equal(parseTime(p.ExpectedUpdatedAt)) {
		return "", badInput("Check the source revision, existing routes, channel holds and current session.")
	}
	return name, nil
}

// Check the source and destination together without loading the Todo history on every idle poll.
func (s *Store) CheckPrepared(ctx context.Context, p domain.PreparedWork, session string) (pending string, full bool, err error) {
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	if _, err = verifyWorkBrief(ctx, tx, p, session); err != nil {
		return "", false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT id FROM roadmap_items
		WHERE room_slug=? AND archived_at='' AND status<>'done'
		ORDER BY position, id LIMIT 1`, p.TodoRoom).Scan(&pending)
	if !errors.Is(err, sql.ErrNoRows) {
		return pending, false, err
	}
	var count int
	err = tx.QueryRowContext(ctx, "SELECT count(*) FROM roadmap_items WHERE room_slug=?", p.TodoRoom).Scan(&count)
	return "", count >= domain.MaxRoadmapItems, err
}

func (s *Store) PrepareWork(ctx context.Context, p domain.PreparedWork, session string) (string, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if _, err = verifyWorkBrief(ctx, tx, p, session); err != nil {
		return "", err
	}
	a := domain.Scope(ctx)
	var id, prior string
	err = tx.QueryRowContext(ctx, "SELECT plan_id,brief FROM prepared_work WHERE source_id=? AND round=? AND access_id=?", p.Item, p.Round, a.ID).Scan(&id, &prior)
	if err == nil {
		// An exact retry keeps the most recent ID, including a deliberate reassignment.
		var saved domain.PreparedWork
		if err = json.Unmarshal([]byte(prior), &saved); err != nil {
			return "", err
		}
		p.PlanID, p.Held, p.OwnerHeld = id, saved.Held, saved.OwnerHeld
		raw, err := json.Marshal(p)
		if err != nil {
			return "", err
		}
		if string(raw) != prior {
			return "", badInput("A brief already exists for this round. Withdraw it before changing scope.")
		}
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	var retired bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM withdrawn_work WHERE source_id=? AND round=?)", p.Item, p.Round).Scan(&retired); err != nil {
		return "", err
	}
	if retired {
		p.PlanID = "plan_" + domain.KeyHash(domain.NewID("plan") + "\n" + p.PlanID)[:32]
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO prepared_work(plan_id,access_id,project,source_id,round,todo_room,brief)
        VALUES(?,?,?,?,?,?,?) ON CONFLICT(source_id,round) DO NOTHING`, p.PlanID, a.ID, p.Room, p.Item, p.Round, p.TodoRoom, string(raw))
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", badInput("A brief already exists for this round. Withdraw it before changing scope.")
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return p.PlanID, nil
}

func (s *Store) WorkPlans(ctx context.Context, project string) ([]domain.PreparedWork, error) {
	a := domain.Scope(ctx)
	if a == nil || !a.May(domain.WorkPlan) || !a.May(domain.WorkDispatch) || !a.Writable[project] {
		return nil, nil
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT brief FROM prepared_work WHERE access_id=? AND project=? ORDER BY rowid`, a.ID, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var plans []domain.PreparedWork
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var plan domain.PreparedWork
		if err = json.Unmarshal([]byte(raw), &plan); err != nil {
			return nil, err
		}
		if plan.MemberID == a.Seats[project] && a.Writable[plan.SourceRoom] && a.Writable[plan.TodoRoom] {
			plans = append(plans, plan)
		}
	}
	return plans, rows.Err()
}

// Keep access checks, the exact board revision and the edited plan in one transaction.
func (s *Store) editPlannerBrief(ctx context.Context, project, session, previous string,
	edit func(*sql.Tx, *domain.PreparedWork, json.RawMessage, int64, map[string][]string) (string, error)) (string, error) {
	a := domain.Scope(ctx)
	if a == nil || !a.May(domain.WorkPlan) || !a.May(domain.WorkDispatch) || !a.Writable[project] || previous == "" {
		return "", badInput("Select your own prepared delivery and a single change.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var raw, board string
	var revision int64
	err = tx.QueryRowContext(ctx, `SELECT p.brief, c.board, c.revision FROM prepared_work p
 JOIN company_rooms c ON c.room_slug=p.project
 WHERE p.project=? AND p.plan_id=? AND p.access_id=?`, project, previous, a.ID).Scan(&raw, &board, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return "", badInput("Plan changed or already dispatched. Refresh your plans.")
	}
	if err != nil {
		return "", err
	}
	var p domain.PreparedWork
	if err = json.Unmarshal([]byte(raw), &p); err != nil {
		return "", err
	}
	if p.PlanID != previous || p.Room != project || p.MemberID != a.Seats[project] || !a.Writable[p.SourceRoom] || !a.Writable[p.TodoRoom] {
		return "", badInput("Refresh your plans and checklist permissions.")
	}
	if _, err = verifyWorkBrief(ctx, tx, p, session); err != nil {
		return "", err
	}
	seats, err := companySeats(ctx, tx, project)
	if err != nil {
		return "", err
	}
	if roles := seats.work[p.MemberID]; !slices.Contains(roles, domain.WorkPlan) || !slices.Contains(roles, domain.WorkDispatch) {
		return "", badInput("The planner's work roles changed.")
	}
	change, err := edit(tx, &p, json.RawMessage(board), revision, seats.work)
	if err != nil {
		return "", err
	}
	if err = savePlanEdit(ctx, tx, &p, raw, change); err != nil {
		return "", err
	}
	return p.PlanID, nil
}

func (s *Store) EditWorkPlan(ctx context.Context, project, session, previous, worker string, hold *bool,
	check func(domain.PreparedWork, json.RawMessage, domain.Member, map[string][]string) error) (string, error) {
	if (worker == "") == (hold == nil) {
		return "", badInput("Select a single change.")
	}
	return s.editPlannerBrief(ctx, project, session, previous, func(tx *sql.Tx, p *domain.PreparedWork, board json.RawMessage, _ int64, roles map[string][]string) (string, error) {
		var member domain.Member
		var err error
		change := worker
		if hold != nil {
			if p.Held == *hold {
				return "", badInput("The plan is already in that state. Refresh your plans.")
			}
			p.Held = *hold
			change = "resume"
			if p.Held {
				change = "hold"
			}
		} else {
			member, err = scanMember(tx.QueryRowContext(ctx, "SELECT "+memberSelectCols+" FROM members WHERE room_slug=? AND member_id=?", project, worker))
			if errors.Is(err, sql.ErrNoRows) {
				return "", badInput("Select a current employee in this department.")
			}
			if err != nil {
				return "", err
			}
			if p.Worker == worker {
				return "", badInput("Choose a different employee.")
			}
			p.Worker = worker
		}
		return change, check(*p, board, member, roles)
	})
}

// Keep the saved scope. Only approved successor IDs and the current goal may change.
func (s *Store) ConfirmPlanGoal(ctx context.Context, session string, reviewed domain.SavedBrief, changes []domain.PlanInputChange,
	check func(domain.PreparedWork, json.RawMessage, int, []domain.PlanInputChange) ([]string, error)) (string, error) {
	return s.editPlannerBrief(ctx, reviewed.Brief.Room, session, reviewed.PlanID, func(_ *sql.Tx, p *domain.PreparedWork, board json.RawMessage, revision int64, _ map[string][]string) (string, error) {
		if !reflect.DeepEqual(p.Snapshot(revision, reviewed.CurrentGoal), reviewed) {
			return "", badInput("The plan or board changed. Read the saved brief again.")
		}
		inputs, err := check(*p, board, reviewed.CurrentGoal, changes)
		if err != nil {
			return "", err
		}
		p.DependsOn = inputs
		p.GoalVersion = reviewed.CurrentGoal
		change := "goal:" + strconv.Itoa(p.GoalVersion)
		if len(changes) > 0 {
			change += ":inputs:" + strings.Join(p.DependsOn, ",")
		}
		return change, nil
	})
}

func (s *Store) ReplacePlanInput(ctx context.Context, project, session, previous, retired, replacement string, revision int64,
	check func(domain.PreparedWork, json.RawMessage, string, string) error) (string, error) {
	return s.editPlannerBrief(ctx, project, session, previous, func(_ *sql.Tx, p *domain.PreparedWork, board json.RawMessage, current int64, _ map[string][]string) (string, error) {
		if revision < 1 || revision != current {
			return "", companyConflict()
		}
		i := slices.Index(p.DependsOn, retired)
		if retired == "" || replacement == "" || i < 0 || slices.Contains(p.DependsOn, replacement) {
			return "", badInput("Choose a retired prerequisite and its distinct replacement.")
		}
		if err := check(*p, board, retired, replacement); err != nil {
			return "", err
		}
		p.DependsOn[i] = replacement
		slices.Sort(p.DependsOn)
		return "input:" + retired + ":" + replacement, nil
	})
}

// The local owner can redirect work without borrowing the planner's session.
// The next dispatch still requires the planner to have live access.
func (s *Store) ReassignOwnerPlan(ctx context.Context, project string, row domain.PlanSummary, worker string, revision int64,
	check func(domain.PreparedWork, json.RawMessage, domain.Member, map[string][]string) error) error {
	if domain.Scope(ctx) != nil || worker == "" || row.Worker == worker || row.PlanID == "" || revision <= 0 {
		return badInput("Choose a different employee for the current plan.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw, board, stamp string
	err = tx.QueryRowContext(ctx, `SELECT p.brief,c.board,i.updated_at FROM prepared_work p
 JOIN company_rooms c ON c.room_slug=p.project
 JOIN rooms r ON r.slug=p.project
 JOIN roadmap_items i ON i.id=p.source_id
 JOIN rooms dst ON dst.slug=p.todo_room AND dst.server_id=r.server_id
 JOIN rooms src ON src.slug=i.room_slug AND src.server_id=r.server_id
 JOIN workspace_access a ON a.id=p.access_id AND a.server_id=r.server_id
 WHERE p.project=? AND p.plan_id=? AND c.revision=? AND i.title=? AND dst.title=?
 AND i.status='pending' AND i.archived_at='' AND i.rework_count=p.round
 AND src.channel_type='roadmap' AND dst.channel_type='roadmap'
 AND NOT EXISTS (SELECT 1 FROM rooms x WHERE x.slug IN (p.project,p.todo_room,i.room_slug)
  AND (x.paused OR x.archived OR (x.max_auto_turns>0 AND x.auto_turns_used>=x.max_auto_turns)))
 AND NOT EXISTS(SELECT 1 FROM roadmap_routes WHERE (source_id=i.id AND round=i.rework_count) OR target_id=i.id)
 AND NOT EXISTS(SELECT 1 FROM roadmap_task_links WHERE item_id=i.id AND round=i.rework_count)
 AND NOT EXISTS(SELECT 1 FROM roadmap_messages WHERE item_id=i.id)
 AND (SELECT COUNT(*) FROM workspace_seats s JOIN rooms y ON y.slug=s.room_slug AND y.server_id=a.server_id
  JOIN members m ON m.member_id=s.member_id AND m.room_slug=y.slug
  WHERE s.access_id=a.id AND s.room_slug IN (p.project,p.todo_room,i.room_slug) AND m.removed=0 AND m.muted=0
  AND (s.room_slug<>p.project OR s.member_id=json_extract(p.brief,'$.member_id'))
  AND (y.min_role='worker' OR (y.min_role='lead' AND a.role='lead')))=3`,
		project, row.PlanID, revision, row.SourceTitle, row.TodoTitle).Scan(&raw, &board, &stamp)
	if errors.Is(err, sql.ErrNoRows) {
		return companyConflict()
	}
	if err != nil {
		return err
	}
	var p domain.PreparedWork
	if err = json.Unmarshal([]byte(raw), &p); err != nil {
		return err
	}
	if p.Room != project || p.PlanID != row.PlanID || p.Worker != row.Worker || !parseTime(stamp).Equal(parseTime(p.ExpectedUpdatedAt)) {
		return companyConflict()
	}
	seats, err := companySeats(ctx, tx, project)
	if err != nil {
		return err
	}
	if roles := seats.work[p.MemberID]; !slices.Contains(roles, domain.WorkPlan) || !slices.Contains(roles, domain.WorkDispatch) {
		return badInput("The lead's work roles changed.")
	}
	member, err := scanMember(tx.QueryRowContext(ctx, "SELECT "+memberSelectCols+" FROM members WHERE room_slug=? AND member_id=?", project, worker))
	if errors.Is(err, sql.ErrNoRows) {
		return badInput("Select a current employee.")
	}
	if err != nil {
		return err
	}
	p.Worker = worker
	if err = check(p, json.RawMessage(board), member, seats.work); err != nil {
		return err
	}
	return savePlanEdit(ctx, tx, &p, raw, "owner-worker:"+worker)
}

// The owner's pause is independent of the planner's hold, connection and work permissions.
func (s *Store) SetOwnerPlanHold(ctx context.Context, project string, row domain.PlanSummary, hold bool) error {
	id := row.PlanID
	if domain.Scope(ctx) != nil || id == "" {
		return badInput("Select a plan from the owner's board.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT p.brief FROM prepared_work p JOIN rooms r ON r.slug=p.project
 JOIN roadmap_items i ON i.id=p.source_id JOIN rooms dst ON dst.slug=p.todo_room
 WHERE p.project=? AND p.plan_id=? AND r.archived=0 AND i.title=? AND dst.title=?`, project, id, row.SourceTitle, row.TodoTitle).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return companyConflict()
	}
	if err != nil {
		return err
	}
	var p domain.PreparedWork
	if err = json.Unmarshal([]byte(raw), &p); err != nil {
		return err
	}
	if p.Room != project || p.PlanID != id || p.OwnerHeld == hold {
		return companyConflict()
	}
	p.OwnerHeld = hold
	change := "owner-resume"
	if hold {
		change = "owner-hold"
	}
	return savePlanEdit(ctx, tx, &p, raw, change)
}

func savePlanEdit(ctx context.Context, tx *sql.Tx, p *domain.PreparedWork, raw, change string) error {
	// Chain the new ID to the prior version so changing back cannot revive an old action.
	previous := p.PlanID
	p.PlanID = "plan_" + domain.KeyHash(previous + "\n" + change)[:32]
	updated, err := json.Marshal(p)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE prepared_work SET plan_id=?,brief=? WHERE plan_id=? AND project=? AND brief=?`, p.PlanID, string(updated), previous, p.Room, raw)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return companyConflict()
	}
	return tx.Commit()
}

func (s *Store) WithdrawWorkPlan(ctx context.Context, project, id string) error {
	a := domain.Scope(ctx)
	if a == nil || !a.Writable[project] || strings.TrimSpace(id) == "" {
		return badInput("Select your own plan.")
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ownerHeld bool
	err = tx.QueryRowContext(ctx, `SELECT coalesce(json_extract(brief,'$.owner_held'),0) FROM prepared_work WHERE plan_id=? AND project=? AND access_id=?`, id, project, a.ID).Scan(&ownerHeld)
	if errors.Is(err, sql.ErrNoRows) {
		return badInput("Refresh the list of prepared work.")
	}
	if err != nil {
		return err
	}
	if ownerHeld {
		return badInput("The owner must release this pause before withdrawal.")
	}
	// Recreating identical work must not revive a stale withdrawal or reassignment.
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO withdrawn_work(source_id,round)
 SELECT source_id,round FROM prepared_work WHERE plan_id=? AND project=? AND access_id=?`, id, project, a.ID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM prepared_work WHERE plan_id=? AND project=? AND access_id=?`, id, project, a.ID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return badInput("Refresh the list of prepared work.")
	}
	return tx.Commit()
}

// This runs inside the existing Work event transaction, after policy and roster checks.
func commitContinuation(ctx context.Context, tx *sql.Tx, slug string, c *domain.CompanyCommit) error {
	p := *c.Source.Prepared
	if p.Held || p.OwnerHeld || p.Room != slug || c.MemberBoard || c.Runner || c.Source.Room != p.TodoRoom {
		return companyConflict()
	}
	actor, err := verifyWorkBrief(ctx, tx, p, c.Session)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM prepared_work WHERE plan_id=? AND access_id=? AND project=? AND brief=?`,
		p.PlanID, domain.Scope(ctx).ID, slug, string(raw))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return badInput("The plan was already used or withdrawn.")
	}
	var pending bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM roadmap_items WHERE room_slug=? AND status<>'done' AND archived_at='')`, p.TodoRoom).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return badInput("Finish the existing Todo list first.")
	}
	change := domain.RoadmapChange{Op: "route", ID: p.Item, TargetRoom: p.TodoRoom, ExpectedUpdatedAt: &p.ExpectedUpdatedAt,
		Title: &p.Title, Details: &p.Details, Acceptance: p.Acceptance}
	if err = routeRoadmap(ctx, tx, p.SourceRoom, actor, formatTime(time.Now().UTC()), change); err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, `SELECT target_id FROM roadmap_routes WHERE source_id=? AND target_room=? AND round=?`, p.Item, p.TodoRoom, p.Round).Scan(&c.Source.Item); err != nil {
		return err
	}
	c.ChangedRoadmaps = append(c.ChangedRoadmaps, p.SourceRoom)
	return nil
}

type WorkPlanPreview struct {
	Plan        domain.PreparedWork
	Reason      string
	SourceTitle string
	TodoTitle   string
	PendingTodo string
}

// The owner sees the project queue. A planner sees only their own plans while all three seats remain valid.
func (s *Store) VisibleWorkPlans(ctx context.Context, project string, revision int64) ([]WorkPlanPreview, error) {
	a := domain.Scope(ctx)
	if a != nil && (!a.May(domain.WorkPlan) || !a.May(domain.WorkDispatch) || !a.Writable[project]) {
		return nil, domain.NewError(domain.ErrPermissionDenied, "Only a responsible lead can view upcoming work.", "")
	}
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	filter := ""
	params := []any{project, revision}
	if a != nil {
		filter = " AND p.access_id=?"
		params = append(params, a.ID)
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.brief, p.access_id, a.role, i.updated_at, i.title, dst.title,
       i.status<>'pending' OR i.archived_at<>'' OR i.rework_count<>p.round
       OR EXISTS(SELECT 1 FROM roadmap_messages WHERE item_id=p.source_id)
       OR EXISTS(SELECT 1 FROM roadmap_task_links WHERE item_id=p.source_id AND round=p.round)
       OR EXISTS(SELECT 1 FROM roadmap_routes WHERE (source_id=p.source_id AND round=p.round) OR target_id=p.source_id),
       COALESCE((SELECT id FROM roadmap_items WHERE room_slug=p.todo_room AND archived_at='' AND status<>'done'
         ORDER BY position, id LIMIT 1),''),
       (SELECT count(*) FROM roadmap_items WHERE room_slug=p.todo_room),
       EXISTS(SELECT 1 FROM rooms c WHERE c.slug IN (i.room_slug,p.todo_room) AND
        (c.paused OR c.archived OR c.channel_type<>'roadmap' OR (c.max_auto_turns>0 AND c.auto_turns_used>=c.max_auto_turns))),
       (SELECT count(*) FROM workspace_seats x JOIN rooms r ON r.slug=x.room_slug AND r.server_id=a.server_id
         JOIN members m ON m.member_id=x.member_id AND m.room_slug=r.slug
         WHERE x.access_id=a.id AND x.room_slug IN (i.room_slug,p.todo_room,p.project)
         AND (x.room_slug<>p.project OR x.member_id=json_extract(p.brief,'$.member_id'))
         AND m.removed=0 AND m.muted=0 AND r.archived=0 AND (r.min_role='worker' OR (r.min_role='lead' AND a.role='lead')))
       FROM prepared_work p JOIN roadmap_items i ON p.source_id=i.id
       JOIN rooms dst ON dst.slug=p.todo_room
       JOIN workspace_access a ON p.access_id=a.id
       JOIN rooms r ON r.slug=p.project AND r.server_id=a.server_id AND r.archived=0
       WHERE p.project=? AND EXISTS(SELECT 1 FROM company_rooms c WHERE c.room_slug=p.project AND c.revision=?)`+filter+" ORDER BY p.rowid", params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkPlanPreview
	for rows.Next() {
		var raw, accessID, role, stamp, sourceTitle, todoTitle string
		var changed, held bool
		var pending string
		var size, grants int
		if err = rows.Scan(&raw, &accessID, &role, &stamp, &sourceTitle, &todoTitle, &changed, &pending, &size, &held, &grants); err != nil {
			return nil, err
		}
		var p domain.PreparedWork
		if err = json.Unmarshal([]byte(raw), &p); err != nil {
			return nil, err
		}
		if a != nil && (grants != 3 || a.Role != role || a.ID != accessID || p.MemberID != a.Seats[project] ||
			!a.Writable[p.SourceRoom] || !a.Writable[p.TodoRoom]) {
			continue
		}
		row := WorkPlanPreview{Plan: p, SourceTitle: sourceTitle, TodoTitle: todoTitle}
		switch {
		case grants != 3:
			row.Reason = "planner_access"
		case held:
			row.Reason = "checklist_held"
		case changed || !parseTime(stamp).Equal(parseTime(p.ExpectedUpdatedAt)):
			row.Reason = "source_changed"
		case pending != "":
			row.Reason = "todo_pending"
			row.PendingTodo = pending
		case size >= domain.MaxRoadmapItems:
			row.Reason = "todo_full"
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// Exclude already delegated rounds even when the caller cannot see their destination.
func (s *Store) PlanCandidates(ctx context.Context, slug, item, updatedAt string) ([]domain.PlanCandidate, error) {
	a := domain.Scope(ctx)
	if a == nil || !a.May(domain.WorkPlan) || !a.Writable[slug] {
		return nil, nil
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT i.id,i.title,i.updated_at,i.details FROM roadmap_items i
        WHERE room_slug=? AND status='pending' AND archived_at=''
        AND (?='' OR i.id=?) AND (?='' OR i.updated_at=?)
        AND EXISTS(SELECT 1 FROM rooms r WHERE r.slug=i.room_slug AND r.server_id=? AND r.channel_type='roadmap'
            AND r.archived=0 AND r.paused=0 AND (r.max_auto_turns=0 OR r.auto_turns_used<r.max_auto_turns))
        AND NOT EXISTS(SELECT 1 FROM roadmap_routes WHERE (source_id=i.id AND round=i.rework_count) OR target_id=i.id)
        AND NOT EXISTS(SELECT 1 FROM roadmap_task_links WHERE item_id=i.id AND round=i.rework_count)
        AND NOT EXISTS(SELECT 1 FROM prepared_work WHERE source_id=i.id AND round=i.rework_count)
        AND NOT EXISTS(SELECT 1 FROM roadmap_messages WHERE item_id=i.id)
        ORDER BY position, id`, slug, item, item, updatedAt, updatedAt, a.ServerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PlanCandidate
	for rows.Next() {
		candidate := domain.PlanCandidate{Room: slug, NeedsScope: true}
		var details string
		if err = rows.Scan(&candidate.Item, &candidate.Title, &candidate.UpdatedAt, &details); err != nil {
			return nil, err
		}
		steps, structured := domain.DeliverySteps(details)
		if structured && len(steps) == 0 {
			continue
		}
		candidate.Steps = steps[:min(3, len(steps))]
		candidate.Remaining = len(steps) - len(candidate.Steps)
		out = append(out, candidate)
		if len(out) == 4 {
			break
		}
	}
	return out, rows.Err()
}
