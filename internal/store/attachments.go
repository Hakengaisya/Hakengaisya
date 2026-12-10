package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// AttachmentsDir returns the local disk directory where uploaded attachments are stored.
func (s *Store) AttachmentsDir() string {
	p := strings.TrimSpace(s.path)
	if p == "" || p == ":memory:" || strings.HasPrefix(p, "file:") {
		return filepath.Join(os.TempDir(), "agent-chat-attachments")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Join(filepath.Dir(p), "attachments")
	}
	return filepath.Join(filepath.Dir(abs), "attachments")
}

// SaveAttachment streams an uploaded file safely to disk (enforcing MaxAttachmentSizeBytes)
// and records its metadata in SQLite so both Web UI and local AI agents can inspect it.
func (s *Store) SaveAttachment(ctx context.Context, slug, rawFilename, rawContentType string, r io.Reader) (domain.Attachment, error) {
	norm, err := domain.ValidateSlug(slug)
	if err != nil {
		return domain.Attachment{}, err
	}
	if _, err := s.GetRoom(ctx, norm); err != nil {
		return domain.Attachment{}, err
	}

	safeName := domain.SanitizeAttachmentName(rawFilename)
	attID := domain.NewID("att")
	roomDir := filepath.Join(s.AttachmentsDir(), norm)
	if err := os.MkdirAll(roomDir, 0o755); err != nil {
		return domain.Attachment{}, fmt.Errorf("create attachments dir: %w", err)
	}
	dstPath := filepath.Join(roomDir, attID+"-"+safeName)

	// Peek first 512 bytes for MIME sniffing when client sends empty or generic MIME.
	head := make([]byte, 512)
	nHead, headErr := io.ReadFull(r, head)
	if headErr != nil && !errors.Is(headErr, io.EOF) && !errors.Is(headErr, io.ErrUnexpectedEOF) {
		return domain.Attachment{}, fmt.Errorf("read attachment header: %w", headErr)
	}
	head = head[:nHead]

	detectedMIME := strings.TrimSpace(rawContentType)
	if (detectedMIME == "" || strings.HasPrefix(strings.ToLower(detectedMIME), "application/octet-stream")) && len(head) > 0 {
		detectedMIME = http.DetectContentType(head)
	}
	kind, contentType, _ := domain.ClassifyAttachment(safeName, detectedMIME)

	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return domain.Attachment{}, fmt.Errorf("create attachment file: %w", err)
	}

	combined := io.MultiReader(bytes.NewReader(head), r)
	limited := io.LimitReader(combined, domain.MaxAttachmentSizeBytes+1)
	written, copyErr := io.Copy(f, limited)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(dstPath)
		return domain.Attachment{}, fmt.Errorf("write attachment: %w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(dstPath)
		return domain.Attachment{}, fmt.Errorf("close attachment: %w", closeErr)
	}
	if written > domain.MaxAttachmentSizeBytes {
		_ = os.Remove(dstPath)
		return domain.Attachment{}, domain.NewError(
			domain.ErrInvalidArgument,
			fmt.Sprintf("attachment exceeds maximum allowed size (%d MB)", domain.MaxAttachmentSizeBytes>>20),
			"",
		)
	}

	absPath, err := filepath.Abs(dstPath)
	if err != nil {
		absPath = dstPath
	}

	nowTime := time.Now().UTC()
	nowStr := formatTime(nowTime)

	s.writeMu.Lock()
	_, execErr := s.writer.ExecContext(ctx, `
		INSERT INTO attachments (id, room_slug, name, content_type, size, kind, local_path, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, attID, norm, safeName, contentType, written, kind, absPath, nowStr)
	s.writeMu.Unlock()
	if execErr != nil {
		_ = os.Remove(dstPath)
		return domain.Attachment{}, fmt.Errorf("insert attachment: %w", execErr)
	}

	return domain.Attachment{
		ID:          attID,
		RoomSlug:    norm,
		Name:        safeName,
		ContentType: contentType,
		Size:        written,
		Kind:        kind,
		URL:         "/api/v1/attachments/" + attID,
		LocalPath:   absPath,
		CreatedAt:   nowTime,
	}, nil
}

// GetAttachment looks up attachment metadata by ID.
func (s *Store) GetAttachment(ctx context.Context, id string) (domain.Attachment, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return domain.Attachment{}, domain.NewError(domain.ErrInvalidArgument, "attachment id is required", "")
	}
	var (
		a         domain.Attachment
		createdAt string
	)
	err := s.reader.QueryRowContext(ctx, `
		SELECT id, room_slug, name, content_type, size, kind, local_path, created_at
		FROM attachments WHERE id = ?
	`, id).Scan(&a.ID, &a.RoomSlug, &a.Name, &a.ContentType, &a.Size, &a.Kind, &a.LocalPath, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Attachment{}, domain.NewError(domain.ErrInvalidArgument, "attachment not found: "+id, "")
	}
	if err != nil {
		return domain.Attachment{}, fmt.Errorf("get attachment: %w", err)
	}
	a.URL = "/api/v1/attachments/" + a.ID
	a.CreatedAt = parseTime(createdAt)
	return a, nil
}

func loadAttachmentsForRoomTx(ctx context.Context, tx *sql.Tx, slug string, ids []string) ([]domain.Attachment, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	dedup := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		dedup = append(dedup, id)
	}
	if len(dedup) > domain.MaxAttachmentsPerMessage {
		return nil, domain.NewError(
			domain.ErrInvalidArgument,
			fmt.Sprintf("too many attachments (max %d per message)", domain.MaxAttachmentsPerMessage),
			"",
		)
	}
	out := make([]domain.Attachment, 0, len(dedup))
	for _, id := range dedup {
		var (
			a         domain.Attachment
			createdAt string
		)
		err := tx.QueryRowContext(ctx, `
			SELECT id, room_slug, name, content_type, size, kind, local_path, created_at
			FROM attachments WHERE id = ? AND room_slug = ?
		`, id, slug).Scan(&a.ID, &a.RoomSlug, &a.Name, &a.ContentType, &a.Size, &a.Kind, &a.LocalPath, &createdAt)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, domain.NewError(domain.ErrInvalidArgument, "attachment not found in room: "+id, "")
		}
		if err != nil {
			return nil, fmt.Errorf("load attachment %s: %w", id, err)
		}
		a.URL = "/api/v1/attachments/" + a.ID
		a.CreatedAt = parseTime(createdAt)
		out = append(out, a)
	}
	return out, nil
}

func canonicalAttachmentPathKey(p string) string {
	clean := filepath.Clean(strings.TrimSpace(p))
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if realParent, err := filepath.EvalSymlinks(filepath.Dir(clean)); err == nil {
		clean = filepath.Join(realParent, filepath.Base(clean))
	}
	if runtime.GOOS == "windows" {
		clean = strings.ToLower(clean)
	}
	return clean
}

func safeChildPathUnderRoot(absRoot, rawTarget string) (string, bool) {
	if absRoot == "" || strings.TrimSpace(rawTarget) == "" {
		return "", false
	}
	absTarget, err := filepath.Abs(filepath.Clean(rawTarget))
	if err != nil {
		return "", false
	}
	if realParent, err := filepath.EvalSymlinks(filepath.Dir(absTarget)); err == nil {
		absTarget = filepath.Join(realParent, filepath.Base(absTarget))
	}
	rootForRel := absRoot
	targetForRel := absTarget
	if runtime.GOOS == "windows" {
		rootForRel = strings.ToLower(rootForRel)
		targetForRel = strings.ToLower(targetForRel)
	}
	rel, err := filepath.Rel(rootForRel, targetForRel)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return absTarget, true
}

// GCAttachments prunes expired, unreferenced, archived-room, or orphaned attachment
// records and disk files inside AttachmentsDir(), returning a full summary (or preview when DryRun is true).
func (s *Store) GCAttachments(ctx context.Context, in domain.GCAttachmentsInput) (domain.GCAttachmentsResult, error) {
	var filterRoom string
	if strings.TrimSpace(in.Room) != "" {
		norm, err := domain.ValidateSlug(in.Room)
		if err != nil {
			return domain.GCAttachmentsResult{}, err
		}
		filterRoom = norm
	}
	if in.OlderThanDays < 0 {
		return domain.GCAttachmentsResult{}, domain.NewError(domain.ErrInvalidArgument, "older_than_days must be >= 0", "")
	}
	graceMinutes := 60
	if in.GraceMinutes != nil {
		if *in.GraceMinutes < 0 {
			return domain.GCAttachmentsResult{}, domain.NewError(domain.ErrInvalidArgument, "grace_minutes must be >= 0", "")
		}
		graceMinutes = *in.GraceMinutes
	}

	explicitMode := in.ArchivedOnly || in.UnreferencedOnly || in.OrphanedFiles || in.OlderThanDays > 0
	doUnreferenced := in.UnreferencedOnly
	doOrphaned := in.OrphanedFiles
	doArchived := in.ArchivedOnly
	doOlderThan := in.OlderThanDays > 0
	if !explicitMode {
		// Safe default: clean only abandoned unreferenced uploads and orphaned files/rows.
		doUnreferenced = true
		doOrphaned = true
	}

	now := time.Now().UTC()
	graceCutoff := now.Add(-time.Duration(graceMinutes) * time.Minute)
	ageCutoff := now.Add(-time.Duration(in.OlderThanDays) * 24 * time.Hour)

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	attRoot := s.AttachmentsDir()
	absRoot, err := filepath.Abs(filepath.Clean(attRoot))
	if err != nil {
		absRoot = filepath.Clean(attRoot)
	}
	if realRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = realRoot
	}

	// 1. Load room archive state.
	archivedRooms := make(map[string]bool)
	roomRows, err := s.writer.QueryContext(ctx, `SELECT slug, archived FROM rooms`)
	if err != nil {
		return domain.GCAttachmentsResult{}, fmt.Errorf("load rooms for attachment gc: %w", err)
	}
	for roomRows.Next() {
		var (
			slug string
			arch int
		)
		if scanErr := roomRows.Scan(&slug, &arch); scanErr != nil {
			roomRows.Close()
			return domain.GCAttachmentsResult{}, fmt.Errorf("scan room for attachment gc: %w", scanErr)
		}
		archivedRooms[slug] = arch == 1
	}
	if err := roomRows.Err(); err != nil {
		roomRows.Close()
		return domain.GCAttachmentsResult{}, err
	}
	roomRows.Close()

	// 2. Load attachment IDs referenced by any message.
	referencedIDs := make(map[string]bool)
	msgRows, err := s.writer.QueryContext(ctx, `SELECT attachments_json FROM messages WHERE attachments_json != '' AND attachments_json != '[]'`)
	if err != nil {
		return domain.GCAttachmentsResult{}, fmt.Errorf("load message attachment refs: %w", err)
	}
	for msgRows.Next() {
		var raw string
		if scanErr := msgRows.Scan(&raw); scanErr != nil {
			msgRows.Close()
			return domain.GCAttachmentsResult{}, fmt.Errorf("scan message attachment refs: %w", scanErr)
		}
		var refs []struct {
			ID string `json:"id"`
		}
		if json.Unmarshal([]byte(raw), &refs) == nil {
			for _, ref := range refs {
				if ref.ID != "" {
					referencedIDs[ref.ID] = true
				}
			}
		}
	}
	if err := msgRows.Err(); err != nil {
		msgRows.Close()
		return domain.GCAttachmentsResult{}, err
	}
	msgRows.Close()

	// 3. Load all attachment rows so knownPaths covers every room (even when --room filters deletion).
	type attRow struct {
		id        string
		roomSlug  string
		name      string
		size      int64
		localPath string
		createdAt time.Time
	}
	attRows, err := s.writer.QueryContext(ctx, `
		SELECT id, room_slug, name, size, local_path, created_at
		FROM attachments
		ORDER BY created_at ASC, id ASC
	`)
	if err != nil {
		return domain.GCAttachmentsResult{}, fmt.Errorf("load attachments for gc: %w", err)
	}
	var allRows []attRow
	knownPaths := make(map[string]bool)
	for attRows.Next() {
		var (
			r         attRow
			createdAt string
		)
		if scanErr := attRows.Scan(&r.id, &r.roomSlug, &r.name, &r.size, &r.localPath, &createdAt); scanErr != nil {
			attRows.Close()
			return domain.GCAttachmentsResult{}, fmt.Errorf("scan attachment row: %w", scanErr)
		}
		r.createdAt = parseTime(createdAt)
		allRows = append(allRows, r)
		if key := canonicalAttachmentPathKey(r.localPath); key != "" {
			knownPaths[key] = true
		}
	}
	if err := attRows.Err(); err != nil {
		attRows.Close()
		return domain.GCAttachmentsResult{}, err
	}
	attRows.Close()

	res := domain.GCAttachmentsResult{
		DryRun:       in.DryRun,
		DeletedItems: make([]domain.GCAttachmentItem, 0),
	}

	type pendingDBDelete struct {
		row         attRow
		reason      string
		fileSize    int64
		fileMissing bool
	}
	var toDelete []pendingDBDelete

	for _, r := range allRows {
		if filterRoom != "" && r.roomSlug != filterRoom {
			continue
		}

		info, statErr := os.Lstat(r.localPath)
		fileMissing := errors.Is(statErr, os.ErrNotExist)
		diskSize := r.size
		if statErr == nil && !info.IsDir() {
			diskSize = info.Size()
		}

		if doOrphaned && fileMissing {
			toDelete = append(toDelete, pendingDBDelete{
				row:         r,
				reason:      "missing_file",
				fileSize:    0,
				fileMissing: true,
			})
			continue
		}

		if !doArchived && !doUnreferenced && !doOlderThan {
			continue
		}
		if doArchived && !archivedRooms[r.roomSlug] {
			continue
		}
		if doUnreferenced && referencedIDs[r.id] {
			continue
		}
		if doOlderThan && !r.createdAt.IsZero() && r.createdAt.After(ageCutoff) {
			continue
		}
		if doUnreferenced && !doArchived && !doOlderThan && graceMinutes > 0 && !r.createdAt.IsZero() && r.createdAt.After(graceCutoff) {
			continue
		}

		reason := "older_than"
		if doUnreferenced {
			reason = "unreferenced"
		} else if doArchived {
			reason = "archived"
		}
		toDelete = append(toDelete, pendingDBDelete{
			row:         r,
			reason:      reason,
			fileSize:    diskSize,
			fileMissing: fileMissing,
		})
	}

	if !in.DryRun && len(toDelete) > 0 {
		tx, err := s.writer.BeginTx(ctx, nil)
		if err != nil {
			return domain.GCAttachmentsResult{}, fmt.Errorf("begin gc attachments tx: %w", err)
		}
		stmt, err := tx.PrepareContext(ctx, `DELETE FROM attachments WHERE id = ?`)
		if err != nil {
			_ = tx.Rollback()
			return domain.GCAttachmentsResult{}, fmt.Errorf("prepare gc delete: %w", err)
		}
		for _, item := range toDelete {
			if _, err := stmt.ExecContext(ctx, item.row.id); err != nil {
				_ = stmt.Close()
				_ = tx.Rollback()
				return domain.GCAttachmentsResult{}, fmt.Errorf("delete attachment row %s: %w", item.row.id, err)
			}
		}
		_ = stmt.Close()
		if err := tx.Commit(); err != nil {
			return domain.GCAttachmentsResult{}, fmt.Errorf("commit gc attachments: %w", err)
		}
	}

	for _, item := range toDelete {
		res.DBRowsDeleted++
		if item.fileMissing {
			res.MissingFileRowsDeleted++
		} else if safePath, ok := safeChildPathUnderRoot(absRoot, item.row.localPath); ok {
			if in.DryRun {
				res.FilesDeleted++
				res.BytesFreed += item.fileSize
			} else if info, lErr := os.Lstat(safePath); lErr == nil && info.Mode()&os.ModeSymlink == 0 && !info.IsDir() {
				if rmErr := os.Remove(safePath); rmErr == nil {
					res.FilesDeleted++
					res.BytesFreed += info.Size()
				}
			}
		}
		res.DeletedItems = append(res.DeletedItems, domain.GCAttachmentItem{
			ID:        item.row.id,
			RoomSlug:  item.row.roomSlug,
			Name:      item.row.name,
			Size:      item.fileSize,
			Reason:    item.reason,
			LocalPath: item.row.localPath,
			CreatedAt: item.row.createdAt,
		})
	}

	// 4. Scan AttachmentsDir() for orphaned files not tracked in SQLite.
	if doOrphaned && absRoot != "" {
		scanRoot := absRoot
		if filterRoom != "" {
			scanRoot = filepath.Join(absRoot, filterRoom)
		}
		if stInfo, statErr := os.Stat(scanRoot); statErr == nil && stInfo.IsDir() {
			_ = filepath.WalkDir(scanRoot, func(path string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return nil
				}
				if d.Type()&fs.ModeSymlink != 0 {
					if d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if d.IsDir() {
					return nil
				}
				if knownPaths[canonicalAttachmentPathKey(path)] {
					return nil
				}
				info, iErr := d.Info()
				if iErr != nil {
					return nil
				}
				modTime := info.ModTime().UTC()
				if graceMinutes > 0 && modTime.After(graceCutoff) {
					return nil
				}
				if doOlderThan && modTime.After(ageCutoff) {
					return nil
				}
				safePath, ok := safeChildPathUnderRoot(absRoot, path)
				if !ok {
					return nil
				}
				roomSlug := ""
				if rel, rErr := filepath.Rel(absRoot, safePath); rErr == nil {
					parts := strings.Split(filepath.ToSlash(rel), "/")
					if len(parts) >= 2 {
						roomSlug = parts[0]
					}
				}
				if !in.DryRun {
					if rmErr := os.Remove(safePath); rmErr != nil {
						return nil
					}
				}
				res.FilesDeleted++
				res.OrphanFilesDeleted++
				res.BytesFreed += info.Size()
				res.DeletedItems = append(res.DeletedItems, domain.GCAttachmentItem{
					RoomSlug:  roomSlug,
					Name:      filepath.Base(safePath),
					Size:      info.Size(),
					Reason:    "orphan_file",
					LocalPath: safePath,
					CreatedAt: modTime,
				})
				return nil
			})
		}
	}

	// 5. Remove empty room attachment subdirectories when applying changes.
	if !in.DryRun && absRoot != "" {
		if entries, err := os.ReadDir(absRoot); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() || ent.Type()&fs.ModeSymlink != 0 {
					continue
				}
				if filterRoom != "" && ent.Name() != filterRoom {
					continue
				}
				subDir := filepath.Join(absRoot, ent.Name())
				subEntries, sErr := os.ReadDir(subDir)
				if sErr == nil && len(subEntries) == 0 {
					if os.Remove(subDir) == nil {
						res.EmptyDirsRemoved++
					}
				}
			}
		}
	}

	return res, nil
}
