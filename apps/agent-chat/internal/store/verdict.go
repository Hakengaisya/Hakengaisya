package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// One verdict card per dispute version: a second insert for the same version fails and rolls
// back the whole question transaction, including its chat message.
const verdictSchema = `
CREATE TABLE IF NOT EXISTS verdict_cards (
 question_id TEXT PRIMARY KEY REFERENCES questions(id) ON DELETE CASCADE,
 project TEXT NOT NULL,
 dispute TEXT NOT NULL,
 version INTEGER NOT NULL,
 package_digest TEXT NOT NULL,
 UNIQUE(project,dispute,version)
);`

func createVerdictCard(ctx context.Context, tx *sql.Tx, qid string, ref domain.VerdictRef) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO verdict_cards(question_id,project,dispute,version,package_digest) VALUES(?,?,?,?,?)",
		qid, ref.Project, ref.Dispute, ref.Version, ref.PackageDigest)
	return err
}

// VerdictCard returns the dispute version a verdict card decides.
func (s *Store) VerdictCard(ctx context.Context, questionID string) (domain.VerdictRef, error) {
	var ref domain.VerdictRef
	err := s.reader.QueryRowContext(ctx, "SELECT project,dispute,version,package_digest FROM verdict_cards WHERE question_id=?", questionID).
		Scan(&ref.Project, &ref.Dispute, &ref.Version, &ref.PackageDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return ref, domain.NewError(domain.ErrQuestionNotFound, "verdict card not found: "+questionID, "")
	}
	return ref, err
}

// HasVerdictCard reports whether a card, open or closed, was ever opened for this dispute version.
func (s *Store) HasVerdictCard(ctx context.Context, project, dispute string, version int) (bool, error) {
	var found bool
	err := s.reader.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM verdict_cards WHERE project=? AND dispute=? AND version=?)", project, dispute, version).Scan(&found)
	return found, err
}

// syncVerdictCommit closes, in the board's own transaction, every open verdict card whose dispute
// version this commit moves past: answered when this commit records the verdict, whether it came
// from the card or straight from the board, and cancelled otherwise.
func syncVerdictCommit(ctx context.Context, tx *sql.Tx, slug string, actor domain.Member, c *domain.CompanyCommit, seq int64) error {
	type card struct {
		id, dispute, items string
		version            int
	}
	rows, err := tx.QueryContext(ctx, `SELECT v.question_id,v.dispute,v.version,q.items_json FROM verdict_cards v
 JOIN questions q ON q.id=v.question_id WHERE v.project=? AND q.status='open'`, slug)
	if err != nil {
		return err
	}
	var open []card
	for rows.Next() {
		var v card
		if err := rows.Scan(&v.id, &v.dispute, &v.version, &v.items); err != nil {
			rows.Close()
			return err
		}
		open = append(open, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(open) == 0 {
		return err
	}
	var board struct {
		Disputes []struct {
			ID      string `json:"id"`
			Version int    `json:"version"`
			Verdict *struct {
				Outcome   string `json:"outcome"`
				Proposal  string `json:"proposal"`
				Rationale string `json:"rationale"`
				Revision  int64  `json:"revision"`
			} `json:"verdict"`
		} `json:"disputes"`
	}
	if err := json.Unmarshal(c.Board, &board); err != nil {
		return err
	}
	at := formatTime(time.Now().UTC())
	for _, v := range open {
		i := -1
		for j, d := range board.Disputes {
			if d.ID == v.dispute {
				i = j
				break
			}
		}
		if i >= 0 && board.Disputes[i].Version == v.version {
			continue
		}
		if i >= 0 && board.Disputes[i].Verdict != nil && board.Disputes[i].Verdict.Revision == c.Revision {
			verdict := board.Disputes[i].Verdict
			option := verdict.Outcome
			if option == "adopt" {
				option += ":" + verdict.Proposal
			}
			answer := domain.QuestionItemAnswer{QuestionID: "verdict", SelectedOptionIDs: []string{option}}
			var items []domain.QuestionItem
			if err := json.Unmarshal([]byte(v.items), &items); err != nil {
				return err
			}
			for _, item := range items {
				for _, o := range item.Options {
					if o.ID == option {
						answer.SelectedLabels = []string{o.Label}
					}
				}
			}
			answers, err := json.Marshal([]domain.QuestionItemAnswer{answer})
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE questions SET status='answered',answers_json=?,answer_note=?,answered_by=?,answer_seq=?,answered_at=?
 WHERE id=?`, string(answers), verdict.Rationale, actor.DisplayName, seq, at, v.id); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, "UPDATE questions SET status='cancelled',answered_at=? WHERE id=?", at, v.id); err != nil {
			return err
		}
		c.ChangedVerdicts = append(c.ChangedVerdicts, v.id)
	}
	return nil
}
