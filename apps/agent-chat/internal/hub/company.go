package hub

import (
	"bytes"
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

//go:embed policy
var roomPolicy embed.FS

type companyChange struct {
	Board    json.RawMessage `json:"board"`
	Revision int64           `json:"revision"`
	Message  string          `json:"message"`
	Targets  []string        `json:"targets"`
	Error    string          `json:"error"`
}

// Run only the controller bundled at build time. Room data travels as encoded JSON.
func applyCompanyPolicy(ctx context.Context, input any) (companyChange, error) {
	var result companyChange
	bundle, err := roomPolicy.ReadFile("policy/company.cjs")
	if err != nil {
		return result, fmt.Errorf("missing company policy, run npm run company:build")
	}
	data, err := json.Marshal(input)
	if err != nil {
		return result, err
	}
	child, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(child, "node", "--input-type=commonjs", "-")
	hideWindowAttr(cmd)
	cmd.Env = []string{}
	for _, k := range []string{"PATH", "SystemRoot", "TEMP", "TMP", "LANG", "HOME", "USERPROFILE"} {
		if v, ok := os.LookupEnv(k); ok {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	var code bytes.Buffer
	code.WriteString("globalThis.companyRequest = JSON.parse(Buffer.from('")
	code.WriteString(base64.StdEncoding.EncodeToString(data))
	code.WriteString("','base64').toString('utf8'));\n")
	code.Write(bundle)
	cmd.Stdin = &code
	out, err := cmd.Output()
	if err != nil {
		return result, fmt.Errorf("company policy engine unavailable, verify Node 24 and the bundled build: %w", err)
	}
	if err = json.Unmarshal(out, &result); err != nil {
		return result, err
	}
	if result.Error != "" {
		return result, domain.NewError(domain.ErrInvalidArgument, result.Error, "Refresh company_board before retrying.")
	}
	if result.Revision <= 0 || len(result.Board) == 0 || result.Message == "" {
		return result, fmt.Errorf("invalid controller output")
	}
	return result, nil
}

// Keep the controller journals in SQLite and return compact assignment data.
func publicCompany(view domain.CompanyView) (domain.CompanyView, error) {
	if len(view.Board) == 0 {
		return view, nil
	}
	var board map[string]json.RawMessage
	if err := json.Unmarshal(view.Board, &board); err != nil {
		return domain.CompanyView{}, err
	}
	var jobs []map[string]json.RawMessage
	if err := json.Unmarshal(board["jobs"], &jobs); err != nil {
		return domain.CompanyView{}, err
	}
	for _, job := range jobs {
		delete(job, "run")
		delete(job, "binding")
	}
	delete(board, "sessions")
	board["jobs"], _ = json.Marshal(jobs)
	view.Board, _ = json.Marshal(board)
	return view, nil
}

func (s *Service) CompanyBoard(ctx context.Context, slug string) (domain.CompanyView, error) {
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return domain.CompanyView{}, err
	}
	view, err := s.store.Company(ctx, room.Slug)
	if err != nil {
		return domain.CompanyView{}, err
	}
	return publicCompany(view)
}

func (s *Service) CompanyAction(ctx context.Context, slug, memberID, session string, owner bool, change json.RawMessage) (domain.CompanyView, error) {
	var empty domain.CompanyView
	if !json.Valid(change) || len(change) > 32*1024 || !bytes.HasPrefix(bytes.TrimSpace(change), []byte("{")) {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Supply an action up to 32 KiB", "")
	}
	room, err := s.store.GetRoom(ctx, slug)
	if err != nil {
		return empty, err
	}
	if room.Archived {
		return empty, domain.NewError(domain.ErrRoomPaused, "Restore this archived room before making changes.", "")
	}
	if owner {
		memberID = "human_" + room.Slug
		if _, err := s.store.GetMember(ctx, room.Slug, memberID); err != nil {
			human, hErr := s.store.EnsureHumanMember(ctx, room.Slug, "Human")
			if hErr != nil {
				return empty, hErr
			}
			memberID = human.MemberID
		}
	}
	actor, err := s.store.GetMember(ctx, room.Slug, memberID)
	if err != nil {
		return empty, err
	}
	if actor.Removed || actor.IsHuman != owner || (!owner && (session == "" || session != actor.MCPSessionID || actor.Status == domain.StatusOffline || actor.Muted)) {
		return empty, domain.NewError(domain.ErrInvalidArgument, "Join the room from the acting session first.", "")
	}
	for attempt := 0; attempt < 3; attempt++ {
		view, err := s.store.Company(ctx, room.Slug)
		if err != nil {
			return empty, err
		}
		members, err := s.store.ListMembers(ctx, room.Slug, false)
		if err != nil {
			return empty, err
		}
		result, err := applyCompanyPolicy(ctx, map[string]any{"room": room.Slug, "actor": memberID, "human": owner, "board": view.Board, "change": change, "roster": members})
		if err != nil {
			return empty, err
		}
		commit := &domain.CompanyCommit{Revision: result.Revision, Board: result.Board, Targets: result.Targets, Roster: members, Session: session, Action: change}
		// Empty mentions on a human chat normally broadcast. Keep this activity local to its recipients.
		if len(commit.Targets) == 0 {
			commit.Targets = []string{"company:no-recipient"}
		}
		names := []string{}
		for _, id := range result.Targets {
			for _, m := range members {
				if m.MemberID == id {
					names = append(names, "@"+m.DisplayName)
				}
			}
		}
		body := strings.TrimSpace(strings.Join(names, " ") + " " + result.Message)
		posted, err := s.PostMessage(ctx, domain.PostMessageInput{Room: room.Slug, MemberID: memberID, Kind: domain.KindChat, Content: body, Company: commit})
		if de, ok := domain.AsError(err); ok && de.Code == domain.ErrRoomMismatch && attempt < 2 {
			continue
		}
		if err != nil {
			return empty, err
		}
		if !posted.Posted {
			return empty, fmt.Errorf("company event was not committed")
		}
		return publicCompany(domain.CompanyView{Revision: result.Revision, Board: result.Board})
	}
	return empty, domain.NewError(domain.ErrRoomMismatch, "Concurrent change, refresh the project.", "")
}
