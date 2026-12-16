package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// Resolve the root and attachment parent consistently even when Windows TEMP uses a different case.
func (s *Store) removalDirectory(slug string) (string, error) {
	root, err := filepath.Abs(s.AttachmentsDir())
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, slug)
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", badInput("Check the channel attachment directory before deletion.")
	}
	parent, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if filepath.Dir(resolved) != parent {
		return "", badInput("The channel attachment directory is outside the attachment root.")
	}
	return resolved, nil
}

func (s *Store) DeletionPreview(ctx context.Context, slug string) (domain.DeletionPreview, error) {
	if domain.Scope(ctx) != nil {
		return domain.DeletionPreview{}, domain.NewError(domain.ErrPermissionDenied, "Only the owner can delete channels.", "")
	}
	norm, err := domain.ValidateSlug(slug)
	if err != nil {
		return domain.DeletionPreview{}, err
	}
	return deletionPreview(ctx, s.reader, norm)
}

func deletionPreview(ctx context.Context, db historyReader, slug string) (domain.DeletionPreview, error) {
	var p domain.DeletionPreview
	var feed bool
	var revision, history, verdicts int64
	var lastChange, checklistChange, routeChange string
	err := db.QueryRowContext(ctx, `SELECT r.slug,r.title,r.server_id,r.created_at,r.latest_seq,r.history_revision,coalesce(b.revision,0),
 coalesce((SELECT max(max(m.edited_at,m.recalled_at)) FROM messages m WHERE m.room_slug=r.slug),''),
 coalesce((SELECT max(i.updated_at) FROM roadmap_items i WHERE i.room_slug=r.slug),''),
 (SELECT count(*) FROM messages m WHERE m.room_slug=r.slug),
 (SELECT count(*) FROM attachments a WHERE a.room_slug=r.slug),
 (SELECT count(*) FROM questions q WHERE q.room_slug=r.slug AND q.status='open'),
 (SELECT count(*) FROM json_each(b.board,'$.jobs')),
 (SELECT count(*) FROM json_each(b.board,'$.jobs') j WHERE json_extract(j.value,'$.state') NOT IN ('accepted','cancelled')),
 (SELECT count(*) FROM roadmap_items x WHERE x.room_slug=r.slug),
 coalesce((SELECT group_concat(target_id,',' ORDER BY target_id) FROM roadmap_routes t JOIN roadmap_items src ON src.id=t.source_id
    WHERE src.room_slug=r.slug OR t.target_room=r.slug),''),
 (SELECT count(*) FROM company_feeds f WHERE f.source=r.slug),
 EXISTS(SELECT 1 FROM company_feeds f WHERE f.destination=r.slug AND f.source IS NOT NULL),
 (SELECT count(*) FROM delivery_cards d JOIN questions q ON q.id=d.question_id WHERE q.status='open' AND
   (d.project=r.slug OR q.room_slug=r.slug)),
 (SELECT count(*) FROM verdict_cards v JOIN questions q ON q.id=v.question_id WHERE q.status='open' AND
   (v.project=r.slug OR q.room_slug=r.slug))
 FROM rooms r LEFT JOIN company_rooms b ON b.room_slug=r.slug WHERE r.slug=?`, slug).Scan(&p.Slug, &p.Title, &p.Server, &p.CreatedAt, &p.Latest, &history, &revision, &lastChange, &checklistChange, &p.Messages, &p.Attachments, &p.Questions, &p.Tasks, &p.ActiveTasks, &p.Checklist, &routeChange, &p.Feeds, &feed, &p.LinkedCards, &verdicts)
	if errors.Is(err, sql.ErrNoRows) {
		return p, domain.NewError(domain.ErrRoomNotFound, "Channel no longer exists.", "")
	}
	if err != nil {
		return p, err
	}
	switch {
	case slug == domain.DefaultRoomSlug || slug == p.Server+"-general":
		p.Blocked = "The default General channel is required by this server."
	case feed:
		p.Blocked = "This feed belongs to a Work project. Manage the source channel first."
	case p.ActiveTasks > 0:
		p.Blocked = "Finish or cancel the active Work tasks before deleting this channel."
	case p.LinkedCards > 0:
		p.Blocked = "Resolve the linked delivery decisions before deleting this channel."
	case verdicts > 0:
		p.Blocked = "Decide or cancel the disputes awaiting a verdict before deleting this channel."
	}
	p.LinkedCards += int(verdicts)
	data, err := json.Marshal([]any{p, revision, history, lastChange, checklistChange, routeChange})
	if err != nil {
		return p, err
	}
	p.Fingerprint = domain.KeyHash(string(data))
	return p, nil
}
