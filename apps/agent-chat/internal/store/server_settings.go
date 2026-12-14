package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

func serverTurns(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (int, error) {
	var value int
	err := q.QueryRowContext(ctx, `SELECT COALESCE(d.max_auto_turns,?) FROM workspace_servers w
 LEFT JOIN workspace_turn_defaults d ON d.server_id=w.id WHERE w.id=?`, domain.DefaultMaxAutoTurns, id).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, badInput("Unknown server.")
	}
	return value, err
}

// Creation, defaults and bulk changes are atomic. Limits never reset counters or resume rooms.
func (s *Store) ConfigureServer(ctx context.Context, id string, in domain.ServerSettings) (domain.Server, error) {
	var out domain.Server
	if domain.Scope(ctx) != nil {
		return out, domain.NewError(domain.ErrPermissionDenied, "Only the owner can configure a server.", "")
	}
	creating := id == ""
	if in.Name == nil && (creating || in.MaxAutoTurns == nil) {
		return out, badInput("Supply a server name or a turn limit.")
	}
	if in.ApplyTo != "" && in.ApplyTo != "all" && in.ApplyTo != "following" && in.ApplyTo != "new" {
		return out, badInput("Choose all, following or new for apply_to.")
	}
	if in.ApplyTo != "" && in.MaxAutoTurns == nil {
		return out, badInput("Supply a turn limit.")
	}
	if in.MaxAutoTurns != nil {
		if err := domain.ValidateMaxAutoTurns(*in.MaxAutoTurns); err != nil {
			return out, err
		}
	}
	if in.Name != nil {
		name, err := domain.ValidateDisplayName(*in.Name)
		if err != nil {
			return out, err
		}
		out.Name = name
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if creating {
		id = domain.NewID("s")[2:10]
		if _, err = tx.ExecContext(ctx, "INSERT INTO workspace_servers(id,name) VALUES(?,?)", id, out.Name); err != nil {
			return out, err
		}
	} else {
		var name string
		err = tx.QueryRowContext(ctx, "SELECT name FROM workspace_servers WHERE id=?", id).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return out, badInput("Unknown server.")
		}
		if err != nil {
			return out, err
		}
		if in.Name != nil {
			if _, err = tx.ExecContext(ctx, "UPDATE workspace_servers SET name=? WHERE id=?", out.Name, id); err != nil {
				return out, err
			}
		} else {
			out.Name = name
		}
	}
	out.ID = id
	if in.MaxAutoTurns != nil {
		if _, err = tx.ExecContext(ctx, `INSERT INTO workspace_turn_defaults(server_id,max_auto_turns) VALUES(?,?)
   ON CONFLICT(server_id) DO UPDATE SET max_auto_turns=excluded.max_auto_turns`, id, *in.MaxAutoTurns); err != nil {
			return out, err
		}
		if !creating {
			switch in.ApplyTo {
			case "new":
				_, err = tx.ExecContext(ctx, `UPDATE rooms SET follow_server=0 WHERE server_id=? AND channel_type<>'roadmap' AND follow_server=1 AND max_auto_turns<>?`, id, *in.MaxAutoTurns)
			case "all":
				_, err = tx.ExecContext(ctx, `UPDATE rooms SET max_auto_turns=?,follow_server=1 WHERE server_id=? AND channel_type<>'roadmap'`, *in.MaxAutoTurns, id)
			default:
				_, err = tx.ExecContext(ctx, `UPDATE rooms SET max_auto_turns=? WHERE server_id=? AND follow_server=1 AND channel_type<>'roadmap'`, *in.MaxAutoTurns, id)
			}
			if err != nil {
				return out, err
			}
		}
	}
	if creating {
		if err := seedChannels(ctx, tx, id, id+"-", formatTime(time.Now().UTC())); err != nil {
			return out, err
		}
	}
	if out.MaxAutoTurns, err = serverTurns(ctx, tx, id); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
