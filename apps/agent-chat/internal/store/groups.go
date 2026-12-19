package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const groupSchema = `
CREATE TABLE IF NOT EXISTS workspace_groups (
 id TEXT PRIMARY KEY, server_id TEXT NOT NULL REFERENCES workspace_servers(id),
 name TEXT NOT NULL COLLATE NOCASE, color TEXT NOT NULL,
 repository TEXT NOT NULL, branch TEXT NOT NULL, revision INTEGER NOT NULL,
 archive_channels INTEGER NOT NULL DEFAULT 0,
 wake TEXT NOT NULL DEFAULT '',
 speech TEXT NOT NULL DEFAULT '',
 work_json TEXT NOT NULL DEFAULT '',
 UNIQUE(server_id, name)
);
CREATE TABLE IF NOT EXISTS workspace_group_access (
 group_id TEXT NOT NULL REFERENCES workspace_groups(id) ON DELETE CASCADE,
 access_id TEXT NOT NULL REFERENCES workspace_access(id) ON DELETE CASCADE,
 PRIMARY KEY(group_id,access_id)
);
CREATE INDEX IF NOT EXISTS workspace_groups_by_access ON workspace_group_access(access_id);
CREATE TABLE IF NOT EXISTS workspace_github_rules (
 group_id TEXT PRIMARY KEY REFERENCES workspace_groups(id) ON DELETE CASCADE,
 rules_json TEXT NOT NULL
);
`

func migrateGroupSettings(ctx context.Context, db *sql.DB) error {
	cols, err := tableColumns(ctx, db, "workspace_groups")
	if err != nil {
		return err
	}
	for _, add := range []struct{ name, ddl string }{
		{"archive_channels", "ALTER TABLE workspace_groups ADD COLUMN archive_channels INTEGER NOT NULL DEFAULT 0"},
		{"wake", "ALTER TABLE workspace_groups ADD COLUMN wake TEXT NOT NULL DEFAULT ''"},
		{"speech", "ALTER TABLE workspace_groups ADD COLUMN speech TEXT NOT NULL DEFAULT ''"},
		{"work_json", "ALTER TABLE workspace_groups ADD COLUMN work_json TEXT NOT NULL DEFAULT ''"},
	} {
		if !cols[add.name] {
			if _, err = db.ExecContext(ctx, add.ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) InvitationGroups(ctx context.Context) ([]domain.AccessGroup, error) {
	a := domain.Scope(ctx)
	if a == nil {
		return nil, nil
	}
	return s.accessGroups(ctx, a)
}

func (s *Store) accessGroups(ctx context.Context, a *domain.Access) ([]domain.AccessGroup, error) {
	query := `SELECT g.id,g.server_id,g.name,g.color,g.repository,g.branch,g.revision,x.access_id,coalesce(gr.rules_json,'[]'),g.archive_channels,g.wake,g.speech,g.work_json
 FROM workspace_groups g LEFT JOIN workspace_group_access x ON g.id=x.group_id LEFT JOIN workspace_github_rules gr ON gr.group_id=g.id`
	var args []any
	if a != nil {
		query += " WHERE x.access_id=? AND g.server_id=?"
		args = []any{a.ID, a.ServerID}
	}
	rows, err := s.reader.QueryContext(ctx, query+" ORDER BY g.server_id,g.name,x.access_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var groups []domain.AccessGroup
	for rows.Next() {
		var g domain.AccessGroup
		var target domain.PushTarget
		var raw, work string
		var id sql.NullString
		if err := rows.Scan(&g.ID, &g.ServerID, &g.Name, &g.Color, &target.Repository, &target.Branch, &g.Revision, &id, &raw, &g.ArchiveChannels, &g.Wake, &g.Speech, &work); err != nil {
			return nil, err
		}
		if work != "" {
			var set []string
			if err := json.Unmarshal([]byte(work), &set); err != nil {
				return nil, err
			}
			g.Work = &set
		}
		if len(groups) == 0 || groups[len(groups)-1].ID != g.ID {
			if err := json.Unmarshal([]byte(raw), &g.GitHub); err != nil {
				return nil, err
			}
			if target.Repository != "" {
				g.GitPush = &target
			}
			groups = append(groups, g)
		}
		if a == nil && id.Valid {
			last := &groups[len(groups)-1]
			last.AccessIDs = append(last.AccessIDs, id.String)
		}
	}
	return groups, rows.Err()
}

// groupWork returns the work-role sets of the groups each invitation belongs to, keyed by
// invitation ID; groups that leave work roles unset are skipped.
func groupWork(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, digest string) (map[string][][]string, error) {
	query := `SELECT x.access_id, g.work_json FROM workspace_group_access x
 JOIN workspace_access a ON a.id = x.access_id
 JOIN workspace_groups g ON g.id = x.group_id AND g.server_id = a.server_id
 WHERE g.work_json != ''`
	var args []any
	if digest != "" {
		query += " AND a.digest = ?"
		args = append(args, digest)
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("load group work roles: %w", err)
	}
	defer rows.Close()
	sets := map[string][][]string{}
	for rows.Next() {
		var access, raw string
		if err := rows.Scan(&access, &raw); err != nil {
			return nil, err
		}
		var set []string
		if err := json.Unmarshal([]byte(raw), &set); err != nil {
			return nil, err
		}
		sets[access] = append(sets[access], set)
	}
	return sets, rows.Err()
}

// Editing a role or channel must never rewrite unrelated group memberships.
func changeGroups(ctx context.Context, tx *sql.Tx, accessID string, in domain.Access) error {
	seen := map[string]bool{}
	for _, c := range in.GroupChanges {
		if seen[c.ID] {
			return badInput("Select each group once.")
		}
		seen[c.ID] = true
		r, err := tx.ExecContext(ctx, "UPDATE workspace_groups SET revision=revision+1 WHERE id=? AND server_id=? AND revision=?", c.ID, in.ServerID, c.Revision)
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil || n != 1 {
			return staleGroup()
		}
		query := "DELETE FROM workspace_group_access WHERE group_id=? AND access_id=?"
		if c.Assign {
			query = "INSERT OR IGNORE INTO workspace_group_access(group_id,access_id) VALUES(?,?)"
		}
		res, err := tx.ExecContext(ctx, query, c.ID, accessID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return staleGroup()
		}
	}
	return nil
}

func staleGroup() error {
	return domain.NewError(domain.ErrGroupConflict, "This group has changed. Reopen it before saving.", "")
}

func (s *Store) SaveGroup(ctx context.Context, id string, g domain.AccessGroup, remove bool) (domain.AccessGroup, error) {
	if domain.Scope(ctx) != nil {
		return g, badInput("Only the owner can manage groups.")
	}
	if !remove {
		if err := g.Validate(); err != nil {
			return g, err
		}
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return g, err
	}
	defer tx.Rollback()
	if id != "" {
		var server string
		var rev int64
		err = tx.QueryRowContext(ctx, "SELECT server_id,revision FROM workspace_groups WHERE id=?", id).Scan(&server, &rev)
		if errors.Is(err, sql.ErrNoRows) {
			return g, staleGroup()
		}
		if err != nil {
			return g, err
		}
		if rev != g.Revision || server != g.ServerID {
			return g, staleGroup()
		}
		if remove {
			if _, err = tx.ExecContext(ctx, "UPDATE rooms SET duty_group='' WHERE duty_group=?", id); err != nil {
				return g, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM workspace_groups WHERE id=?", id); err != nil {
				return g, err
			}
			return domain.AccessGroup{}, tx.Commit()
		}
	} else if remove || g.Revision != 0 {
		return g, staleGroup()
	}
	var ok, duplicate bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_servers WHERE id=?),
 EXISTS(SELECT 1 FROM workspace_groups WHERE server_id=? AND name=? AND id<>?)`, g.ServerID, g.ServerID, g.Name, id).Scan(&ok, &duplicate)
	if err != nil {
		return g, err
	}
	if !ok {
		return g, badInput("Unknown server.")
	}
	if duplicate {
		return g, badInput("Choose a different group name for this server.")
	}
	var target domain.PushTarget
	if g.GitPush != nil {
		target = *g.GitPush
	}
	work := ""
	if g.Work != nil {
		encoded, err := json.Marshal(*g.Work)
		if err != nil {
			return g, err
		}
		work = string(encoded)
	}
	g.Revision++
	if id == "" {
		id = domain.NewID("group")
		_, err = tx.ExecContext(ctx, `INSERT INTO workspace_groups(id,server_id,name,color,repository,branch,revision,archive_channels,wake,speech,work_json) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, id, g.ServerID, g.Name, g.Color, target.Repository, target.Branch, g.Revision, g.ArchiveChannels, g.Wake, g.Speech, work)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE workspace_groups SET name=?,color=?,repository=?,branch=?,revision=?,archive_channels=?,wake=?,speech=?,work_json=? WHERE id=?`, g.Name, g.Color, target.Repository, target.Branch, g.Revision, g.ArchiveChannels, g.Wake, g.Speech, work, id)
	}
	if err != nil {
		return g, err
	}
	g.ID = id
	if len(g.GitHub) == 0 {
		if _, err = tx.ExecContext(ctx, "DELETE FROM workspace_github_rules WHERE group_id=?", id); err != nil {
			return g, err
		}
	} else {
		encoded, err := json.Marshal(g.GitHub)
		if err != nil {
			return g, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO workspace_github_rules(group_id,rules_json) VALUES(?,?) ON CONFLICT(group_id) DO UPDATE SET rules_json=excluded.rules_json", id, string(encoded)); err != nil {
			return g, err
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM workspace_group_access WHERE group_id=?", id); err != nil {
		return g, err
	}
	for _, access := range g.AccessIDs {
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO workspace_group_access(group_id,access_id)
   SELECT ?,id FROM workspace_access WHERE id=? AND server_id=?`, id, access, g.ServerID)
		if err != nil {
			return g, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return g, badInput("Select each invitation once from this server.")
		}
	}
	return g, tx.Commit()
}

// Check the active session, invitation, seat and current grants in the same snapshot.
func (s *Store) CheckPush(ctx context.Context, slug, member, session string, target domain.PushTarget) (domain.PushPolicy, error) {
	result := domain.PushPolicy{PushTarget: target, FastForwardOnly: true, Groups: []domain.Tag{}}
	if err := target.Validate(); err != nil {
		return result, err
	}
	policy, err := s.CheckGitHub(ctx, slug, member, session, domain.GitHubOperation{Repository: target.Repository, Branch: target.Branch, Action: "push"})
	if err != nil {
		return result, err
	}
	result.Allowed = policy.Allowed
	for _, m := range policy.Groups {
		result.Groups = append(result.Groups, m.Tag)
	}
	return result, nil
}

func (s *Store) CheckGitHub(ctx context.Context, slug, member, session string, target domain.GitHubOperation) (domain.GitHubPolicy, error) {
	result := domain.GitHubPolicy{GitHubOperation: target, FastForwardOnly: target.Action == "push", Groups: []domain.GitHubMatch{}}
	if err := target.Validate(); err != nil {
		return result, err
	}
	a := domain.Scope(ctx)
	if a == nil || a.Seats[slug] != member || member == "" || session == "" {
		return result, badInput("Use your joined invitation.")
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT g.id,g.name,g.color,coalesce(g.repository,''),coalesce(g.branch,''),coalesce(g.revision,0),coalesce(gr.rules_json,'[]') FROM workspace_access a
 JOIN workspace_seats s ON s.access_id=a.id
 JOIN members m ON s.member_id=m.member_id AND s.room_slug=m.room_slug
 JOIN rooms r ON r.slug=s.room_slug AND r.server_id=a.server_id
 LEFT JOIN workspace_group_access x ON x.access_id=a.id
 LEFT JOIN workspace_groups g ON g.id=x.group_id AND g.server_id=a.server_id
 LEFT JOIN workspace_github_rules gr ON gr.group_id=g.id
 WHERE a.id=? AND a.digest=? AND s.room_slug=? AND s.member_id=? AND m.mcp_session_id=?
 AND m.is_human=0 AND m.removed=0 AND m.muted=0 AND m.status<>'offline' AND r.archived=0
 AND (r.min_role='worker' OR (r.min_role='lead' AND a.role='lead')) ORDER BY g.name`,
		a.ID, a.Digest, slug, member, session)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	current := false
	for rows.Next() {
		var id, name, color sql.NullString
		var raw string
		var g domain.AccessGroup
		var legacy domain.PushTarget
		if err = rows.Scan(&id, &name, &color, &legacy.Repository, &legacy.Branch, &g.Revision, &raw); err != nil {
			return result, err
		}
		current = true
		if !id.Valid {
			continue
		}
		g.Tag = domain.Tag{ID: id.String, Name: name.String, Color: color.String}
		if legacy.Repository != "" {
			g.GitPush = &legacy
		}
		if err = json.Unmarshal([]byte(raw), &g.GitHub); err != nil {
			return result, err
		}
		if g.GitPush != nil && len(g.GitHub) > 0 {
			continue
		}
		for _, rule := range g.Rules() {
			if rule.Matches(target) {
				result.Groups = append(result.Groups, domain.GitHubMatch{Tag: g.Tag, Revision: g.Revision, Scope: rule.Scope})
				break
			}
		}
	}
	if err = rows.Err(); err != nil {
		return result, err
	}
	if !current {
		return result, badInput("Rejoin using an active invitation.")
	}
	result.Allowed = len(result.Groups) > 0
	return result, nil
}
