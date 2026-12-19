package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/agent-chat/agent-chat/internal/domain"
)

// D50: group speech levels limit AI chat, and queue members share one floor per channel.
func TestSpeechLevelsAndFloor(t *testing.T) {
	ctx := context.Background()
	st, err := OpenWorkspace(ctx, filepath.Join(t.TempDir(), "speech.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	names := []string{"Quiet", "Asked", "Ann", "Bob", "Cid", "Free"}
	access, seat := map[string]string{}, map[string]string{}
	for _, name := range names {
		key, err := st.SaveAccess(ctx, "", domain.Access{Name: name, Role: "lead", ServerID: "home", Channels: []string{"general"}}, false)
		if err != nil {
			t.Fatal(err)
		}
		a, err := st.ResolveAccess(ctx, domain.KeyHash(key))
		if err != nil {
			t.Fatal(err)
		}
		access[name], seat[name] = a.ID, a.Seats["general"]
		if _, _, err := st.SetMemberStatus(ctx, "general", seat[name], domain.StatusListening); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := st.EnsureHumanMember(ctx, "general", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	group := func(name, speech string, members ...string) {
		t.Helper()
		g := domain.AccessGroup{ServerID: "home", Tag: domain.Tag{Name: name}, Speech: speech}
		for _, m := range members {
			g.AccessIDs = append(g.AccessIDs, access[m])
		}
		if _, err := st.SaveGroup(ctx, "", g, false); err != nil {
			t.Fatalf("save group %s: %v", name, err)
		}
	}
	group("Silent", domain.SpeechSilent, "Quiet")
	group("Addressed", domain.SpeechAddressed, "Asked")
	group("Queue", domain.SpeechQueue, "Ann", "Bob", "Cid", "Free")
	group("Open", domain.SpeechFree, "Free")

	type posted struct {
		res domain.PostMessageResult
		err error
	}
	post := func(author, content string, kind domain.MessageKind, replyTo *int64) posted {
		t.Helper()
		id := owner.MemberID
		if author != "Owner" {
			id = seat[author]
		}
		res, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: id, Content: content, Kind: kind, ReplyToSeq: replyTo})
		return posted{res, err}
	}
	accepted := func(step string, p posted) domain.PostMessageResult {
		t.Helper()
		if p.err != nil || !p.res.Posted {
			t.Fatalf("%s: refused: %+v %v", step, p.res, p.err)
		}
		return p.res
	}
	refused := func(step string, p posted, code domain.ErrorCode) {
		t.Helper()
		de, ok := domain.AsError(p.err)
		if !ok || de.Code != code {
			t.Fatalf("%s: want %s, got %+v %v", step, code, p.res, p.err)
		}
	}
	floor := func(step, holder string, line ...string) {
		t.Helper()
		room, err := st.GetRoom(ctx, "general")
		if err != nil {
			t.Fatal(err)
		}
		want := []string{}
		for _, n := range line {
			want = append(want, seat[n])
		}
		got := room.FloorLine
		if got == nil {
			got = []string{}
		}
		if room.FloorHolder != seat[holder] || !slices.Equal(got, want) {
			t.Fatalf("%s: floor %q line %v, want %q %v", step, room.FloorHolder, room.FloorLine, seat[holder], want)
		}
	}
	seq := func(r domain.PostMessageResult) *int64 { return &r.Message.Seq }

	// Silent: no chat, but a pass still goes through.
	refused("silent chat", post("Quiet", "Hello", "", nil), domain.ErrSpeechRestricted)
	accepted("silent pass", post("Quiet", "", domain.KindPass, nil))

	// Addressed: only a reply to a message addressed to the member.
	plain := accepted("owner plain", post("Owner", "Status update please", "", nil))
	refused("addressed without reply", post("Asked", "Here", "", nil), domain.ErrSpeechRestricted)
	named := accepted("owner names Asked", post("Owner", "@Asked what is blocking?", "", nil))
	refused("reply to a message naming someone else", post("Asked", "Nothing", "", seq(accepted("owner names Free", post("Owner", "@Free ping", "", nil)))), domain.ErrSpeechRestricted)
	answer := accepted("reply to own mention", post("Asked", "The installer", "", seq(named)))
	accepted("reply to @all", post("Asked", "Here", "", seq(accepted("owner @all", post("Owner", "@all roll call", "", nil)))))
	accepted("reply to the owner's reply", post("Asked", "Will do", "", seq(accepted("owner replies", post("Owner", "Fix it today", "", seq(answer))))))
	_ = plain

	// Queue: the first speaker takes the floor, others wait in line.
	accepted("Ann takes the floor", post("Ann", "I start", "", nil))
	floor("after Ann", "Ann")
	refused("Bob waits", post("Bob", "Me next", "", nil), domain.ErrFloorTaken)
	refused("Cid waits", post("Cid", "Me too", "", nil), domain.ErrFloorTaken)
	refused("Bob again keeps his place", post("Bob", "Still me", "", nil), domain.ErrFloorTaken)
	floor("line", "Ann", "Bob", "Cid")
	accepted("holder keeps speaking", post("Ann", "Continuing", "", nil))
	accepted("free beats queue", post("Free", "I speak freely", "", nil))
	floor("free member did not take the floor", "Ann", "Bob", "Cid")

	// A pass hands the floor to the next in line and names it for the Hub's notice.
	handoff := accepted("Ann passes", post("Ann", "", domain.KindPass, nil)).FloorHandoff
	if handoff == nil || handoff.Member != seat["Bob"] || handoff.Room != "general" {
		t.Fatalf("pass handoff %+v, want Bob", handoff)
	}
	floor("after Ann's pass", "Bob", "Cid")
	refused("Ann now waits", post("Ann", "One more thing", "", nil), domain.ErrFloorTaken)
	floor("Ann queued", "Bob", "Cid", "Ann")
	if h := accepted("Cid leaves the line", post("Cid", "", domain.KindPass, nil)).FloorHandoff; h != nil {
		t.Fatalf("a waiting member's pass handed the floor to %+v", h)
	}
	floor("Cid left", "Bob", "Ann")

	// The owner's message clears the floor and the line.
	accepted("owner speaks", post("Owner", "Let me decide", "", nil))
	floor("owner cleared", "")
	accepted("Cid takes the free floor", post("Cid", "Proposal", "", nil))
	floor("Cid holds", "Cid")

	// Silence for FloorIdle frees the floor; with nobody waiting, the next speaker takes it.
	idle := func() {
		t.Helper()
		if _, err := st.writer.ExecContext(ctx, `UPDATE speech_floor SET since = ? WHERE room_slug = 'general'`, formatTime(time.Now().UTC().Add(-domain.FloorIdle-time.Second))); err != nil {
			t.Fatal(err)
		}
	}
	idle()
	accepted("Bob takes an idle floor", post("Bob", "Taking over", "", nil))
	floor("Bob holds", "Bob")
	// With someone waiting, an idle floor goes to the first in line, not to a newcomer.
	refused("Ann waits behind Bob", post("Ann", "Next", "", nil), domain.ErrFloorTaken)
	idle()
	refused("Cid cannot jump the line", post("Cid", "Me", "", nil), domain.ErrFloorTaken)
	// The idle holder speaking before the keeper runs does not take the floor back from the line.
	refused("idle holder yields", post("Bob", "Still here", "", nil), domain.ErrFloorTaken)
	handoffs, err := st.ExpireFloors(ctx, time.Now().UTC())
	if err != nil || len(handoffs) != 1 || handoffs[0].Member != seat["Ann"] {
		t.Fatalf("expire handoffs %+v %v, want Ann", handoffs, err)
	}
	floor("expired to Ann", "Ann", "Cid", "Bob")
	if more, err := st.ExpireFloors(ctx, time.Now().UTC()); err != nil || len(more) != 0 {
		t.Fatalf("fresh floor expired again: %+v %v", more, err)
	}
	// An idle floor with nobody in line is freed and still reported, so the People panel refreshes.
	if _, err := st.writer.ExecContext(ctx, `UPDATE speech_floor SET line_json = '[]' WHERE room_slug = 'general'`); err != nil {
		t.Fatal(err)
	}
	idle()
	if freed, err := st.ExpireFloors(ctx, time.Now().UTC()); err != nil || len(freed) != 1 || freed[0].Member != "" || freed[0].Room != "general" {
		t.Fatalf("freed floor not reported: %+v %v", freed, err)
	}
	floor("freed with nobody waiting", "")
	accepted("Ann takes the floor again", post("Ann", "Back", "", nil))
	refused("Cid waits again", post("Cid", "Me", "", nil), domain.ErrFloorTaken)
	floor("Ann holds again", "Ann", "Cid")

	// A floor taken exactly on a whole second expires as a time, not by comparing stored text.
	whole := time.Now().UTC().Truncate(time.Second).Add(-domain.FloorIdle - time.Minute)
	if _, err := st.writer.ExecContext(ctx, `UPDATE speech_floor SET since = ?, line_json = '[]' WHERE room_slug = 'general'`, formatTime(whole)); err != nil {
		t.Fatal(err)
	}
	if early, err := st.ExpireFloors(ctx, whole.Add(domain.FloorIdle-time.Millisecond)); err != nil || len(early) != 0 {
		t.Fatalf("floor expired before FloorIdle: %+v %v", early, err)
	}
	if due, err := st.ExpireFloors(ctx, whole.Add(domain.FloorIdle+500*time.Millisecond)); err != nil || len(due) != 1 {
		t.Fatalf("whole-second floor not expired half a second after FloorIdle: %+v %v", due, err)
	}
	floor("whole-second floor freed", "")
	accepted("Ann takes the floor once more", post("Ann", "Again", "", nil))
	refused("Cid in line once more", post("Cid", "Me", "", nil), domain.ErrFloorTaken)
	floor("Ann holds once more", "Ann", "Cid")

	// The next in line is skipped when it can no longer speak.
	if _, _, err := st.SetMemberStatus(ctx, "general", seat["Cid"], domain.StatusOffline); err != nil {
		t.Fatal(err)
	}
	if h := accepted("Ann passes to an offline Cid", post("Ann", "", domain.KindPass, nil)).FloorHandoff; h != nil {
		t.Fatalf("handed the floor to an offline member: %+v", h)
	}
	floor("nobody eligible", "")

	// The Hub's Floor notice is a system post and never takes or needs the floor.
	author, err := st.EnsureFloorMember(ctx, "general")
	if err != nil {
		t.Fatal(err)
	}
	res, _, _, err := st.PostMessage(ctx, domain.PostMessageInput{Room: "general", MemberID: author, Content: "@Ann your turn",
		Control: &domain.PostControlOptions{SystemAuthor: true, BypassChatGuards: true, SkipAutoTurnCount: true, SuppressBroadcastWake: true, OverrideMentions: []string{seat["Ann"]}}})
	if err != nil || !res.Posted || !domain.MessageWakesMember(*res.Message, domain.Member{MemberID: seat["Ann"]}) || domain.MessageWakesMember(*res.Message, domain.Member{MemberID: seat["Bob"]}) {
		t.Fatalf("floor notice: %+v %v", res, err)
	}
	floor("notice left the floor alone", "")
}
