package store_test

import (
	"context"
	"slices"
	"testing"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// D45: a human message that mentions nobody follows the channel reply mode, and a human reply
// wakes only the agent it answers. Alpha and Beta reply to the same request; Gamma is an
// unrelated team in the same channel.
func TestHumanReplyPath(t *testing.T) {
	ctx := context.Background()
	s, _ := openTestStore(t)
	join := func(name string) domain.Member {
		res, err := s.JoinRoom(ctx, domain.JoinRoomInput{Room: "general", AgentName: name, ClientType: "codex", ConversationRef: "conv-" + name, AutoWake: true})
		if err != nil {
			t.Fatalf("join %s: %v", name, err)
		}
		return res.Member
	}
	alpha, beta, gamma := join("Alpha"), join("Beta"), join("Gamma")
	agents := []domain.Member{alpha, beta, gamma}
	owner, err := s.EnsureHumanMember(ctx, "general", "Owner")
	if err != nil {
		t.Fatalf("owner: %v", err)
	}

	var latest int64
	post := func(author domain.Member, content string, replyTo *int64) domain.Message {
		t.Helper()
		res, _, _, err := s.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: author.MemberID, Content: content, ReplyToSeq: replyTo})
		if err != nil || !res.Posted {
			t.Fatalf("post %q: res=%+v err=%v", content, res, err)
		}
		latest = res.Message.Seq
		return *res.Message
	}
	// Names with a queued wake for the latest message; the queue is cleared afterwards.
	woken := func() []string {
		t.Helper()
		pending, err := s.PendingWakes(ctx)
		if err != nil {
			t.Fatalf("pending wakes: %v", err)
		}
		var names []string
		for _, p := range pending {
			for _, a := range agents {
				if a.MemberID == p.MemberID {
					names = append(names, a.DisplayName)
				}
			}
			if _, err := s.MarkRead(ctx, "general", p.MemberID, latest); err != nil {
				t.Fatalf("mark read: %v", err)
			}
		}
		slices.Sort(names)
		return names
	}
	expectWoken := func(step string, want ...string) {
		t.Helper()
		if got := woken(); !slices.Equal(got, want) {
			t.Fatalf("%s: woken %v, want %v", step, got, want)
		}
	}
	seq := func(m domain.Message) *int64 { return &m.Seq }

	room, err := s.GetRoom(ctx, "general")
	if err != nil || room.ReplyMode != domain.ReplyModeDuty {
		t.Fatalf("default reply mode: room=%+v err=%v", room, err)
	}

	// No duty member can be assigned yet, so a duty channel wakes every AI.
	request := post(owner, "Plan the release", nil)
	if len(request.Mentions) != 0 || request.MentionsOnly {
		t.Fatalf("unaddressed request stored as %+v", request)
	}
	expectWoken("unaddressed message", "Alpha", "Beta", "Gamma")

	// Two overlapping replies wake nobody.
	alphaReply := post(alpha, "I will take it", seq(request))
	betaReply := post(beta, "I will take it too", seq(request))
	expectWoken("agent replies")

	// The owner corrects Alpha by replying to Alpha's message: only Alpha wakes.
	correction := post(owner, "Not the installer, the release notes", seq(alphaReply))
	if !slices.Equal(correction.Mentions, []string{alpha.MemberID}) {
		t.Fatalf("correction mentions %v, want Alpha", correction.Mentions)
	}
	expectWoken("reply to Alpha", "Alpha")

	// An explicit mention outranks the reply target.
	post(owner, "@Gamma can you check this?", seq(betaReply))
	expectWoken("reply naming Gamma", "Gamma")

	// An agent's reply is not addressed to the agent it answers.
	if m := post(beta, "Alpha, I can review it", seq(alphaReply)); len(m.Mentions) != 0 {
		t.Fatalf("agent reply mentions %v, want none", m.Mentions)
	}
	expectWoken("agent reply")

	// Editing the correction keeps it addressed to Alpha.
	edited, err := s.EditMessage(ctx, domain.EditMessageInput{Room: "general", Seq: correction.Seq, MemberID: owner.MemberID, Content: "Not the installer: the release notes"})
	if err != nil || !slices.Equal(edited.Mentions, []string{alpha.MemberID}) {
		t.Fatalf("edited correction: %+v err=%v", edited, err)
	}

	bad := "nobody"
	if _, _, err := s.UpdateRoom(ctx, "general", domain.UpdateRoomInput{ReplyMode: &bad}); err == nil {
		t.Fatalf("expected an invalid reply mode to be rejected")
	} else if de, ok := domain.AsError(err); !ok || de.Code != domain.ErrInvalidArgument {
		t.Fatalf("invalid reply mode error: %v", err)
	}
	mentionsMode := domain.ReplyModeMentions
	if room, _, err := s.UpdateRoom(ctx, "general", domain.UpdateRoomInput{ReplyMode: &mentionsMode}); err != nil || room.ReplyMode != domain.ReplyModeMentions {
		t.Fatalf("set mentions mode: room=%+v err=%v", room, err)
	}
	since := latest

	if m := post(owner, "Anyone around?", nil); !m.MentionsOnly || len(m.Mentions) != 0 {
		t.Fatalf("mentions-only message stored as %+v", m)
	}
	expectWoken("unaddressed message, mentions only")
	post(owner, "@all standup in five minutes", nil)
	expectWoken("@all, mentions only", "Alpha", "Beta", "Gamma")
	post(owner, "Use yesterday's draft", seq(alphaReply))
	expectWoken("reply to Alpha, mentions only", "Alpha")

	// Waiting seats see whether each message is addressed to them.
	for _, tc := range []struct {
		seat domain.Member
		want []bool
	}{
		{alpha, []bool{false, true, true}},
		{beta, []bool{false, true, false}},
	} {
		msgs, _, err := s.ReadMessagesForWaiter(ctx, tc.seat, since, false)
		if err != nil || len(msgs) != len(tc.want) {
			t.Fatalf("%s waiter read: %d messages, err=%v", tc.seat.DisplayName, len(msgs), err)
		}
		for i, m := range msgs {
			if m.WakesMe == nil || *m.WakesMe != tc.want[i] {
				t.Fatalf("%s #%d wakes_me=%v, want %v", tc.seat.DisplayName, m.Seq, m.WakesMe, tc.want[i])
			}
		}
	}
}
