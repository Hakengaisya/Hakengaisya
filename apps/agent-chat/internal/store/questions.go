package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

const questionSelectCols = `
	id, room_slug, message_seq, member_id, author_name, title, description,
	items_json, status, answers_json, answer_note, answered_by, responses_json, answer_seq,
	created_at, answered_at, blocking, EXISTS(SELECT 1 FROM delivery_cards dc WHERE dc.question_id=questions.id),
	EXISTS(SELECT 1 FROM verdict_cards vc WHERE vc.question_id=questions.id)
`

func scanQuestion(sc scanner) (domain.Question, error) {
	var (
		q             domain.Question
		itemsJSON     string
		status        string
		answersJSON   string
		responsesJSON string
		answerSeq     sql.NullInt64
		createdAt     string
		answeredAt    string
	)
	err := sc.Scan(
		&q.ID,
		&q.RoomSlug,
		&q.MessageSeq,
		&q.MemberID,
		&q.AuthorName,
		&q.Title,
		&q.Description,
		&itemsJSON,
		&status,
		&answersJSON,
		&q.AnswerNote,
		&q.AnsweredBy,
		&responsesJSON,
		&answerSeq,
		&createdAt,
		&answeredAt,
		&q.Blocking,
		&q.Delivery,
		&q.Verdict,
	)
	if err != nil {
		return domain.Question{}, err
	}
	q.Status = domain.QuestionStatus(status)
	if err := json.Unmarshal([]byte(itemsJSON), &q.Items); err != nil || q.Items == nil {
		q.Items = []domain.QuestionItem{}
	}
	q.Kind = domain.DeriveQuestionKind(q.Items)
	if strings.TrimSpace(answersJSON) != "" && answersJSON != "[]" {
		var ans []domain.QuestionItemAnswer
		if err := json.Unmarshal([]byte(answersJSON), &ans); err == nil && len(ans) > 0 {
			q.Answers = ans
		}
	}
	if strings.TrimSpace(responsesJSON) != "" && responsesJSON != "[]" {
		var resps []domain.QuestionResponse
		if err := json.Unmarshal([]byte(responsesJSON), &resps); err == nil && len(resps) > 0 {
			q.Responses = resps
		}
	}
	if answerSeq.Valid {
		v := answerSeq.Int64
		q.AnswerSeq = &v
	}
	q.CreatedAt = parseTime(createdAt)
	if strings.TrimSpace(answeredAt) != "" {
		t := parseTime(answeredAt)
		q.AnsweredAt = &t
	}
	if q.Status == domain.QuestionAnswered && len(q.Responses) == 0 && len(q.Answers) > 0 {
		ansAt := q.CreatedAt
		if q.AnsweredAt != nil {
			ansAt = *q.AnsweredAt
		}
		q.Responses = []domain.QuestionResponse{{
			Respondent: q.AnsweredBy,
			Answers:    q.Answers,
			Note:       q.AnswerNote,
			AnsweredAt: ansAt,
		}}
	}
	return q, nil
}

// hydrateMessageQuestions attaches live Question payloads to any messages referencing a question_id.
func (s *Store) hydrateMessageQuestions(ctx context.Context, msgs []domain.Message) {
	if len(msgs) == 0 {
		return
	}
	seen := make(map[string]struct{})
	ids := make([]any, 0)
	for i := range msgs {
		if msgs[i].QuestionID == "" {
			continue
		}
		if _, ok := seen[msgs[i].QuestionID]; !ok {
			seen[msgs[i].QuestionID] = struct{}{}
			ids = append(ids, msgs[i].QuestionID)
		}
	}
	if len(ids) == 0 {
		return
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
	rows, err := s.reader.QueryContext(ctx, `
		SELECT `+questionSelectCols+` FROM questions WHERE id IN (`+placeholders+`)
	`, ids...)
	if err != nil {
		return
	}
	defer rows.Close()

	byID := make(map[string]domain.Question, len(ids))
	for rows.Next() {
		q, err := scanQuestion(rows)
		if err != nil {
			continue
		}
		byID[q.ID] = q
	}
	for i := range msgs {
		if msgs[i].QuestionID == "" {
			continue
		}
		if q, ok := byID[msgs[i].QuestionID]; ok {
			qCopy := q
			msgs[i].Question = &qCopy
		}
	}
}

func (s *Store) GetQuestion(ctx context.Context, id string) (domain.Question, error) {
	qid := strings.TrimSpace(id)
	if qid == "" {
		return domain.Question{}, domain.NewError(domain.ErrInvalidArgument, "question_id is required", "")
	}
	row := s.reader.QueryRowContext(ctx, `SELECT `+questionSelectCols+` FROM questions WHERE id = ?`, qid)
	q, err := scanQuestion(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Question{}, domain.NewError(domain.ErrQuestionNotFound, "question not found: "+qid, "")
	}
	if err != nil {
		return domain.Question{}, fmt.Errorf("get question: %w", err)
	}
	return q, nil
}

func (s *Store) ListQuestions(ctx context.Context, in domain.ListQuestionsInput) ([]domain.Question, error) {
	slug, err := domain.ValidateSlug(in.Room)
	if err != nil {
		return nil, err
	}
	if _, err := s.GetRoom(ctx, slug); err != nil {
		return nil, err
	}
	status := strings.ToLower(strings.TrimSpace(in.Status))
	if status == "" {
		status = "open"
		if in.QuestionID != "" {
			status = "all"
		}
	}
	limit := domain.ClampReadLimit(in.Limit)

	var (
		rows *sql.Rows
	)
	switch {
	case status != "all" && status != "open" && status != "answered" && status != "cancelled":
		return nil, domain.NewError(domain.ErrInvalidArgument, "invalid status filter: "+status, "Allowed values: open, answered, cancelled, all")
	case in.QuestionID != "":
		rows, err = s.reader.QueryContext(ctx, `SELECT `+questionSelectCols+` FROM questions
			WHERE room_slug=? AND id=? AND (?='all' OR status=?)
			AND EXISTS (SELECT 1 FROM messages m WHERE m.room_slug=questions.room_slug AND m.seq=questions.message_seq
			  AND m.history_cleared=0 AND m.recalled_at='' AND m.timeline_hidden=0)`, slug, in.QuestionID, status, status)
	case status == "all":
		rows, err = s.reader.QueryContext(ctx, `
			SELECT `+questionSelectCols+` FROM questions
			WHERE room_slug = ? AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.room_slug=questions.room_slug AND m.seq=questions.message_seq AND m.history_cleared<>0)
			ORDER BY CASE WHEN status = 'open' THEN 0 ELSE 1 END, created_at DESC
			LIMIT ?
		`, slug, limit)
	default:
		rows, err = s.reader.QueryContext(ctx, `
			SELECT `+questionSelectCols+` FROM questions
			WHERE room_slug = ? AND status = ? AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.room_slug=questions.room_slug AND m.seq=questions.message_seq AND m.history_cleared<>0)
			ORDER BY created_at DESC
			LIMIT ?
		`, slug, status, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list questions: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Question, 0)
	for rows.Next() {
		q, err := scanQuestion(rows)
		if err != nil {
			return nil, fmt.Errorf("scan question: %w", err)
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// CreateQuestion atomically posts a questionnaire message to the room and inserts the
// corresponding open Question record so Web UI clients render an interactive choice card.
func (s *Store) CreateQuestion(ctx context.Context, in domain.AskUserInput) (domain.Question, domain.Message, domain.Room, domain.Member, error) {
	slug, err := domain.ValidateSlug(in.Room)
	if err != nil {
		return domain.Question{}, domain.Message{}, domain.Room{}, domain.Member{}, err
	}
	if strings.TrimSpace(in.MemberID) == "" {
		return domain.Question{}, domain.Message{}, domain.Room{}, domain.Member{}, domain.NewError(
			domain.ErrInvalidArgument,
			"member_id is required",
			"Call join_room first to obtain your member_id.",
		)
	}
	s.writeMu.Lock()
	var (
		createdQ domain.Question
		createdM domain.Message
	)
	nowTime := time.Now().UTC()
	nowStr := formatTime(nowTime)

	err = func() error {
		defer s.writeMu.Unlock()

		tx, err := s.writer.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin create_question tx: %w", err)
		}
		defer func() { _ = tx.Rollback() }()

		var (
			pausedInt     int
			maxAutoTurns  int
			autoTurnsUsed int
			latestSeq     int64
			channelType   string
			feed          bool
		)
		err = tx.QueryRowContext(ctx, `
    SELECT paused,max_auto_turns,auto_turns_used,latest_seq,channel_type,
    EXISTS(SELECT 1 FROM company_feeds WHERE destination=rooms.slug)
    FROM rooms WHERE slug=?
  `, slug).Scan(&pausedInt, &maxAutoTurns, &autoTurnsUsed, &latestSeq, &channelType, &feed)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NewError(domain.ErrRoomNotFound, "room not found: "+slug, "Call list_rooms or create_room first.")
		}
		if err != nil {
			return fmt.Errorf("load room for create_question: %w", err)
		}
		if feed {
			return readOnlyWorkFeed()
		}
		if channelType == "roadmap" || channelType == "announcement" {
			return badInput("Ask questions in a discussion or work channel.")
		}
		paused := pausedInt == 1
		if a := domain.Scope(ctx); a != nil {
			var valid bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_access a JOIN workspace_seats s ON a.id=s.access_id
    JOIN rooms r ON s.room_slug=r.slug AND r.server_id=a.server_id
    JOIN members m ON m.member_id=s.member_id AND m.room_slug=s.room_slug
    WHERE a.id=? AND a.digest=? AND s.member_id=? AND s.room_slug=? AND m.is_human=0 AND m.removed=0
    AND r.archived=0 AND r.channel_type<>'roadmap' AND (r.min_role='worker' OR (r.min_role='lead' AND a.role='lead'))
    AND (r.channel_type<>'announcement' OR a.role='lead'))`, a.ID, a.Digest, in.MemberID, slug).Scan(&valid)
			if err != nil {
				return err
			}
			if !valid || a.Seats[slug] != in.MemberID || !a.Writable[slug] {
				return domain.NewError(domain.ErrPermissionDenied, "Use your own writable channel seat.", "")
			}
		}

		row := tx.QueryRowContext(ctx, `
			SELECT `+memberSelectCols+` FROM members WHERE room_slug = ? AND member_id = ?
		`, slug, in.MemberID)
		member, err := scanMember(row)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NewError(domain.ErrMemberNotFound, "member not found in room", "Call join_room first.")
		}
		if err != nil {
			return fmt.Errorf("load member for create_question: %w", err)
		}
		if member.Removed {
			return domain.NewError(domain.ErrMemberRemoved, "you have been removed from this room", "")
		}
		if !member.IsHuman {
			if paused {
				return domain.NewError(domain.ErrRoomPaused, "room is paused by the human moderator", "Wait for resume before asking.")
			}
			if member.Muted {
				return domain.NewError(domain.ErrMemberMuted, "you are muted in this room", "")
			}
			if maxAutoTurns > 0 && autoTurnsUsed >= maxAutoTurns {
				return domain.NewError(domain.ErrAutoTurnLimitReached, "consecutive AI turn limit reached", "Wait for a human message or turn reset.")
			}
		}

		// Discover current human participant so the fallback Markdown and mentions target them cleanly.
		var (
			humanID   string
			humanName string
		)
		_ = tx.QueryRowContext(ctx, `
			SELECT member_id, display_name FROM members
			WHERE room_slug = ? AND is_human = 1 AND removed = 0
			ORDER BY joined_at ASC LIMIT 1
		`, slug).Scan(&humanID, &humanName)

		mentions := []string{}
		if humanID != "" {
			mentions = append(mentions, humanID)
		}
		mentionsBytes, _ := json.Marshal(mentions)

		qid := domain.NewID("qst")
		var delivery domain.DeliveryCard
		if in.Delivery != nil {
			delivery, err = prepareDeliveryCard(ctx, tx, slug, in.MemberID, qid, *in.Delivery)
			if err != nil {
				return err
			}
			in = deliveryQuestion(in, delivery)
		}
		title, desc, kind, items, err := domain.ValidateQuestionSpec(in.Title, in.Description, in.Kind, in.Questions)
		if err != nil {
			return err
		}
		itemsBytes, err := json.Marshal(items)
		if err != nil {
			return fmt.Errorf("marshal question items: %w", err)
		}
		content := domain.FormatQuestionMarkdown(humanName, title, desc, items)
		newSeq := latestSeq + 1

		// A verdict card is opened by the Hub, not by the owner: it must not broadcast-wake agents.
		noBroadcastWake := in.Verdict != nil
		res, err := tx.ExecContext(ctx, `
			INSERT INTO messages (
				room_slug, seq, member_id, author_name, author_is_human,
				kind, content, reply_to_seq, mentions_json, is_decision,
				commit_sha, review_status, attachments_json, question_id, created_at, no_broadcast_wake
			) VALUES (?, ?, ?, ?, ?, 'chat', ?, NULL, ?, 0, '', '', '[]', ?, ?, ?)
		`, slug, newSeq, member.MemberID, member.DisplayName, boolToInt(member.IsHuman), content, string(mentionsBytes), qid, nowStr, boolToInt(noBroadcastWake))
		if err != nil {
			return fmt.Errorf("insert question message: %w", err)
		}
		msgID, _ := res.LastInsertId()

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO questions (
				id, room_slug, message_seq, member_id, author_name, title, description,
				items_json, status, answers_json, answer_note, answered_by, answer_seq,
				created_at, answered_at, blocking
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'open', '[]', '', '', NULL, ?, '', ?)
		`, qid, slug, newSeq, member.MemberID, member.DisplayName, title, desc, string(itemsBytes), nowStr, in.Blocking); err != nil {
			return fmt.Errorf("insert question row: %w", err)
		}

		if in.Delivery != nil {
			if err := createDeliveryCard(ctx, tx, delivery); err != nil {
				return err
			}
		}
		if in.Verdict != nil {
			if err := createVerdictCard(ctx, tx, qid, *in.Verdict); err != nil {
				return err
			}
		}
		nextAutoTurns := autoTurnsUsed
		if member.IsHuman {
			nextAutoTurns = 0
		} else {
			nextAutoTurns = autoTurnsUsed + 1
		}
		if in.Verdict != nil {
			// The Hub opens a verdict card on the owner's behalf. The owner has not acted, so the AI
			// turn budget, the owner's read cursor and presence stay as they are.
			if _, err := tx.ExecContext(ctx, `UPDATE rooms SET latest_seq = ?, updated_at = ? WHERE slug = ?`, newSeq, nowStr, slug); err != nil {
				return fmt.Errorf("update room after verdict card: %w", err)
			}
		} else if member.IsHuman {
			if _, err := tx.ExecContext(ctx, `
				UPDATE rooms SET latest_seq = ?, auto_turns_used = ?, human_last_read_seq = ?, updated_at = ?
				WHERE slug = ?
			`, newSeq, nextAutoTurns, newSeq, nowStr, slug); err != nil {
				return fmt.Errorf("update room after human question: %w", err)
			}
		} else {
			if _, err := tx.ExecContext(ctx, `
				UPDATE rooms SET latest_seq = ?, auto_turns_used = ?, updated_at = ?
				WHERE slug = ?
			`, newSeq, nextAutoTurns, nowStr, slug); err != nil {
				return fmt.Errorf("update room after ai question: %w", err)
			}
		}

		nextStatus := domain.StatusOnline
		if member.Status == domain.StatusWorking {
			nextStatus = domain.StatusWorking
		}
		if in.Verdict == nil {
			if _, err := tx.ExecContext(ctx, `
			UPDATE members
			SET status = ?, last_read_seq = MAX(last_read_seq, ?), last_delivered_seq = MAX(last_delivered_seq, ?), last_seen_at = ?
			WHERE member_id = ?
		`, string(nextStatus), newSeq, newSeq, nowStr, member.MemberID); err != nil {
				return fmt.Errorf("update member after question: %w", err)
			}
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit create_question: %w", err)
		}

		createdQ = domain.Question{
			Blocking:    in.Blocking,
			Delivery:    in.Delivery != nil,
			Verdict:     in.Verdict != nil,
			ID:          qid,
			RoomSlug:    slug,
			MessageSeq:  newSeq,
			MemberID:    member.MemberID,
			AuthorName:  member.DisplayName,
			Kind:        kind,
			Title:       title,
			Description: desc,
			Items:       items,
			Status:      domain.QuestionStatus(domain.QuestionOpen),
			CreatedAt:   nowTime,
		}
		qCopy := createdQ
		createdM = domain.Message{
			ID:              msgID,
			RoomSlug:        slug,
			Seq:             newSeq,
			MemberID:        member.MemberID,
			AuthorName:      member.DisplayName,
			AuthorIsHuman:   member.IsHuman,
			Kind:            domain.KindChat,
			Content:         content,
			Mentions:        mentions,
			QuestionID:      qid,
			Question:        &qCopy,
			NoBroadcastWake: noBroadcastWake,
			CreatedAt:       nowTime,
		}
		return nil
	}()
	if err != nil {
		return domain.Question{}, domain.Message{}, domain.Room{}, domain.Member{}, err
	}

	room, err := s.GetRoom(ctx, slug)
	if err != nil {
		return createdQ, createdM, domain.Room{}, domain.Member{}, err
	}
	member, err := s.GetMember(ctx, slug, in.MemberID)
	if err != nil {
		return createdQ, createdM, room, domain.Member{}, err
	}
	return createdQ, createdM, room, member, nil
}

// AnswerQuestion records the human's questionnaire response, automatically posts a human
// reply message mentioning the asking agent so waiters wake immediately, and resets auto turns.
func (s *Store) AnswerQuestion(ctx context.Context, in domain.AnswerQuestionInput) (domain.Question, domain.Message, domain.Message, domain.Room, domain.Member, error) {
	qid := strings.TrimSpace(in.QuestionID)
	if qid == "" {
		return domain.Question{}, domain.Message{}, domain.Message{}, domain.Room{}, domain.Member{}, domain.NewError(domain.ErrInvalidArgument, "question_id is required", "")
	}

	s.writeMu.Lock()
	var (
		answeredQ  domain.Question
		origMsg    domain.Message
		replyMsg   domain.Message
		humanMemID string
		roomSlug   string
	)
	nowTime := time.Now().UTC()
	nowStr := formatTime(nowTime)

	err := func() error {
		defer s.writeMu.Unlock()

		tx, err := s.writer.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin answer_question tx: %w", err)
		}
		defer func() { _ = tx.Rollback() }()

		row := tx.QueryRowContext(ctx, `SELECT `+questionSelectCols+` FROM questions WHERE id = ?`, qid)
		q, err := scanQuestion(row)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NewError(domain.ErrQuestionNotFound, "question not found: "+qid, "")
		}
		if err != nil {
			return fmt.Errorf("load question for answer: %w", err)
		}
		if q.Status != domain.QuestionOpen {
			return domain.NewError(domain.ErrQuestionClosed, fmt.Sprintf("question %s is already %s", q.ID, q.Status), "")
		}
		roomSlug = q.RoomSlug
		if err := checkManualChannel(ctx, tx, roomSlug); err != nil {
			return err
		}

		if q.Delivery {
			return badInput("Use the linked delivery card for this decision.")
		}
		if q.Verdict {
			// A verdict card is answered only by the owner's dispute_verdict, never by a plain answer.
			return badInput("Answer this verdict card as the owner so the verdict reaches the board.")
		}
		answers, note, err := domain.ValidateQuestionAnswers(q.Items, in.Answers, in.Note)
		if err != nil {
			return err
		}

		// Resolve or create the room's human member inside the same transaction.
		var (
			hID   string
			hName string
		)
		err = tx.QueryRowContext(ctx, `
			SELECT member_id, display_name FROM members
			WHERE room_slug = ? AND is_human = 1 AND removed = 0
			ORDER BY joined_at ASC LIMIT 1
		`, q.RoomSlug).Scan(&hID, &hName)
		if errors.Is(err, sql.ErrNoRows) {
			hID = "human_" + q.RoomSlug
			hName = strings.TrimSpace(in.AuthorName)
			if hName == "" {
				hName = "Owner"
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO members (
					member_id, room_slug, agent_id, display_name, is_human,
					role, client_type, conversation_ref, workspace,
					status, muted, removed, last_read_seq, last_delivered_seq, mcp_session_id,
					joined_at, last_seen_at
				) VALUES (?, ?, 'human', ?, 1, 'human', 'web', '', '', 'online', 0, 0, 0, 0, '', ?, ?)
			`, hID, q.RoomSlug, hName, nowStr, nowStr); err != nil {
				return fmt.Errorf("insert human member for answer: %w", err)
			}
		} else if err != nil {
			return fmt.Errorf("load human member for answer: %w", err)
		}
		if strings.TrimSpace(in.AuthorName) != "" {
			if validName, vErr := domain.ValidateDisplayName(in.AuthorName); vErr == nil {
				hName = validName
			}
		}
		humanMemID = hID

		var latestSeq int64
		if err := tx.QueryRowContext(ctx, `SELECT latest_seq FROM rooms WHERE slug = ?`, q.RoomSlug).Scan(&latestSeq); err != nil {
			return fmt.Errorf("load room latest_seq for answer: %w", err)
		}

		replySeq := latestSeq + 1
		replyContent := domain.FormatQuestionAnswerMarkdown(q.AuthorName, q.Title, q.Items, answers, note)
		replyMentions := []string{q.MemberID}
		mentionsBytes, _ := json.Marshal(replyMentions)
		replyTo := q.MessageSeq

		res, err := tx.ExecContext(ctx, `
			INSERT INTO messages (
				room_slug, seq, member_id, author_name, author_is_human,
				kind, content, reply_to_seq, mentions_json, is_decision,
				commit_sha, review_status, attachments_json, question_id, timeline_hidden, created_at
			) VALUES (?, ?, ?, ?, 1, 'chat', ?, ?, ?, 0, '', '', '[]', ?, 1, ?)
		`, q.RoomSlug, replySeq, hID, hName, replyContent, replyTo, string(mentionsBytes), q.ID, nowStr)
		if err != nil {
			return fmt.Errorf("insert answer reply message: %w", err)
		}
		replyMsgID, _ := res.LastInsertId()

		answersBytes, err := json.Marshal(answers)
		if err != nil {
			return fmt.Errorf("marshal question answers: %w", err)
		}
		responses := []domain.QuestionResponse{{
			Respondent: hName,
			Answers:    answers,
			Note:       note,
			AnsweredAt: nowTime,
		}}
		responsesBytes, err := json.Marshal(responses)
		if err != nil {
			return fmt.Errorf("marshal question responses: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE questions
			SET status = 'answered', answers_json = ?, answer_note = ?, answered_by = ?, responses_json = ?, answer_seq = ?, answered_at = ?
			WHERE id = ?
		`, string(answersBytes), note, hName, string(responsesBytes), replySeq, nowStr, q.ID); err != nil {
			return fmt.Errorf("update question answered: %w", err)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE rooms
			SET latest_seq = ?, auto_turns_used = 0, human_last_read_seq = ?, updated_at = ?
			WHERE slug = ?
		`, replySeq, replySeq, nowStr, q.RoomSlug); err != nil {
			return fmt.Errorf("update room after answer: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE members
			SET status = 'online', last_read_seq = MAX(last_read_seq, ?), last_delivered_seq = MAX(last_delivered_seq, ?), last_seen_at = ?
			WHERE member_id = ?
		`, replySeq, replySeq, nowStr, hID); err != nil {
			return fmt.Errorf("update human member after answer: %w", err)
		}

		origRow := tx.QueryRowContext(ctx, `SELECT `+messageSelectCols+` FROM messages WHERE room_slug = ? AND seq = ?`, q.RoomSlug, q.MessageSeq)
		origM, err := scanMessage(origRow)
		if err != nil {
			return fmt.Errorf("load original question message: %w", err)
		}

		q.Status = domain.QuestionAnswered
		q.Answers = answers
		q.AnswerNote = note
		q.AnsweredBy = hName
		q.Responses = responses
		q.AnswerSeq = &replySeq
		q.AnsweredAt = &nowTime
		answeredQ = q

		qCopy := q
		origM.Question = &qCopy
		origMsg = origM

		qReplyCopy := q
		replyMsg = domain.Message{
			ID:             replyMsgID,
			RoomSlug:       q.RoomSlug,
			Seq:            replySeq,
			MemberID:       hID,
			AuthorName:     hName,
			AuthorIsHuman:  true,
			Kind:           domain.KindChat,
			Content:        replyContent,
			ReplyToSeq:     &replyTo,
			Mentions:       replyMentions,
			QuestionID:     q.ID,
			Question:       &qReplyCopy,
			TimelineHidden: true,
			CreatedAt:      nowTime,
		}
		target, err := scanMember(tx.QueryRowContext(ctx, `SELECT `+memberSelectCols+` FROM members WHERE member_id = ?`, q.MemberID))
		if err != nil {
			return fmt.Errorf("load question author: %w", err)
		}
		if err := queueWake(ctx, tx, target, replyMsg); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit answer_question: %w", err)
		}
		return nil
	}()
	if err != nil {
		return domain.Question{}, domain.Message{}, domain.Message{}, domain.Room{}, domain.Member{}, err
	}

	room, err := s.GetRoom(ctx, roomSlug)
	if err != nil {
		return answeredQ, origMsg, replyMsg, domain.Room{}, domain.Member{}, err
	}
	humanMem, err := s.GetMember(ctx, roomSlug, humanMemID)
	if err != nil {
		return answeredQ, origMsg, replyMsg, room, domain.Member{}, err
	}
	return answeredQ, origMsg, replyMsg, room, humanMem, nil
}

// CancelQuestion marks an open questionnaire as cancelled/dismissed.
func (s *Store) CancelQuestion(ctx context.Context, id string) (domain.Question, domain.Message, domain.Room, error) {
	qid := strings.TrimSpace(id)
	if qid == "" {
		return domain.Question{}, domain.Message{}, domain.Room{}, domain.NewError(domain.ErrInvalidArgument, "question_id is required", "")
	}

	s.writeMu.Lock()
	var (
		cancelledQ domain.Question
		origMsg    domain.Message
		roomSlug   string
	)
	nowTime := time.Now().UTC()
	nowStr := formatTime(nowTime)

	err := func() error {
		defer s.writeMu.Unlock()

		tx, err := s.writer.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin cancel_question tx: %w", err)
		}
		defer func() { _ = tx.Rollback() }()

		row := tx.QueryRowContext(ctx, `SELECT `+questionSelectCols+` FROM questions WHERE id = ?`, qid)
		q, err := scanQuestion(row)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NewError(domain.ErrQuestionNotFound, "question not found: "+qid, "")
		}
		if err != nil {
			return fmt.Errorf("load question for cancel: %w", err)
		}
		if q.Status != domain.QuestionOpen {
			return domain.NewError(domain.ErrQuestionClosed, fmt.Sprintf("question %s is already %s", q.ID, q.Status), "")
		}
		if q.Verdict {
			return badInput("Decide or cancel the dispute on the project board; its verdict card then closes.")
		}
		roomSlug = q.RoomSlug

		if _, err := tx.ExecContext(ctx, `
			UPDATE questions SET status = 'cancelled', answered_at = ? WHERE id = ?
		`, nowStr, q.ID); err != nil {
			return fmt.Errorf("update question cancelled: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE rooms SET updated_at = ? WHERE slug = ?`, nowStr, q.RoomSlug); err != nil {
			return fmt.Errorf("touch room after cancel question: %w", err)
		}

		origRow := tx.QueryRowContext(ctx, `SELECT `+messageSelectCols+` FROM messages WHERE room_slug = ? AND seq = ?`, q.RoomSlug, q.MessageSeq)
		origM, err := scanMessage(origRow)
		if err != nil {
			return fmt.Errorf("load original question message: %w", err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit cancel_question: %w", err)
		}

		q.Status = domain.QuestionCancelled
		q.AnsweredAt = &nowTime
		cancelledQ = q

		qCopy := q
		origM.Question = &qCopy
		origMsg = origM
		return nil
	}()
	if err != nil {
		return domain.Question{}, domain.Message{}, domain.Room{}, err
	}

	room, err := s.GetRoom(ctx, roomSlug)
	if err != nil {
		return cancelledQ, origMsg, domain.Room{}, err
	}
	return cancelledQ, origMsg, room, nil
}
