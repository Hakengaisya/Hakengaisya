package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const projectViewSchema = `
CREATE TABLE IF NOT EXISTS project_views(
    id TEXT PRIMARY KEY,
    server_id TEXT NOT NULL REFERENCES workspace_servers(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    revision INTEGER NOT NULL,
    UNIQUE(server_id,name COLLATE NOCASE)
);
CREATE TABLE IF NOT EXISTS project_channels(
    project_id TEXT NOT NULL REFERENCES project_views(id) ON DELETE CASCADE,
    room_slug TEXT NOT NULL REFERENCES rooms(slug) ON DELETE CASCADE,
    PRIMARY KEY(project_id,room_slug)
);
CREATE INDEX IF NOT EXISTS projects_by_room ON project_channels(room_slug);
`

func projectConflict() error {
	return domain.NewError(domain.ErrRoomMismatch, "The project view changed. Refresh and reopen the editor.", "")
}

func (s *Store) SaveProjectView(ctx context.Context, id string, in domain.ProjectViewInput) (domain.ProjectView, error) {
	var empty domain.ProjectView
	if domain.Scope(ctx) != nil {
		return empty, domain.NewError(domain.ErrPermissionDenied, "Only the owner can edit project views.", "")
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return empty, badInput("Use a project name of 1 to 80 characters on one line.")
	}
	if len(in.Rooms) == 0 || len(in.Rooms) > 500 {
		return empty, badInput("Select between 1 and 500 channels.")
	}
	slugs := slices.Clone(in.Rooms)
	slices.Sort(slugs)
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	for i, slug := range slugs {
		if slug == "" || i > 0 && slug == slugs[i-1] {
			return empty, badInput("Select each project channel once.")
		}
		var valid bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM rooms r WHERE slug=? AND server_id=? AND archived=0
          AND channel_type NOT IN ('roadmap','announcement') AND NOT EXISTS(SELECT 1 FROM company_feeds WHERE destination=r.slug))`, slug, in.ServerID).Scan(&valid)
		if err != nil {
			return empty, err
		}
		if !valid {
			return empty, badInput("Select active Work channels on this server.")
		}
	}
	var duplicate bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_views WHERE server_id=? AND name=? COLLATE NOCASE AND id<>?)`, in.ServerID, name, id).Scan(&duplicate); err != nil {
		return empty, err
	}
	if duplicate {
		return empty, badInput("Choose another project name on this server.")
	}
	if id == "" {
		if in.Revision != 0 {
			return empty, projectConflict()
		}
		id = domain.NewID("project")
		if _, err = tx.ExecContext(ctx, "INSERT INTO project_views(id,server_id,name,revision) VALUES (?,?,?,1)", id, in.ServerID, name); err != nil {
			return empty, err
		}
	} else {
		var current int64
		err = tx.QueryRowContext(ctx, "SELECT revision FROM project_views WHERE id=? AND server_id=?", id, in.ServerID).Scan(&current)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return empty, err
		}
		if err != nil || current != in.Revision {
			return empty, projectConflict()
		}
		if _, err = tx.ExecContext(ctx, "UPDATE project_views SET name=?,revision=revision+1 WHERE id=?", name, id); err != nil {
			return empty, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM project_channels WHERE project_id=?", id); err != nil {
			return empty, err
		}
	}
	for _, slug := range slugs {
		if _, err = tx.ExecContext(ctx, "INSERT INTO project_channels(project_id,room_slug) VALUES(?,?)", id, slug); err != nil {
			return empty, err
		}
	}
	if err = tx.Commit(); err != nil {
		return empty, err
	}
	return domain.ProjectView{ID: id, Name: name, ServerID: in.ServerID, Revision: in.Revision + 1, Rooms: slugs}, nil
}

// Filter memberships before returning names. A viewer never receives hidden totals or the edit revision.
func (s *Store) ProjectViews(ctx context.Context, serverID string) ([]domain.ProjectView, error) {
	return projectViews(ctx, s.reader, serverID)
}

func projectViews(ctx context.Context, reader roadmapQueryer, serverID string) ([]domain.ProjectView, error) {
	a := domain.Scope(ctx)
	if a != nil && a.ServerID != serverID {
		return nil, domain.NewError(domain.ErrPermissionDenied, "Select an accessible server.", "")
	}
	rows, err := reader.QueryContext(ctx, `SELECT v.id,v.name,v.revision,COALESCE(r.slug,''),COALESCE(r.min_role,'')
        FROM project_views v LEFT JOIN project_channels c ON v.id=c.project_id
        LEFT JOIN rooms r ON r.slug=c.room_slug AND r.server_id=v.server_id AND r.archived=0
          AND r.channel_type NOT IN ('announcement','roadmap') AND NOT EXISTS(SELECT 1 FROM company_feeds WHERE destination=r.slug)
        WHERE v.server_id=? ORDER BY v.name COLLATE NOCASE,v.id,r.slug`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ProjectView{}
	for rows.Next() {
		p := domain.ProjectView{ServerID: serverID, Rooms: []string{}}
		r := domain.Room{ServerID: serverID}
		if err = rows.Scan(&p.ID, &p.Name, &p.Revision, &r.Slug, &r.MinRole); err != nil {
			return nil, err
		}
		if a != nil {
			if r.Slug == "" || !a.Allows(r) {
				continue
			}
			p.Revision = 0
		}
		if len(out) == 0 || out[len(out)-1].ID != p.ID {
			out = append(out, p)
		}
		if r.Slug != "" {
			last := &out[len(out)-1]
			last.Rooms = append(last.Rooms, r.Slug)
		}
	}
	return out, rows.Err()
}
