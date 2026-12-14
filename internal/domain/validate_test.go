package domain

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestResolveMentionsUnicodeAndMarkdownCodeExclusion(t *testing.T) {
	members := []Member{
		{MemberID: "human_general", AgentID: "human", DisplayName: "Haku-主管不是主人", IsHuman: true},
		{MemberID: "mem_codex", AgentID: "codex-reviewer", DisplayName: "Codex-Reviewer"},
		{MemberID: "mem_hydro", AgentID: "hydrogen-chatdev", DisplayName: "Hydrogen-ChatDev"},
		{MemberID: "mem_bot", AgentID: "bot", DisplayName: "Bot"},
		{MemberID: "mem_bug_short", AgentID: "bug", DisplayName: "Bug"},
		{MemberID: "mem_bug", AgentID: "bug-reporter", DisplayName: "Bug Reporter"},
		{MemberID: "mem_omp", AgentID: "claude-opus-omp", DisplayName: "Claude-Opus (omp)"},
	}

	cases := []struct {
		name    string
		content string
		want    []string
	}{
		{
			name:    "cjk display name resolves to human_general",
			content: "@Haku-主管不是主人 你好，请看下进展",
			want:    []string{"human_general"},
		},
		{
			name:    "cjk display name terminated cleanly by cjk punctuation",
			content: "请（@Haku-主管不是主人），以及@Hydrogen-ChatDev。",
			want:    []string{"human_general", "mem_hydro"},
		},
		{
			name:    "glued cjk prose after ascii handle resolves to member",
			content: "@Codex-Reviewer的反馈很准确，@all各位同步一下",
			want:    []string{"mem_codex", "all"},
		},
		{
			name:    "ascii suffix does not falsely match shorter prefix member",
			content: "ping @Bot2 please",
			want:    []string{"bot2"},
		},
		{
			name:    "inline code spans excluded from mention extraction",
			content: "正文没有点名，只是提到 `@all`、``@Hydrogen-ChatDev`` 和 `@mention` 示例。",
			want:    []string{},
		},
		{
			name:    "fenced code blocks excluded from mention extraction",
			content: "说明如下：\n```bash\nagent-chat send --content \"@all @Codex-Reviewer @Haku-主管不是主人\"\n```\n以及波浪线：\n~~~\n@all\n~~~\n真实点名：@Hydrogen-ChatDev",
			want:    []string{"mem_hydro"},
		},
		{
			name:    "unclosed stray backtick does not swallow later real mention",
			content: "这里漏了一个 ` 反引号，但后面的 @Haku-主管不是主人 仍应识别。",
			want:    []string{"human_general"},
		},
		{
			name:    "email address ignored and trailing sentence dot trimmed",
			content: "联系 dev@example.com，顺便同步 @Codex-Reviewer.",
			want:    []string{"mem_codex"},
		},
		{
			name:    "dotted version suffix does not falsely match shorter prefix member",
			content: "check @Bot.v2 please",
			want:    []string{"bot.v2"},
		},
		{
			name:    "spaced display name prefers longest match over short prefix member",
			content: "@Bug Reporter 请验收一下 @Bug 请忽略",
			want:    []string{"mem_bug", "mem_bug_short"},
		},
		{
			name:    "spaced and parenthesized display names work with punctuation and CJK glue",
			content: "请（@Bug Reporter）和 @Claude-Opus (omp)的反馈，@Bug Reporter.",
			want:    []string{"mem_bug", "mem_omp"},
		},
		{
			name:    "spaced display name still excluded inside code and email prefix",
			content: "忽略 `@Bug Reporter` 和 dev@Bug Reporter，真实点名 @Bug Reporter",
			want:    []string{"mem_bug"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveMentions(tc.content, nil, members)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("ResolveMentions(%q) = %#v, want %#v", tc.content, got, tc.want)
			}
		})
	}
}

func TestMessageWakesMemberAndDirectedHumanFiltering(t *testing.T) {
	human := Member{MemberID: "human_general", AgentID: "human", DisplayName: "Haku", IsHuman: true}
	hydro := Member{MemberID: "mem_hydro", AgentID: "hydrogen-chatdev", DisplayName: "Hydrogen-ChatDev"}
	codex := Member{MemberID: "mem_codex", AgentID: "codex-reviewer", DisplayName: "Codex-Reviewer"}
	roster := []Member{human, hydro, codex}

	cases := []struct {
		name       string
		author     Member
		content    string
		wantHydro  bool
		wantCodex  bool
		strictH    bool
		strictC    bool
	}{
		{
			name:      "undirected human question wakes all idle/only-wake agents",
			author:    human,
			content:   "大家看下当前架构还有什么可以优化的地方？",
			wantHydro: true,
			wantCodex: true,
			strictH:   false,
			strictC:   false,
		},
		{
			name:      "directed human mention to Codex skips Hydrogen-ChatDev",
			author:    human,
			content:   "@Codex-Reviewer 请帮我看下这一段 patch",
			wantHydro: false,
			wantCodex: true,
			strictH:   false,
			strictC:   true,
		},
		{
			name:      "multi-mention human message wakes both explicitly named targets",
			author:    human,
			content:   "@Codex-Reviewer @Hydrogen-ChatDev 一起看一下",
			wantHydro: true,
			wantCodex: true,
			strictH:   true,
			strictC:   true,
		},
		{
			name:      "human broadcast @all wakes all agents",
			author:    human,
			content:   "@all 上班了",
			wantHydro: true,
			wantCodex: true,
			strictH:   true,
			strictC:   true,
		},
		{
			name:      "human message mentioning example @Codex-Reviewer only inside backticks stays undirected",
			author:    human,
			content:   "不要写 `@Codex-Reviewer` 这种格式，大家注意一下",
			wantHydro: true,
			wantCodex: true,
			strictH:   false,
			strictC:   false,
		},
		{
			name:      "human self-mention does not suppress undirected broadcast",
			author:    human,
			content:   "这是我（@Haku）今天总结的要求，大家看下",
			wantHydro: true,
			wantCodex: true,
			strictH:   false,
			strictC:   false,
		},
		{
			name:      "AI plain chatter never wakes peers",
			author:    codex,
			content:   "Running go test now",
			wantHydro: false,
			wantCodex: false,
			strictH:   false,
			strictC:   false,
		},
		{
			name:      "AI @mention wakes targeted peer but never self",
			author:    codex,
			content:   "@Hydrogen-ChatDev @Codex-Reviewer please check",
			wantHydro: true,
			wantCodex: false, // self-authored message never wakes author
			strictH:   true,
			strictC:   true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := Message{
				MemberID:      tc.author.MemberID,
				AuthorName:    tc.author.DisplayName,
				AuthorIsHuman: tc.author.IsHuman,
				Content:       tc.content,
				Mentions:      ResolveMentions(tc.content, nil, roster),
			}
			if got := MessageWakesMember(msg, hydro); got != tc.wantHydro {
				t.Fatalf("MessageWakesMember(hydro) = %v, want %v (mentions=%v)", got, tc.wantHydro, msg.Mentions)
			}
			if got := MessageWakesMember(msg, codex); got != tc.wantCodex {
				t.Fatalf("MessageWakesMember(codex) = %v, want %v (mentions=%v)", got, tc.wantCodex, msg.Mentions)
			}
			if got := MessageMentionsMember(msg, hydro); got != tc.strictH {
				t.Fatalf("MessageMentionsMember(hydro) = %v, want %v", got, tc.strictH)
			}
			if got := MessageMentionsMember(msg, codex); got != tc.strictC {
				t.Fatalf("MessageMentionsMember(codex) = %v, want %v", got, tc.strictC)
			}
		})
	}

	// Verify CLI --as lookup without MemberID matches resolved Mentions via raw content fallback.
	resolvedMsg := Message{
		MemberID:      human.MemberID,
		AuthorIsHuman: true,
		Content:       "@Hydrogen-ChatDev 请确认",
		Mentions:      []string{"mem_hydro"},
	}
	cliHydroNoID := Member{DisplayName: "Hydrogen-ChatDev"}
	cliOtherNoID := Member{DisplayName: "Other-Bot"}
	if !MessageWakesMember(resolvedMsg, cliHydroNoID) {
		t.Fatalf("expected CLI lookup without MemberID to match @Hydrogen-ChatDev")
	}
	if MessageWakesMember(resolvedMsg, cliOtherNoID) {
		t.Fatalf("expected CLI lookup for Other-Bot not to wake on human @Hydrogen-ChatDev")
	}

	// Spaced display names also wake both resolved-ID and name-only CLI listeners.
	bugReporter := Member{MemberID: "mem_bug", AgentID: "bug-reporter", DisplayName: "Bug Reporter"}
	aiToBug := Message{
		MemberID: "mem_codex",
		Content:  "@Bug Reporter 请复验",
		Mentions: ResolveMentions("@Bug Reporter 请复验", nil, []Member{codex, bugReporter}),
	}
	if !MessageWakesMember(aiToBug, bugReporter) || !MessageMentionsMember(aiToBug, bugReporter) {
		t.Fatalf("expected spaced display name mention to wake and match Bug Reporter (mentions=%v)", aiToBug.Mentions)
	}
	cliBugNoID := Member{DisplayName: "Bug Reporter"}
	if !MessageWakesMember(Message{MemberID: "human_general", AuthorIsHuman: true, Content: "@Bug Reporter 请看", Mentions: []string{"mem_bug"}}, cliBugNoID) {
		t.Fatalf("expected CLI lookup without MemberID to match spaced @Bug Reporter")
	}
	if !MessageMentionsMember(Message{MemberID: "mem_codex", Content: "@Bug Reporter 请看"}, bugReporter) {
		t.Fatalf("expected empty-Mentions fallback to resolve spaced @Bug Reporter")
	}

	// Recalled messages must never match mentions or trigger wakes (even undirected human messages).
	recalledAt := time.Now().UTC()
	recalledHuman := Message{
		MemberID:      human.MemberID,
		AuthorIsHuman: true,
		Content:       "@Codex-Reviewer urgent please inspect",
		Mentions:      []string{codex.MemberID},
		RecalledAt:    &recalledAt,
		RecalledBy:    human.MemberID,
	}
	if MessageMentionsMember(recalledHuman, codex) || MessageWakesMember(recalledHuman, codex) || MessageWakesMember(recalledHuman, hydro) {
		t.Fatalf("expected recalled message never to match mentions or trigger wakes")
	}
}

func TestApprovalQuestionnaireValidationAndMarkdown(t *testing.T) {
	// 1. Preset approval card without options auto-generates 同意 / 不同意 / 待定 and disables per-item custom box by default.
	title, _, cardKind, items, err := ValidateQuestionSpec("", "", QuestionKindApproval, []QuestionItemInput{
		{Prompt: "是否同意将该优化合入主线？"},
	})
	if err != nil {
		t.Fatalf("ValidateQuestionSpec approval preset failed: %v", err)
	}
	if title != "是否同意将该优化合入主线？" || cardKind != QuestionKindApproval {
		t.Fatalf("unexpected title=%q cardKind=%q", title, cardKind)
	}
	if len(items) != 1 || items[0].Kind != QuestionKindApproval || items[0].AllowCustom {
		t.Fatalf("expected approval item with AllowCustom=false, got %+v", items[0])
	}
	if len(items[0].Options) != 3 ||
		items[0].Options[0].ID != "approve" || items[0].Options[0].Tone != OptionToneApprove ||
		items[0].Options[1].ID != "reject" || items[0].Options[1].Tone != OptionToneReject ||
		items[0].Options[2].ID != "defer" || items[0].Options[2].Tone != OptionToneDefer {
		t.Fatalf("unexpected preset approval options: %+v", items[0].Options)
	}

	// 2. Custom approval options infer semantic tones and honor explicit AllowCustom=true.
	customTrue := true
	_, _, kindCustom, customItems, err := ValidateQuestionSpec("自定义审批", "", QuestionKindApproval, []QuestionItemInput{
		{
			Prompt:      "确认继续发布吗？",
			AllowCustom: &customTrue,
			Options: []QuestionOption{
				{ID: "go", Label: "同意并立即发布"},
				{ID: "stop", Label: "不同意，先退回"},
				{ID: "later", Label: "暂缓待定"},
			},
		},
	})
	if err != nil {
		t.Fatalf("ValidateQuestionSpec custom approval options: %v", err)
	}
	if kindCustom != QuestionKindApproval || !customItems[0].AllowCustom {
		t.Fatalf("expected AllowCustom=true to be honored, got %+v", customItems[0])
	}
	if customItems[0].Options[0].Tone != OptionToneApprove ||
		customItems[0].Options[1].Tone != OptionToneReject ||
		customItems[0].Options[2].Tone != OptionToneDefer {
		t.Fatalf("expected inferred tones, got %+v", customItems[0].Options)
	}

	// 3. Reject multi_select=true on approval items.
	if _, _, _, _, err := ValidateQuestionSpec("", "", QuestionKindApproval, []QuestionItemInput{
		{Prompt: "是否同意？", MultiSelect: true},
	}); err == nil {
		t.Fatalf("expected approval item with MultiSelect=true to be rejected")
	}

	// 4. Markdown rendering uses [审批确认], [确认回复], ✓/✗/◷ prefixes, and 评论： when note is non-empty.
	askMD := FormatQuestionMarkdown("Haku", title, "", items)
	if !strings.Contains(askMD, "**[审批确认]") || !strings.Contains(askMD, "✓ 同意") || !strings.Contains(askMD, "✗ 不同意") || !strings.Contains(askMD, "◷ 待定") {
		t.Fatalf("unexpected FormatQuestionMarkdown output:\n%s", askMD)
	}
	ansMD := FormatQuestionAnswerMarkdown("Codex-Reviewer", title, items, []QuestionItemAnswer{
		{QuestionID: items[0].ID, SelectedOptionIDs: []string{"approve"}, SelectedLabels: []string{"同意"}},
	}, "附带运行测试后即可合并")
	if !strings.Contains(ansMD, "**[确认回复]") || !strings.Contains(ansMD, "**✓ 同意**") || !strings.Contains(ansMD, "评论：附带运行测试后即可合并") {
		t.Fatalf("unexpected FormatQuestionAnswerMarkdown output:\n%s", ansMD)
	}
}

func TestOpenEndedQuestionnaireValidationAndMarkdown(t *testing.T) {
	// 1. Explicit kind="open" card accepts optionless questions with AllowCustom=true.
	title, _, cardKind, items, err := ValidateQuestionSpec("Roadmap Clarifications", "", QuestionKindOpen, []QuestionItemInput{
		{Prompt: "Who can toggle items?"},
		{Prompt: "Should standalone mirror it?"},
	})
	if err != nil {
		t.Fatalf("ValidateQuestionSpec open failed: %v", err)
	}
	if title != "Roadmap Clarifications" || cardKind != QuestionKindOpen || len(items) != 2 {
		t.Fatalf("unexpected open question card: title=%q kind=%q len=%d", title, cardKind, len(items))
	}
	for i, it := range items {
		if it.Kind != QuestionKindOpen || !it.AllowCustom || len(it.Options) != 0 {
			t.Fatalf("item %d mismatch: %+v", i, it)
		}
	}

	// 2. Unset card/item kind with empty options infers QuestionKindOpen automatically.
	_, _, inferredKind, inferredItems, err := ValidateQuestionSpec("", "", "", []QuestionItemInput{
		{Prompt: "Share your thoughts"},
	})
	if err != nil {
		t.Fatalf("implicit open inference failed: %v", err)
	}
	if inferredKind != QuestionKindOpen || inferredItems[0].Kind != QuestionKindOpen || !inferredItems[0].AllowCustom {
		t.Fatalf("expected implicit QuestionKindOpen, got kind=%q item=%+v", inferredKind, inferredItems[0])
	}

	// 3. Mixed choice + open card derives QuestionKindChoice at card level while keeping item kind="open".
	_, _, mixedKind, mixedItems, err := ValidateQuestionSpec("Mixed Card", "", "", []QuestionItemInput{
		{Prompt: "Pick option", Options: []QuestionOption{{Label: "Opt A"}}},
		{Prompt: "Explain why"},
	})
	if err != nil {
		t.Fatalf("mixed card failed: %v", err)
	}
	if mixedKind != QuestionKindChoice || mixedItems[0].Kind != QuestionKindChoice || mixedItems[1].Kind != QuestionKindOpen {
		t.Fatalf("unexpected mixed card: kind=%q items=%+v", mixedKind, mixedItems)
	}

	// 4. Reject invalid open-ended combinations.
	falseVal := false
	invalidCases := []struct {
		name string
		item QuestionItemInput
	}{
		{"with_options", QuestionItemInput{Kind: QuestionKindOpen, Prompt: "Bad?", Options: []QuestionOption{{Label: "A"}}}},
		{"with_multi_select", QuestionItemInput{Kind: QuestionKindOpen, Prompt: "Bad?", MultiSelect: true}},
		{"with_allow_custom_false", QuestionItemInput{Kind: QuestionKindOpen, Prompt: "Bad?", AllowCustom: &falseVal}},
	}
	for _, tc := range invalidCases {
		if _, _, _, _, err := ValidateQuestionSpec("", "", "", []QuestionItemInput{tc.item}); err == nil {
			t.Fatalf("%s: expected validation error for invalid open question", tc.name)
		}
	}

	// 5. Answer validation & Markdown formatting omit "自定义：" for open-ended items.
	answers, _, err := ValidateQuestionAnswers(items, []QuestionItemAnswer{
		{QuestionID: items[0].ID, CustomText: "Owner and Leads"},
		{QuestionID: items[1].ID, CustomText: "Yes, add standalone too"},
	}, "")
	if err != nil {
		t.Fatalf("ValidateQuestionAnswers open failed: %v", err)
	}
	askMD := FormatQuestionMarkdown("Haku", title, "", items)
	if !strings.Contains(askMD, "**[开放问卷]") || !strings.Contains(askMD, "*(开放回答)*") {
		t.Fatalf("unexpected open FormatQuestionMarkdown:\n%s", askMD)
	}
	ansMD := FormatQuestionAnswerMarkdown("Antigravity", title, items, answers, "")
	if !strings.Contains(ansMD, "1. Who can toggle items? -> Owner and Leads") ||
		!strings.Contains(ansMD, "2. Should standalone mirror it? -> Yes, add standalone too") ||
		strings.Contains(ansMD, "自定义：") {
		t.Fatalf("unexpected open FormatQuestionAnswerMarkdown:\n%s", ansMD)
	}
}
