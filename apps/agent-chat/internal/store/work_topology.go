package store

import (
	"context"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// AttachTopologySources resolves both links in one read of the same board revision.
func (s *Store) AttachTopologySources(ctx context.Context, room domain.Room, revision int64, tasks []domain.TopologyTask) error {
	for i := range tasks {
		tasks[i].MessageSeq, tasks[i].MessageChanged, tasks[i].Checklist = 0, false, nil
	}
	access := domain.Scope(ctx)
	if len(tasks) == 0 || room.Archived || access != nil && !access.Allows(room) {
		return nil
	}
	rows, err := s.reader.QueryContext(ctx, `
	SELECT json_extract(j.value,'$.id'), COALESCE(m.seq,0),
		COALESCE(m.edited_at<>COALESCE(json_extract(j.value,'$.message_source.edited_at'),''),0),
		COALESCE(src.slug,''), COALESCE(src.min_role,''), COALESCE(i.id,'')
	FROM company_rooms c JOIN rooms r ON r.slug=c.room_slug
	JOIN json_each(c.board,'$.jobs') j
	LEFT JOIN messages m ON m.id=json_extract(j.value,'$.message_source.id') AND m.room_slug=r.slug
		AND m.seq=json_extract(j.value,'$.message_source.seq') AND m.created_at=json_extract(j.value,'$.message_source.created_at')
		AND m.history_cleared=0 AND m.timeline_hidden=0 AND m.recalled_at='' AND m.no_broadcast_wake=0
		AND m.kind IN ('chat','proposal','decision') AND m.announcement='' AND m.question_id=''
	LEFT JOIN roadmap_task_links l ON l.task_room=r.slug AND l.task_id=json_extract(j.value,'$.id')
	LEFT JOIN roadmap_items i ON i.room_slug=l.room_slug AND i.id=l.item_id AND i.rework_count=l.round
	LEFT JOIN rooms src ON src.slug=i.room_slug AND src.channel_type='roadmap' AND src.archived=0 AND src.server_id=r.server_id
	WHERE c.room_slug=? AND c.revision=? AND r.server_id=? AND r.archived=0
		AND (m.seq IS NOT NULL OR src.slug IS NOT NULL)`, room.Slug, revision, room.ServerID)
	if err != nil {
		return err
	}
	defer rows.Close()
	visible := make(map[string]*domain.TopologyTask, len(tasks))
	for i := range tasks {
		visible[tasks[i].ID] = &tasks[i]
	}
	for rows.Next() {
		var id, item string
		var seq int64
		var changed bool
		source := domain.Room{ServerID: room.ServerID}
		if err := rows.Scan(&id, &seq, &changed, &source.Slug, &source.MinRole, &item); err != nil {
			return err
		}
		if task := visible[id]; task != nil {
			task.MessageSeq, task.MessageChanged = seq, changed
			if source.Slug != "" && (access == nil || access.Allows(source)) {
				task.Checklist = &domain.TopologyChecklist{Room: source.Slug, Item: item}
			}
		}
	}
	return rows.Err()
}
