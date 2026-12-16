package hub_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
	"github.com/agent-chat/agent-chat/internal/hub"
	"github.com/agent-chat/agent-chat/internal/store"
)

// verdictHub holds a dispute whose checks have run: Alpha's claim is supported and Beta's refuted.
type verdictHub struct {
	*channelHub
	dbPath               string
	ctxA                 context.Context
	accessA              *domain.Access
	dispute, alpha, beta string
}

type verdictTestJob struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	State   string `json:"state"`
	Dispute string `json:"dispute"`
}

type verdictTestBoard struct {
	Revision int64            `json:"revision"`
	Jobs     []verdictTestJob `json:"jobs"`
	Disputes []struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
		State   string `json:"state"`
		Verdict *struct {
			Outcome       string `json:"outcome"`
			Proposal      string `json:"proposal"`
			Revision      int64  `json:"revision"`
			PackageDigest string `json:"package_digest"`
		} `json:"verdict"`
	} `json:"disputes"`
}

func newVerdictHub(t *testing.T) *verdictHub {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "company.db")
	st, err := store.OpenWorkspace(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	h := &verdictHub{channelHub: &channelHub{t, hub.NewService(st), st}, dbPath: dbPath}

	repo := filepath.Join(dir, "live")
	if out, err := exec.Command("git", "init", "-q", "-b", "main", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(repo, "check.js"), []byte("console.log('METRIC ops=7')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	arenaGit(t, repo, "add", ".")
	arenaGit(t, repo, "commit", "-q", "-m", "base")
	arenaGit(t, repo, "remote", "add", "origin", "https://example.invalid/app.git")
	base := arenaGit(t, repo, "rev-parse", "HEAD")
	if _, err := h.svc.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{Workspace: &repo}); err != nil {
		t.Fatal(err)
	}

	ctxA, a := h.grant("", "Alpha", "lead", "delivery")
	ctxB, b := h.grant("", "Beta", "lead", "delivery")
	for _, j := range []struct {
		ctx           context.Context
		name, session string
	}{{ctxA, "Alpha", "s-a"}, {ctxB, "Beta", "s-b"}} {
		if _, err := h.svc.JoinRoom(j.ctx, domain.JoinRoomInput{Room: "delivery", AgentName: j.name, MCPSessionID: j.session}); err != nil {
			t.Fatal(err)
		}
	}
	h.ctxA, h.accessA = ctxA, a
	seatA, seatB := a.Seats["delivery"], b.Seats["delivery"]
	h.act(ctx, "", "", map[string]any{"op": "open", "title": "Payments", "member": seatA})
	h.act(ctx, "", "", map[string]any{"op": "department", "title": "Alpha", "member": seatA, "capacity": 1})
	h.act(ctx, "", "", map[string]any{"op": "department", "title": "Beta", "member": seatB, "capacity": 1})
	h.act(ctx, "", "", map[string]any{
		"op": "dispute_open", "title": "Digest", "acceptance": "Pick the faster digest",
		"base":      map[string]any{"repository": "https://example.invalid/app", "commit": base},
		"checks":    map[string]any{"pass": map[string]any{"argv": []string{"node", "check.js"}, "description": "Throughput", "metric": "ops"}, "fail": map[string]any{"argv": []string{"node", "-e", "process.exit(2)"}, "description": "Fails"}},
		"proposals": []map[string]any{{"department": "D2", "title": "a", "worker": seatA}, {"department": "D3", "title": "b", "worker": seatB}},
	})
	b0 := h.board()
	h.dispute = b0.Disputes[0].ID
	ids := []string{}
	for _, j := range b0.Jobs {
		if j.Dispute == h.dispute {
			ids = append(ids, j.ID)
		}
	}
	if len(ids) != 2 {
		t.Fatalf("expected two proposal jobs, got %+v", b0.Jobs)
	}
	h.alpha, h.beta = ids[0], ids[1]
	h.act(ctxA, seatA, "s-a", map[string]any{"op": "start", "id": h.alpha, "version": h.job(h.alpha).Version})
	h.act(ctxB, seatB, "s-b", map[string]any{"op": "start", "id": h.beta, "version": h.job(h.beta).Version})
	h.act(ctxA, seatA, "s-a", map[string]any{"op": "dispute_submit", "dispute": h.dispute, "id": h.alpha, "commit": base,
		"claims": []map[string]any{{"text": "Fast", "check": "pass", "expect": map[string]any{"metric": "ops", "op": ">=", "value": 7}}}})
	h.act(ctxB, seatB, "s-b", map[string]any{"op": "dispute_submit", "dispute": h.dispute, "id": h.beta, "commit": base,
		"claims": []map[string]any{{"text": "Passes", "check": "fail", "expect": map[string]any{"exit": 0}}}})
	waitFor(t, "runner results", func() bool {
		var runs arenaTestBoard
		view, err := h.svc.CompanyBoard(ctx, "delivery")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(view.Board, &runs); err != nil {
			t.Fatal(err)
		}
		for _, r := range runs.Disputes[0].Runs {
			if r.Status == "pending" {
				return false
			}
		}
		return runs.Disputes[0].Phase == "rebut"
	})
	return h
}

func (h *verdictHub) act(ctx context.Context, seat, session string, change map[string]any) {
	h.t.Helper()
	if err := h.try(ctx, seat, session, change); err != nil {
		h.t.Fatal(err)
	}
}

func (h *verdictHub) try(ctx context.Context, seat, session string, change map[string]any) error {
	body, _ := json.Marshal(change)
	_, err := h.svc.CompanyAction(ctx, "delivery", seat, session, seat == "", body)
	return err
}

func (h *verdictHub) board() verdictTestBoard {
	h.t.Helper()
	view, err := h.svc.CompanyBoard(context.Background(), "delivery")
	if err != nil {
		h.t.Fatal(err)
	}
	var b verdictTestBoard
	if err := json.Unmarshal(view.Board, &b); err != nil {
		h.t.Fatal(err)
	}
	return b
}

func (h *verdictHub) job(id string) verdictTestJob {
	h.t.Helper()
	for _, j := range h.board().Jobs {
		if j.ID == id {
			return j
		}
	}
	h.t.Fatalf("no job %s", id)
	return verdictTestJob{}
}

func (h *verdictHub) disputeVersion() int {
	h.t.Helper()
	return h.board().Disputes[0].Version
}

// cards returns every verdict card in the dispute's channel, newest first.
func (h *verdictHub) cards() []domain.Question {
	h.t.Helper()
	all, err := h.svc.ListQuestions(context.Background(), domain.ListQuestionsInput{Room: "delivery", Status: "all"})
	if err != nil {
		h.t.Fatal(err)
	}
	out := []domain.Question{}
	for _, q := range all {
		if q.Verdict {
			out = append(out, q)
		}
	}
	return out
}

func (h *verdictHub) openCards() []domain.Question {
	h.t.Helper()
	open := []domain.Question{}
	for _, q := range h.cards() {
		if q.Status == domain.QuestionOpen {
			open = append(open, q)
		}
	}
	return open
}

func (h *verdictHub) openCard() domain.Question {
	h.t.Helper()
	open := h.openCards()
	if len(open) != 1 {
		h.t.Fatalf("expected exactly one open verdict card, got %+v", open)
	}
	return open[0]
}

func verdictAnswer(option string) []domain.QuestionItemAnswer {
	return []domain.QuestionItemAnswer{{QuestionID: "verdict", SelectedOptionIDs: []string{option}}}
}

func errCode(err error) domain.ErrorCode {
	if de, ok := domain.AsError(err); ok {
		return de.Code
	}
	return ""
}

func TestVerdictCardOpensOnceOnTheOwnerSideAtAnExhaustedTurnBudget(t *testing.T) {
	ctx := context.Background()
	h := newVerdictHub(t)
	room, err := h.svc.GetRoom(ctx, "delivery")
	if err != nil {
		t.Fatal(err)
	}
	limit := room.AutoTurnsUsed + 1
	if _, err := h.svc.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{MaxAutoTurns: &limit}); err != nil {
		t.Fatal(err)
	}
	h.post(h.ctxA, h.accessA, "delivery", "Waiting for the owner.")
	if room, err = h.svc.GetRoom(ctx, "delivery"); err != nil || room.AutoTurnsUsed < room.MaxAutoTurns {
		t.Fatalf("the AI turn budget is not used up: %+v %v", room, err)
	}
	used := room.AutoTurnsUsed

	h.act(ctx, "", "", map[string]any{"op": "dispute_escalate", "dispute": h.dispute})
	card := h.openCard()
	h.board()
	h.board()
	if n := len(h.cards()); n != 1 {
		t.Fatalf("board reads opened %d verdict cards", n)
	}
	after, err := h.svc.GetRoom(ctx, "delivery")
	if err != nil {
		t.Fatal(err)
	}
	if after.AutoTurnsUsed != used || after.HumanLastReadSeq >= card.MessageSeq {
		t.Fatalf("the card spent the owner's turn: used %d -> %d, owner read %d, card %d", used, after.AutoTurnsUsed, after.HumanLastReadSeq, card.MessageSeq)
	}
	options := []string{}
	recommended := ""
	for _, o := range card.Items[0].Options {
		options = append(options, o.ID)
		if o.Recommended {
			recommended = o.ID
		}
	}
	want := []string{"adopt:" + h.alpha, "adopt:" + h.beta, "split", "defer"}
	if !card.Blocking || card.MemberID != "human_delivery" || card.Kind != domain.QuestionKindChoice || card.Title != "Dispute "+h.dispute+": verdict needed" ||
		len(card.Items) != 1 || card.Items[0].ID != "verdict" || card.Items[0].AllowCustom || !slices.Equal(options, want) || recommended != "adopt:"+h.alpha {
		t.Fatalf("unexpected verdict card: %+v", card)
	}
	for _, part := range []string{"the owner escalated it", "score 1", "1 supported", "1 refuted", "Open points: none", "Recommendation: adopt " + h.alpha, "mandatory written rationale"} {
		if !strings.Contains(card.Description, part) {
			t.Fatalf("the card description lacks %q:\n%s", part, card.Description)
		}
	}

	preview, err := h.svc.DeletionPreview(ctx, "delivery")
	if err != nil || preview.LinkedCards != 1 || preview.Blocked == "" {
		t.Fatalf("the open verdict card does not block deletion: %+v %v", preview, err)
	}
	_, err = h.svc.UpdateRoom(ctx, "delivery", domain.UpdateRoomInput{Channel: &domain.Channel{ChannelType: "roadmap"}})
	if err == nil || !strings.Contains(err.Error(), "awaiting a verdict") {
		t.Fatalf("a channel with an open verdict card changed its type: %v", err)
	}
}

func TestVerdictCardRefusesScopedStaleAndUnreasonedAnswersAndGenericCancel(t *testing.T) {
	ctx := context.Background()
	h := newVerdictHub(t)
	h.act(ctx, "", "", map[string]any{"op": "dispute_escalate", "dispute": h.dispute})
	card := h.openCard()
	version := h.disputeVersion()
	answer := func(ctx context.Context, option, note string) error {
		_, err := h.svc.AnswerQuestion(ctx, domain.AnswerQuestionInput{QuestionID: card.ID, Answers: verdictAnswer(option), Note: note})
		return err
	}

	if err := answer(h.ctxA, "adopt:"+h.alpha, "Alpha wins"); errCode(err) != domain.ErrPermissionDenied {
		t.Fatalf("a scoped seat answered the verdict card: %v", err)
	}
	if err := answer(ctx, "adopt:"+h.alpha, "  "); err == nil || !strings.Contains(err.Error(), "written rationale") {
		t.Fatalf("a verdict without a rationale was accepted: %v", err)
	}
	if _, err := h.svc.CancelQuestion(ctx, card.ID); err == nil {
		t.Fatal("a generic cancel closed the verdict card")
	}
	if h.openCard().ID != card.ID || h.disputeVersion() != version {
		t.Fatal("a refused answer changed the card or the dispute")
	}

	// A card left behind for an older dispute version, as after a restore, must not decide the current one.
	db, err := sql.Open("sqlite", h.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE verdict_cards SET version=version-1 WHERE question_id=?", card.ID); err != nil {
		t.Fatal(err)
	}
	if err := answer(ctx, "adopt:"+h.alpha, "Alpha wins"); errCode(err) != domain.ErrRoomMismatch {
		t.Fatalf("a stale verdict card was not refused as a conflict: %v", err)
	}
	// Read the stored board directly: a board read would already open the missing card.
	view, err := h.st.Company(ctx, "delivery")
	if err != nil {
		t.Fatal(err)
	}
	var stored verdictTestBoard
	if err := json.Unmarshal(view.Board, &stored); err != nil {
		t.Fatal(err)
	}
	if d := stored.Disputes[0]; d.State != "decision" || d.Version != version {
		t.Fatalf("a stale card changed the dispute: %+v", d)
	}
	// Reading the board opens the card the current version lacks.
	h.board()
	if open := h.openCards(); len(open) != 2 {
		t.Fatalf("expected the stale card and one for the current version, got %+v", open)
	}

	h.act(ctx, "", "", map[string]any{"op": "dispute_cancel", "dispute": h.dispute})
	for _, q := range h.cards() {
		if q.Status != domain.QuestionCancelled {
			t.Fatalf("dispute_cancel left verdict card %s %s", q.ID, q.Status)
		}
	}
	if err := answer(ctx, "defer", "Too late"); errCode(err) != domain.ErrQuestionClosed {
		t.Fatalf("a cancelled verdict card accepted an answer: %v", err)
	}
}

func TestVerdictCardAdoptCommitsTheVerdictAndTheCardTogether(t *testing.T) {
	ctx := context.Background()
	h := newVerdictHub(t)
	h.act(ctx, "", "", map[string]any{"op": "dispute_escalate", "dispute": h.dispute})
	card := h.openCard()
	betaVersion := h.job(h.beta).Version

	res, err := h.svc.AnswerQuestion(ctx, domain.AnswerQuestionInput{QuestionID: card.ID, Answers: verdictAnswer("adopt:" + h.alpha), Note: "Alpha meets the throughput check"})
	if err != nil {
		t.Fatal(err)
	}
	b := h.board()
	d := b.Disputes[0]
	if d.State != "adopted" || d.Verdict == nil || d.Verdict.Proposal != h.alpha || d.Verdict.Revision != b.Revision {
		t.Fatalf("the verdict was not applied: %+v", d)
	}
	if beta := h.job(h.beta); beta.State != "stopping" || beta.Version != betaVersion+1 {
		t.Fatalf("the losing proposal did not get a stop request in the verdict revision: %+v", beta)
	}
	seq, err := h.st.CompanyEventSeq(ctx, "delivery", d.Verdict.Revision)
	if err != nil {
		t.Fatal(err)
	}
	q := res.Question
	if q.Status != domain.QuestionAnswered || len(q.Answers) != 1 || !slices.Equal(q.Answers[0].SelectedOptionIDs, []string{"adopt:" + h.alpha}) ||
		q.AnswerNote != "Alpha meets the throughput check" || q.AnswerSeq == nil || *q.AnswerSeq != seq || res.ReplyMessage.Seq != seq {
		t.Fatalf("the card was not answered by the verdict commit %d: %+v reply %d", seq, q, res.ReplyMessage.Seq)
	}
	// The verdict event is the channel's decision record.
	reply := res.ReplyMessage
	if reply.Kind != domain.KindDecision || !reply.IsDecision || !strings.Contains(reply.Content, "Rationale: Alpha meets the throughput check") ||
		d.Verdict.PackageDigest == "" || !strings.Contains(reply.Content, "Decision package "+d.Verdict.PackageDigest) {
		t.Fatalf("the verdict event is not the decision record: %+v", reply)
	}
	decisions, err := h.svc.SearchMessages(ctx, domain.SearchMessagesInput{Room: "delivery", OnlyDecisions: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(decisions.Messages) != 1 || decisions.Messages[0].Seq != seq {
		t.Fatalf("the channel's decisions do not list exactly the verdict: %+v", decisions.Messages)
	}
	if len(h.cards()) != 1 {
		t.Fatal("deciding the dispute opened another card")
	}
}

func TestVerdictGivenOnTheBoardClosesTheCardAndAReopenedDisputeGetsANewOne(t *testing.T) {
	ctx := context.Background()
	h := newVerdictHub(t)
	h.act(ctx, "", "", map[string]any{"op": "dispute_escalate", "dispute": h.dispute})
	first := h.openCard()
	h.act(ctx, "", "", map[string]any{"op": "dispute_verdict", "dispute": h.dispute, "version": h.disputeVersion(), "outcome": "defer", "rationale": "Wait for the load test"})
	q, err := h.svc.GetQuestion(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if q.Status != domain.QuestionAnswered || !slices.Equal(q.Answers[0].SelectedOptionIDs, []string{"defer"}) || q.AnswerNote != "Wait for the load test" {
		t.Fatalf("a board verdict did not answer the card: %+v", q)
	}

	h.act(ctx, "", "", map[string]any{"op": "dispute_reopen", "dispute": h.dispute, "version": h.disputeVersion()})
	h.act(ctx, "", "", map[string]any{"op": "dispute_escalate", "dispute": h.dispute})
	second := h.openCard()
	if second.ID == first.ID || len(h.cards()) != 2 {
		t.Fatalf("the reopened dispute did not get its own card: %+v", h.cards())
	}
}
