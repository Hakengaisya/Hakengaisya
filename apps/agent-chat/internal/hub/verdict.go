package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// verdictBoard is the part of a project board a verdict card shows.
type verdictBoard struct {
	Jobs []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	} `json:"jobs"`
	Disputes []verdictDispute `json:"disputes"`
}

type verdictDispute struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	State   string `json:"state"`
	Title   string `json:"title"`
	Checks  map[string]struct {
		Description string `json:"description"`
	} `json:"checks"`
	Claims    []verdictEvidence `json:"claims"`
	Rebuttals []verdictEvidence `json:"rebuttals"`
	Package   *struct {
		Stop      string `json:"stop"`
		Round     int    `json:"round"`
		Proposals []struct {
			Job        string         `json:"job"`
			Commit     string         `json:"commit"`
			Withdrawn  bool           `json:"withdrawn"`
			Counts     map[string]int `json:"counts"`
			MetricWins int            `json:"metric_wins"`
			Score      int            `json:"score"`
		} `json:"proposals"`
		Metrics []struct {
			Check  string `json:"check"`
			Metric string `json:"metric"`
			Better string `json:"better"`
			Values []struct {
				Job   string  `json:"job"`
				Value float64 `json:"value"`
			} `json:"values"`
			Leader string `json:"leader"`
		} `json:"metrics"`
		OpenPoints []struct {
			Claim     string   `json:"claim"`
			Proposal  string   `json:"proposal"`
			Rebuttals []string `json:"rebuttals"`
		} `json:"open_points"`
		Recommendation struct {
			Outcome  string `json:"outcome"`
			Proposal string `json:"proposal"`
			Reason   string `json:"reason"`
		} `json:"recommendation"`
		Digest string `json:"digest"`
	} `json:"package"`
}

// verdictEvidence is a claim or rebuttal and the check it rests on.
type verdictEvidence struct {
	ID    string `json:"id"`
	Check string `json:"check"`
}

var verdictStops = map[string]string{
	"converged":  "no open points remain",
	"max_rounds": "the round limit was reached",
	"no_shrink":  "the open points stopped shrinking",
	"owner":      "the owner escalated it",
	"withdrawn":  "only one proposal remains",
}

// Claim statuses in the order the card lists them.
var verdictCounts = []string{"supported", "refuted", "contested", "unverified", "superseded", "withdrawn", "pending"}

const verdictRationale = "Your answer note is the mandatory written rationale; it is recorded with the verdict."

// verdictQuestion builds the generic choice card the owner answers in chat.
func verdictQuestion(slug, owner string, board verdictBoard, d verdictDispute) domain.AskUserInput {
	p := d.Package
	titles := map[string]string{}
	for _, j := range board.Jobs {
		titles[j.ID] = j.Title
	}
	rec := p.Recommendation
	var b strings.Builder
	fmt.Fprintf(&b, "Stopped in round %d: %s.\nProposals:\n", p.Round, verdictStops[p.Stop])
	options := []domain.QuestionOption{}
	for _, pr := range p.Proposals {
		fmt.Fprintf(&b, "- %s %s", pr.Job, titles[pr.Job])
		if pr.Commit != "" {
			fmt.Fprintf(&b, " @%s", pr.Commit[:min(12, len(pr.Commit))])
		}
		if pr.Withdrawn {
			b.WriteString(": withdrawn\n")
			continue
		}
		counts := []string{}
		for _, status := range verdictCounts {
			if n := pr.Counts[status]; n > 0 {
				counts = append(counts, fmt.Sprintf("%d %s", n, status))
			}
		}
		if len(counts) == 0 {
			counts = append(counts, "no claims")
		}
		if pr.MetricWins > 0 {
			counts = append(counts, fmt.Sprintf("%d metric win(s)", pr.MetricWins))
		}
		fmt.Fprintf(&b, ": score %d; %s\n", pr.Score, strings.Join(counts, ", "))
		if pr.Commit != "" {
			options = append(options, domain.QuestionOption{
				ID: "adopt:" + pr.Job, Label: strings.TrimSpace("Adopt " + pr.Job + " " + titles[pr.Job]),
				Recommended: rec.Outcome == "adopt" && rec.Proposal == pr.Job,
			})
		}
	}
	if len(p.Metrics) > 0 {
		b.WriteString("Metrics:\n")
		for _, m := range p.Metrics {
			fmt.Fprintf(&b, "- %s %s", m.Check, m.Metric)
			if m.Better != "" {
				fmt.Fprintf(&b, " (%s is better)", m.Better)
			}
			values := make([]string, 0, len(m.Values))
			for _, v := range m.Values {
				values = append(values, v.Job+" "+strconv.FormatFloat(v.Value, 'f', -1, 64))
			}
			fmt.Fprintf(&b, ": %s", strings.Join(values, ", "))
			if m.Leader != "" {
				fmt.Fprintf(&b, "; point to %s", m.Leader)
			}
			b.WriteString("\n")
		}
	}
	checks := map[string]bool{}
	checkOf := func(evidence []verdictEvidence, id string) string {
		for _, c := range evidence {
			if c.ID == id {
				checks[c.Check] = true
				return c.Check
			}
		}
		return ""
	}
	if len(p.OpenPoints) == 0 {
		b.WriteString("Open points: none.\n")
	} else {
		b.WriteString("Open points:\n")
		for _, o := range p.OpenPoints {
			fmt.Fprintf(&b, "- %s of %s on %s", o.Claim, o.Proposal, checkOf(d.Claims, o.Claim))
			against := []string{}
			for _, id := range o.Rebuttals {
				against = append(against, id+" on "+checkOf(d.Rebuttals, id))
			}
			if len(against) > 0 {
				fmt.Fprintf(&b, ", contradicted by %s", strings.Join(against, ", "))
			}
			b.WriteString("\n")
		}
	}
	fmt.Fprintf(&b, "Recommendation: %s", rec.Outcome)
	if rec.Proposal != "" {
		b.WriteString(" " + rec.Proposal)
	}
	fmt.Fprintf(&b, ". %s.\n", rec.Reason)
	if len(checks) > 0 {
		b.WriteString("Checks used by open points:\n")
		names := make([]string, 0, len(checks))
		for name := range checks {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			fmt.Fprintf(&b, "- %s: %s\n", name, d.Checks[name].Description)
		}
	}
	// Keep the rationale instruction even when a large package must be shortened.
	body := b.String()
	if room := 2000 - utf8.RuneCountInString(verdictRationale) - 2; utf8.RuneCountInString(body) > room {
		body = string([]rune(body)[:room-1]) + "…\n"
	}
	noCustom := false
	return domain.AskUserInput{
		Room: slug, MemberID: owner, Blocking: true, Kind: domain.QuestionKindChoice,
		Title:       fmt.Sprintf("Dispute %s: verdict needed", d.ID),
		Description: body + verdictRationale,
		Questions: []domain.QuestionItemInput{{
			ID: "verdict", Kind: domain.QuestionKindChoice, Prompt: "Choose the verdict for " + d.Title,
			AllowCustom: &noCustom,
			Options: append(options,
				domain.QuestionOption{ID: "split", Label: "Split: record the open points as spikes", Recommended: rec.Outcome == "split"},
				domain.QuestionOption{ID: "defer", Label: "Defer: park the dispute until it is reopened"},
			),
		}},
		Verdict: &domain.VerdictRef{Project: slug, Dispute: d.ID, Version: d.Version, PackageDigest: p.Digest},
	}
}

// ensureVerdictCards opens the owner's verdict card for every dispute version awaiting a verdict.
// It runs wherever the arena worker is kicked, so a card lost between a board commit and its
// creation appears on the next board read. A card is a Hub action, so no caller's scope applies.
func (s *Service) ensureVerdictCards(slug string, raw json.RawMessage) error {
	var board verdictBoard
	if err := json.Unmarshal(raw, &board); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, d := range board.Disputes {
		if d.State != "decision" || d.Package == nil {
			continue
		}
		found, err := s.store.HasVerdictCard(ctx, slug, d.ID, d.Version)
		if err != nil {
			return err
		}
		if found {
			continue
		}
		owner := "human_" + slug
		if _, err := s.store.GetMember(ctx, slug, owner); err != nil {
			human, err := s.store.EnsureHumanMember(ctx, slug, "Human")
			if err != nil {
				return err
			}
			owner = human.MemberID
		}
		q, msg, room, _, err := s.store.CreateQuestion(ctx, verdictQuestion(slug, owner, board, d))
		if err != nil {
			return err
		}
		s.emit("message.created", room.Slug, msg)
		s.emit("question.created", room.Slug, q)
		s.emit("room.updated", room.Slug, room)
	}
	return nil
}

func (s *Service) disputeVersion(ctx context.Context, project, dispute string) (int, error) {
	view, err := s.store.Company(ctx, project)
	if err != nil {
		return 0, err
	}
	var board verdictBoard
	if err := json.Unmarshal(view.Board, &board); err != nil {
		return 0, err
	}
	for _, d := range board.Disputes {
		if d.ID == dispute {
			return d.Version, nil
		}
	}
	return 0, nil
}

// answerVerdict applies the owner's answer to a verdict card as dispute_verdict. The board commit
// answers the card in its own transaction, so card and board cannot disagree.
func (s *Service) answerVerdict(ctx context.Context, q domain.Question, in domain.AnswerQuestionInput) (domain.AnswerQuestionResult, error) {
	var empty domain.AnswerQuestionResult
	if domain.Scope(ctx) != nil {
		return empty, domain.NewError(domain.ErrPermissionDenied, "Only the owner decides a dispute.", "")
	}
	if q.Status != domain.QuestionOpen {
		return empty, domain.NewError(domain.ErrQuestionClosed, fmt.Sprintf("question %s is already %s", q.ID, q.Status), "")
	}
	ref, err := s.store.VerdictCard(ctx, q.ID)
	if err != nil {
		return empty, err
	}
	answers, note, err := domain.ValidateQuestionAnswers(q.Items, in.Answers, in.Note)
	if err != nil {
		return empty, err
	}
	stale := func() bool {
		version, err := s.disputeVersion(ctx, ref.Project, ref.Dispute)
		return err == nil && version != ref.Version
	}
	conflict := domain.NewError(domain.ErrRoomMismatch, "This dispute changed after the card was opened. Refresh before deciding.", "")
	if stale() {
		return empty, conflict
	}
	// One choice item without free text: exactly one option is selected.
	outcome, proposal, _ := strings.Cut(answers[0].SelectedOptionIDs[0], ":")
	change := map[string]any{"op": "dispute_verdict", "dispute": ref.Dispute, "version": ref.Version, "outcome": outcome, "rationale": note}
	if proposal != "" {
		change["proposal"] = proposal
	}
	body, err := json.Marshal(change)
	if err != nil {
		return empty, err
	}
	view, err := s.companyAction(ctx, ref.Project, "", "", true, false, body, nil, nil, false)
	if err != nil {
		if stale() {
			return empty, conflict
		}
		return empty, err
	}
	fresh, err := s.store.GetQuestion(ctx, q.ID)
	if err != nil {
		return empty, err
	}
	read, err := s.store.ReadMessages(ctx, domain.ReadMessagesInput{Room: ref.Project, AfterSeq: view.Receipt.Seq - 1, Limit: 1})
	if err != nil {
		return empty, err
	}
	result := domain.AnswerQuestionResult{Question: fresh, RoomState: read.RoomState}
	if len(read.Messages) == 1 && read.Messages[0].Seq == view.Receipt.Seq {
		result.ReplyMessage = read.Messages[0]
	}
	return result, nil
}

// emitVerdict publishes a verdict card closed by a board commit.
func (s *Service) emitVerdict(ctx context.Context, id string) {
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	q, err := s.store.GetQuestion(readCtx, id)
	if err != nil {
		return
	}
	s.emit("question.updated", q.RoomSlug, q)
	if read, err := s.store.ReadMessages(readCtx, domain.ReadMessagesInput{Room: q.RoomSlug, AfterSeq: q.MessageSeq - 1, Limit: 1}); err == nil && len(read.Messages) == 1 && read.Messages[0].Seq == q.MessageSeq {
		s.emit("message.updated", q.RoomSlug, read.Messages[0])
	}
	s.broker.NotifyQuestion(id)
}
