import React, { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { TopologyIntent, TopologyTarget } from "./workTopology";
import type { BlockerTarget } from "./upcomingWork";
import { mergeMessages, missingAfter, timelineAuthors, upsertMessage, type Author } from "./timeline";
import {
  APIError,
  request,
  getStoredToken,
  RoomSocket,
  api,
  getStoredNickname,
  setStoredNickname,
  setStoredToken,
} from "./api/client";
import {
  DEFAULT_TURN_LIMIT,
  type Attachment,
  type Directory,
  type Access,
  type ConnectionState,
  type Member,
  type Message,
  type PostableKind,
  type Question,
  type QuestionItemAnswer,
  type RoadmapItem,
  type ReplyMode,
  type Room,
  type ServerMeta,
  type ThemeMode,
  type TypingEvent,
  type WSEvent,
  isMessageMentioningHuman,
  mergeRoster,
} from "./types/domain";
import { CompanyDesk } from "./components/CompanyDesk";
import { workAccess } from "./workRoles";
import { TurnNotice } from "./components/ChannelSafety";
import { DeliveryContext } from "./components/DeliveryApproval";
import { TaskDesk, TaskForm, type TaskOrigin } from "./components/TaskDesk";
import { Navigation, Header, Editor, type MemberListPosition, type Panel, type View, type Present } from "./components/Workspace";
import { RoadmapView } from "./components/RoadmapView";
import { dutyGroupName, replyMode, replyModeText } from "./replyMode";
import { CaptureRequest } from "./components/CaptureRequest";
import { AppSettings } from "./components/AppSettings";
import { StartAgent } from "./components/StartAgent";
import { AnnouncementBoard } from "./components/AnnouncementBoard";
import { MembersPanel } from "./components/MembersPanel";

import { MessageList } from "./components/MessageList";
import { Composer } from "./components/Composer";
import { ConnectModal } from "./components/ConnectModal";

import { DivergenceModal } from "./components/DivergenceModal";
import { TokenGateModal } from "./components/TokenGateModal";

const ModelDirectory = React.lazy(() => import("./components/ModelDirectory"));
const WorkTopology = React.lazy(() => import("./components/WorkTopology"));
const WorkHistory = React.lazy(() => import("./components/WorkHistory"));
const UsageDesk = React.lazy(() => import("./components/UsageDesk"));

function upsertRoom(rooms: Room[], updated: Room): Room[] {
  const idx = rooms.findIndex((r) => r.slug === updated.slug);
  if (idx >= 0 && (rooms[idx]!.history_revision ?? 0) > (updated.history_revision ?? 0)) return rooms;
  const next = idx >= 0 ? rooms.map((r, i) => (i === idx ? updated : r)) : [updated, ...rooms];
  return [...next].sort(
    (a, b) =>
      Number(a.archived) - Number(b.archived) ||
      b.updated_at.localeCompare(a.updated_at) ||
      a.slug.localeCompare(b.slug),
  );
}

const STATUS_ORDER: Record<string, number> = {
  listening: 0,
  working: 1,
  thinking: 2,
  online: 3,
  idle: 4,
  offline: 5,
};

function upsertMember(members: Member[], updated: Member): Member[] {
  const idx = members.findIndex((m) => m.member_id === updated.member_id);
  if (idx >= 0) {
    const existing = members[idx]!;
    if (
      existing.display_name === updated.display_name &&
      existing.agent_id === updated.agent_id &&
      existing.is_human === updated.is_human &&
      existing.removed === updated.removed &&
      existing.role === updated.role &&
      JSON.stringify(existing.tags) === JSON.stringify(updated.tags) &&
      existing.client_type === updated.client_type &&
      existing.status === updated.status &&
      existing.listener_active === updated.listener_active &&
      existing.listener_started === updated.listener_started &&
      (existing.status_reason ?? "") === (updated.status_reason ?? "") &&
      existing.muted === updated.muted &&
      existing.auto_wake === updated.auto_wake &&
      existing.conversation_ref === updated.conversation_ref &&
      existing.workspace === updated.workspace &&
      existing.last_read_seq === updated.last_read_seq &&
      existing.last_delivered_seq === updated.last_delivered_seq
    ) {
      return members;
    }
  }
  const next = idx >= 0 ? members.map((m, i) => (i === idx ? updated : m)) : [...members, updated];
  return [...next].sort((a, b) => {
    if (a.is_human !== b.is_human) return a.is_human ? -1 : 1;
    const sa = STATUS_ORDER[a.status] ?? 5;
    const sb = STATUS_ORDER[b.status] ?? 5;
    if (sa !== sb) return sa - sb;
    return a.joined_at.localeCompare(b.joined_at);
  });
}

function expiringTyping(event: TypingEvent): TypingEvent {
  if (event.expires_at && Number.isFinite(Date.parse(event.expires_at))) return event;
  return { ...event, expires_at: new Date(Date.now() + 6000).toISOString() };
}

function upsertOpenQuestionList(list: Question[], q: Question): Question[] {
  if (q.status !== "open") {
    return list.filter((item) => item.id !== q.id);
  }
  const idx = list.findIndex((item) => item.id === q.id);
  const next = idx >= 0 ? list.map((item, i) => (i === idx ? q : item)) : [...list, q];
  return [...next].sort((a, b) => a.message_seq - b.message_seq);
}

function readAckMentionSeq(slug: string): number | null {
  try {
    const raw = window.localStorage.getItem(`agentchat_ack_mention_seq_${slug}`);
    if (raw === null) return null;
    const n = Number.parseInt(raw, 10);
    return Number.isFinite(n) && n >= 0 ? n : null;
  } catch {
    return null;
  }
}

function writeAckMentionSeq(slug: string, seq: number): void {
  try {
    window.localStorage.setItem(`agentchat_ack_mention_seq_${slug}`, String(Math.max(0, seq)));
  } catch {
    // Ignore storage quota errors.
  }
}

function refreshReply(target: Message | null, update: Message) {
  if (!target || target.room_slug !== update.room_slug || target.id !== update.id) return target;
  return update.recalled_at ? null : update;
}

export const App: React.FC = () => {
  const [theme, setTheme] = useState<ThemeMode>(() => {
    try {
      return window.localStorage.getItem("agentroom_theme") === "light" ? "light" : "dark";
    } catch {
      return "dark";
    }
  });
  const [humanNickname, setHumanNickname] = useState<string>(() => getStoredNickname());
  const [boardRefresh, setBoardRefresh] = useState(0);
  const [replyRefresh, setReplyRefresh] = useState(0);
  const [roadmapReconnect, setRoadmapReconnect] = useState(0);
  const [sourceChange, setSourceChange] = useState<{ room: string; id: number }>();
  const [roadmapUpdate, setRoadmapUpdate] = useState<{ slug: string; items: RoadmapItem[] }>();
  const [rooms, setRooms] = useState<Room[]>([]);
  const [activeSlug, setActiveSlug] = useState<string>(
    () => window.sessionStorage.getItem("last_channel") || "general",
  );
  useEffect(() => {
    if (activeSlug) window.sessionStorage.setItem("last_channel", activeSlug);
  }, [activeSlug]);
  const [members, setMembers] = useState<Member[]>([]);
  const [messages, setMessages] = useState<Message[]>([]);
  const [loadedRoom, setLoadedRoom] = useState("");
  const [openQuestions, setOpenQuestions] = useState<Question[]>([]);
  const historyLoad = useRef(0);
  const rosterLoad = useRef(0);
  const rosterRequest = useRef<AbortController | undefined>(undefined);
  const membersRef = useRef(members);
  membersRef.current = members;
  const readyHistory = useRef("");
  const loadedRevision = useRef(0);
  const questionChanges = useRef<Map<string, Question> | null>(null);
  const [hasOlderMessages, setHasOlderMessages] = useState(false);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [ackMentionSeq, setAckMentionSeq] = useState<number>(0);
  const [mentionReplayNonce, setMentionReplayNonce] = useState<number>(0);
  const [typingMap, setTypingMap] = useState<Record<string, TypingEvent>>({});
  const [meta, setMeta] = useState<ServerMeta | null>(null);
  const initialBuild = useRef<string | undefined>(undefined);
  const [connectionState, setConnectionState] = useState<ConnectionState>("connecting");
  const [needsToken, setNeedsToken] = useState(false);

  const [onlyDecisions, setOnlyDecisions] = useState(false);
  const [searchQuery, setSearchQuery] = useState("");
  const [searchResults, setSearchResults] = useState<Message[] | null>(null);
  const [searching, setSearching] = useState(false);
  const [replyTo, setReplyTo] = useState<Message | null>(null);
  const [sending, setSending] = useState(false);
  const [pendingAttachments, setPendingAttachments] = useState<Attachment[]>([]);
  const [uploadingFiles, setUploadingFiles] = useState(false);
  const [dragActive, setDragActive] = useState(false);
  const dragDepthRef = useRef(0);

  const [showConnect, setShowConnect] = useState(false);
  const [showAppSettings, setShowAppSettings] = useState(false);
  const [showStartAgent, setShowStartAgent] = useState(false);
  const [wakeResults, setWakeResults] = useState<Record<string, "finished" | "failed">>({});
  const [directory, setDirectory] = useState<Directory>();
  const [dialog, setDialog] = useState<{
    panel: Panel;
    person?: Access;
    category?: string;
    list?: MemberListPosition;
  }>();
  const [navOpen, setNavOpen] = useState(false);
  const [hidePeople, setHidePeople] = useState(false);
  const [work, setWork] = useState(false);
  const [workspacePage, setWorkspacePage] = useState<"tasks" | "usage" | "history" | "topology" | "models" | null>(null);
  const refreshTopology = useRef<(() => void) | undefined>(undefined);
  const [historyProject, setHistoryProject] = useState("");
  const [usageProject, setUsageProject] = useState("");
  const showServerPage = workspacePage !== null;
  const [taskFocus, setTaskFocus] = useState<string | BlockerTarget>();
  const [taskChange, setTaskChange] = useState<TopologyIntent>();
  const [topologyTarget, setTopologyTarget] = useState<TopologyTarget>();
  useEffect(() => {
    if (!work || showServerPage || taskChange?.room !== activeSlug) setTaskChange(undefined);
  }, [work,showServerPage,activeSlug,taskChange]);
  const [roadmapFocus, setRoadmapFocus] = useState<string>();
  const [decisionTarget, setDecisionTarget] = useState<{slug:string;seq:number}>();
  const [origin, setOrigin] = useState<TaskOrigin>();
  const [taskMessage, setTaskMessage] = useState<Message>();
  const [designMessage, setDesignMessage] = useState<Message>();
  const [bootError, setBootError] = useState("");
  const sequence = useRef(0);
  const drafts = useRef(new Map<string, string>());
  const self = directory?.self;
  const memberKey = getStoredToken().startsWith("hkw_");
  const activeSeat = directory?.self?.seats[activeSlug];
  useEffect(() => {
    if (!activeSeat) return;
    const beat = () =>
      void request("/api/v1/rooms/" + activeSlug + "/members/" + activeSeat + "/heartbeat", {
        method: "POST",
      }).catch(() => {});
    beat();
    const timer = setInterval(beat, 30000);
    return () => clearInterval(timer);
  }, [activeSlug, activeSeat]);
  const owner = !!directory && !self && !memberKey;
  const directoryRef = useRef(directory);
  const present = useCallback<Present>((panel, person, category, list) => {
    setDialog({ panel, person, category, list });
    setMobileMembersOpen(false);
    setNavOpen(false);
  }, []);
  const changeView = useCallback((v: View) => {
    setWork(v === "work");
    setOnlyDecisions(v === "decisions");
  }, []);
  useEffect(() => {
    const escape = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setNavOpen(false);
        setMobileMembersOpen(false);
      }
    };
    window.addEventListener("keydown", escape);
    return () => window.removeEventListener("keydown", escape);
  }, []);
  const [showDivergence, setShowDivergence] = useState(false);
  const [mobileMembersOpen, setMobileMembersOpen] = useState(false);
  const [toast, setToast] = useState<string | null>(null);

  const activeSlugRef = useRef(activeSlug);
  activeSlugRef.current = activeSlug;
  const messagesRef = useRef(messages);
  messagesRef.current = messages;
  const hasOlderRef = useRef(hasOlderMessages);
  hasOlderRef.current = hasOlderMessages;
  const humanNicknameRef = useRef(humanNickname);
  humanNicknameRef.current = humanNickname;
  const socketRef = useRef<RoomSocket | null>(null);
  const toastTimerRef = useRef<number | null>(null);
  const markReadTimers = useRef(new Map<string, number>());
  const readingChat = useRef(false);
  readingChat.current = !showServerPage && !work && !onlyDecisions && !searchQuery.trim();
  const lastSyncedReadRef = useRef<Record<string, number>>({});

  const notify = useCallback((msg: string, durationMs = 2400) => {
    setToast(msg);
    if (toastTimerRef.current !== null) {
      window.clearTimeout(toastTimerRef.current);
    }
    toastTimerRef.current = window.setTimeout(() => setToast(null), durationMs);
  }, []);

  useEffect(() => {
    document.documentElement.setAttribute("data-theme", theme);
    try {
      window.localStorage.setItem("agentroom_theme", theme);
    } catch {
      // Ignore storage error.
    }
  }, [theme]);

  // Do not acknowledge chat behind a Work view, a filter or a hidden tab.
  const scheduleMarkHumanRead = useCallback((slug: string, seq: number) => {
    if (!readingChat.current || document.hidden || seq <= (lastSyncedReadRef.current[slug] ?? 0)) return;
    window.clearTimeout(markReadTimers.current.get(slug));
    const timer = window.setTimeout(() => {
      markReadTimers.current.delete(slug);
      if (!readingChat.current || document.hidden || slug !== activeSlugRef.current || slug !== readyHistory.current) return;
      const current = messagesRef.current;
      if (current[0]?.room_slug !== slug || missingAfter(current, seq) !== null) return;
      const stream = document.querySelector(".stream-scroll");
      if (!stream || (stream.classList.contains("announcement-stream")
        ? stream.scrollTop >= 80
        : stream.scrollHeight - stream.clientHeight - stream.scrollTop >= 80)) return;
      const seat = directoryRef.current?.self?.seats[slug];
      if (memberKey && !seat) return;
      const update = seat
        ? request("/api/v1/rooms/" + slug + "/members/" + seat + "/read", {
            method: "POST", body: JSON.stringify({ last_read_seq: seq }),
          })
        : api.updateRoom(slug, { human_last_read_seq: seq });
      void update.then(() => {
        lastSyncedReadRef.current[slug] = Math.max(lastSyncedReadRef.current[slug] ?? 0, seq);
      }).catch(() => {});
    }, 350);
    markReadTimers.current.set(slug,timer);
  }, [memberKey]);

  useEffect(() => {
    const read = () => {
      const tail = messagesRef.current.at(-1);
      if (tail && tail.room_slug === activeSlug) scheduleMarkHumanRead(activeSlug, tail.seq);
    };
    const scroll = (e: Event) => {
      if (e.target instanceof Element && e.target.matches(".stream-scroll")) read();
    };
    read();
    document.addEventListener("visibilitychange", read);
    document.addEventListener("scroll", scroll, true);
    return () => {
      document.removeEventListener("visibilitychange", read);
      document.removeEventListener("scroll", scroll, true);
    };
  }, [activeSlug, work, showServerPage, onlyDecisions, searchQuery, scheduleMarkHumanRead]);

  const cancelRoster = useCallback(() => {
    rosterLoad.current++;
    rosterRequest.current?.abort();
    rosterRequest.current = undefined;
  }, []);
  const refreshRoster = useCallback(async () => {
    const slug = activeSlugRef.current;
    const scope = directoryRef.current;
    if (!slug || !scope || (scope.self && !scope.self.seats[slug])) return;
    cancelRoster();
    const load = rosterLoad.current;
    const initial = membersRef.current;
    const controller = new AbortController();
    rosterRequest.current = controller;
    const current = () => !controller.signal.aborted && load === rosterLoad.current &&
      activeSlugRef.current === slug && directoryRef.current === scope;
    try {
      const result = await api.listMembers(slug,controller.signal);
      if (!current() || result.room.slug !== slug || !Array.isArray(result.members) ||
          (scope.self && result.room.server_id !== scope.self.server_id)) return;
      setMembers(prev => mergeRoster(slug,initial,prev,result.members));
    } catch (err) {
      if (!current()) return;
      if (err instanceof APIError && [401,403,404].includes(err.status)) setMembers([]);
      notify("Could not refresh channel members. Refresh Work to try again.");
    } finally {
      if (rosterRequest.current === controller) rosterRequest.current = undefined;
    }
  }, [cancelRoster, notify]);

  useEffect(() => {
    if (!work || showServerPage || !loadedRoom || activeSlug !== loadedRoom) return;
    void refreshRoster();
  }, [activeSlug, loadedRoom, work, showServerPage, refreshRoster]);

  const loadRoomData = useCallback(
    async (slug: string) => {
      const load = ++historyLoad.current;
      cancelRoster();
      const roster = rosterLoad.current;
      const initial = membersRef.current;
      questionChanges.current = new Map();
      try {
        const [{ room, members: roomMembers, typing: activeTyping }, msgRes, openQList] = await Promise.all(
          [
            api.listMembers(slug),
            api.readMessages(slug, { tail: true, limit: 200, includePasses: true }),
            api.listQuestions(slug, "open").catch(() => [] as Question[]),
          ],
        );
        if (load !== historyLoad.current || activeSlugRef.current !== slug) return;
        readyHistory.current = slug;
        const revision = room.history_revision ?? 0;
        const replace = revision !== loadedRevision.current;
        loadedRevision.current = revision;
        setLoadedRoom(slug);
        setRooms((prev) => {
          const newer = prev.find((r) => r.slug === slug);
          return newer && (newer.latest_seq > room.latest_seq || (newer.history_revision ?? 0) > revision) ? prev : upsertRoom(prev, room);
        });
        if (roster === rosterLoad.current) {
          setMembers(prev => mergeRoster(slug,initial,prev,roomMembers ?? []));
        }
        const updates = questionChanges.current ?? new Map<string, Question>();
        questionChanges.current = null;
        const questions = new Map(openQList.map((q) => [q.id, q]));
        for (const [id, q] of updates) questions.set(id, q);
        setOpenQuestions([...questions.values()].filter((q) => q.status === "open").sort((a, b) => a.message_seq - b.message_seq));
        setMessages((previous) => {
          const current = !replace && previous[0]?.room_slug === slug ? previous : [];
          const merged = mergeMessages(current, msgRes.messages);
          if (!updates.size) return merged;
          return merged.map((m) => {
            const question = m.question_id && updates.get(m.question_id);
            return question ? { ...m, question } : m;
          });
        });
        const oldest = messagesRef.current[0];
        const atStart = !replace && oldest?.room_slug === slug && oldest.seq === 1;
        setHasOlderMessages(msgRes.has_more && !atStart);

        const storedAck = readAckMentionSeq(slug);
        if (storedAck !== null) {
          setAckMentionSeq(storedAck);
        } else {
          let lastHumanSeq = 0;
          for (const m of msgRes.messages) {
            if (m.author_is_human && m.seq > lastHumanSeq) {
              lastHumanSeq = m.seq;
            }
          }
          setAckMentionSeq(lastHumanSeq);
          writeAckMentionSeq(slug, lastHumanSeq);
        }

        const nextTyping: Record<string, TypingEvent> = {};
        for (const t of activeTyping ?? []) {
          if (t.typing && t.member_id) {
            nextTyping[t.member_id] = expiringTyping(t);
          }
        }
        setTypingMap(nextTyping);
        // Treat backend human member's display_name as the authoritative nickname across tabs.
        const humanMember = roomMembers.find((m) => m.is_human);
        if (!memberKey && humanMember && humanMember.display_name && humanMember.display_name !== "Human") {
          setHumanNickname((cur) => {
            if (cur !== humanMember.display_name) {
              setStoredNickname(humanMember.display_name);
              return humanMember.display_name;
            }
            return cur;
          });
        }
        const readSeq = memberKey ? (room.my_last_read_seq ?? 0) : room.human_last_read_seq;
        const loaded = msgRes.messages.at(-1)?.seq ?? 0;
        if (loaded > readSeq) scheduleMarkHumanRead(slug, loaded);
      } catch (err: unknown) {
        if (load !== historyLoad.current || activeSlugRef.current !== slug) return;
        questionChanges.current = null;
        if (err instanceof APIError && err.status === 401) {
          setNeedsToken(true);
          socketRef.current?.close();
          setConnectionState("unauthorized");
        } else if (err instanceof APIError && (err.status === 403 || err.status === 404)) {
          setMessages([]);
          setMembers([]);
          setOpenQuestions([]);
        } else {
          notify("Could not load channel history. Reconnecting…");
          window.setTimeout(() => {
            if (load === historyLoad.current && slug === activeSlugRef.current) socketRef.current?.reconnectNow();
          }, 2200);
        }
      }
    },
    [memberKey, scheduleMarkHumanRead, notify, cancelRoster],
  );

  const handleLoadOlderMessages = useCallback(async (): Promise<number> => {
    const slug = activeSlugRef.current;
    const cur = messagesRef.current;
    const oldestSeq = cur[0]?.seq ?? 0;
    if (!slug || oldestSeq <= 1 || !hasOlderRef.current || loadingOlder) return 0;
    const requestLoad = historyLoad.current;
    setLoadingOlder(true);
    try {
      const older = await api.readMessages(slug, {
        beforeSeq: oldestSeq,
        limit: 200,
        includePasses: true,
      });
      if (activeSlugRef.current !== slug || requestLoad !== historyLoad.current) return 0;
      setMessages((prev) => mergeMessages(prev, older.messages));
      setHasOlderMessages(older.has_more);
      return older.messages.length;
    } catch (err: unknown) {
      notify(err instanceof Error ? err.message : "加载更早消息失败");
      return 0;
    } finally {
      setLoadingOlder(false);
    }
  }, [loadingOlder, notify]);

  const handleEnsureSeqLoaded = useCallback(async (targetSeq: number): Promise<boolean> => {
    const slug = activeSlugRef.current;
    if (!slug || targetSeq <= 0) return false;
    let cur = messagesRef.current;
    let target = cur.find((m) => m.seq === targetSeq);
    if (target) return !target.timeline_hidden;
    let oldestSeq = cur[0]?.seq ?? 0;
    let canLoad = hasOlderRef.current;
    let pages = 0;
    while (canLoad && oldestSeq > targetSeq && pages < 25) {
      pages += 1;
      const older = await api.readMessages(slug, {
        beforeSeq: oldestSeq,
        limit: 200,
        includePasses: true,
      });
      if (activeSlugRef.current !== slug) return false;
      cur = mergeMessages(cur, older.messages);
      setMessages((current) => mergeMessages(current, older.messages));
      canLoad = older.has_more;
      hasOlderRef.current = canLoad;
      setHasOlderMessages(canLoad);
      if (older.messages.length === 0) break;
      oldestSeq = cur[0]?.seq ?? 0;
      target = cur.find((m) => m.seq === targetSeq);
      if (target) return !target.timeline_hidden;
    }
    return false;
  }, []);

  // The question stream and the history snapshot arrive independently. Recover
  // the original message when only the pending card made it to this tab.
  useEffect(() => {
    const oldest = messages[0]?.seq ?? 0;
    if (!openQuestions.length) return;
    const present = new Set(messages.filter((m) => m.question).map((m) => m.seq));
    const q = openQuestions.find((q) =>
      q.room_slug === activeSlug && q.message_seq >= oldest && !present.has(q.message_seq),
    );
    if (!q) return;
    let cancelled = false;
    void api.readMessages(activeSlug, { afterSeq: q.message_seq - 1, limit: 1, includePasses: true }).then(({ messages: page }) => {
      const item = page[0];
      if (cancelled || activeSlugRef.current !== activeSlug || item?.question_id !== q.id || item.seq !== q.message_seq) return;
      setMessages((previous) => upsertMessage(previous, { ...item, question: item.question ?? q }));
      if (item.question?.status && item.question.status !== "open") {
        setOpenQuestions((current) => current.filter((question) => question.id !== q.id));
      }
    }).catch(() => {});
    return () => { cancelled = true; };
  }, [activeSlug, messages, openQuestions]);

  const clearChannel = useCallback(() => {
    cancelRoster();
    membersRef.current = [];
    historyLoad.current++;
    setRoadmapUpdate(undefined);
    readyHistory.current = "";
    loadedRevision.current = 0;
    setLoadedRoom("");
    setDecisionTarget(undefined);
    questionChanges.current = null;
    setMembers([]);
    setMessages([]);
    messagesRef.current = [];
    setOpenQuestions([]);
    setReplyTo(null);
    setSearchQuery("");
    setSearchResults(null);
    setPendingAttachments([]);
    setOnlyDecisions(false);
    setWork(false);
    setWorkspacePage(null);
    setTaskFocus(undefined);
    setRoadmapFocus(undefined);
    setOrigin(undefined);
    setTaskMessage(undefined);
    setDesignMessage(undefined);
    setTypingMap({});
    setHasOlderMessages(false);
  }, [cancelRoster]);
  const bootstrap = useCallback(
    async (preferred?: string) => {
      const seq = ++sequence.current;
      try {
        const [serverMeta, roomList, d] = await Promise.all([
          api.getMeta(),
          api.listRooms(true),
          request<Directory>("/api/v1/directory"),
        ]);
        if (seq !== sequence.current && !preferred) return;
        const target =
          [preferred, activeSlugRef.current, roomList[0]?.slug].find((slug) =>
            roomList.some((r) => r.slug === slug),
          ) ?? "";
        if (target !== activeSlugRef.current) {
          clearChannel();
          setShowConnect(false);
          setShowDivergence(false);
        }
        setDirectory(d);
        directoryRef.current = d;
        initialBuild.current ??= serverMeta.build_id || undefined;
        setMeta(serverMeta);
        setRooms(roomList);
        setNeedsToken(false);
        setBootError("");
        activeSlugRef.current = target;
        setActiveSlug(target);
        if (target) await loadRoomData(target);
      } catch (err) {
        if (seq !== sequence.current) return;
        if (err instanceof APIError && err.status === 401) {
          clearChannel();
          setDirectory(undefined);
          setRooms([]);
          setNeedsToken(true);
          setDialog(undefined);
          setConnectionState("unauthorized");
          socketRef.current?.close();
        } else setBootError(err instanceof Error ? err.message : "Connection unavailable");
      }
    },
    [clearChannel, loadRoomData],
  );

  // The initial WebSocket snapshot normally starts bootstrap. HTTP still works if the socket is slow.
  useEffect(() => {
    const fallback = window.setTimeout(() => void bootstrap(), 450);

    const handleEvent = (ev: WSEvent) => {
      if (ev.type.startsWith("member.") && ev.type !== "member.typing") refreshTopology.current?.();
      if (ev.type === "member.wake_failed" || ev.type === "member.wake_confirmed") {
        const id = ev.payload.wake_id;
        if (typeof id === "string" && id.startsWith("wake_")) {
          const result = ev.type === "member.wake_failed" ? "failed" : "finished";
          setWakeResults((prev) => ({ ...Object.fromEntries(Object.entries(prev).slice(-31)), [id]: result }));
        }
      }
      switch (ev.type) {
        case "roster.changed":
          if (memberKey) {
            setBoardRefresh(r => r + 1);
            if (ev.room_slug === activeSlugRef.current) void refreshRoster();
          }
          break;
        case "work_history.updated":
        case "company.updated":
          setBoardRefresh((r) => r + 1);
          break;
        case "groups.changed":
          setBoardRefresh((r) => r + 1);
          void bootstrap();
          break;
        case "server.updated":
        case "channels.added":
          void bootstrap();
          break;
        case "roadmap.updated":
          setBoardRefresh((r) => r + 1);
          setRoadmapUpdate({ slug: ev.room_slug, items: ev.payload });
          break;
        case "workspace.changed":
          setBoardRefresh((r) => r + 1);
          if (memberKey) {
            lastSyncedReadRef.current = {};
            setDirectory(undefined);
            setRooms([]);
            clearChannel();
            setDialog(undefined);
            drafts.current.clear();
          }
          void bootstrap();
          break;
        case "snapshot":
          window.clearTimeout(fallback);
          setRoadmapReconnect((value) => value + 1);
          setBoardRefresh((r) => r + 1);
          void bootstrap();
          break;
        case "room.created":
        case "room.updated":
          refreshTopology.current?.();
          setRooms((prev) => upsertRoom(prev, ev.payload));
          break;
        case "room.deleted":
          refreshTopology.current?.();
          delete lastSyncedReadRef.current[ev.payload.slug];
          drafts.current.delete(ev.payload.slug);
          for (const key of drafts.current.keys()) {
            if (key.startsWith("announcement/" + ev.payload.slug + "/")) drafts.current.delete(key);
          }
          setRooms((prev) => prev.filter((r) => r.slug !== ev.payload.slug));
          if (activeSlugRef.current === ev.payload.slug) {
            setDialog(undefined);
            void bootstrap();
          }
          break;
        case "member.listener":
          if (ev.room_slug === activeSlugRef.current)
            setMembers((prev) => prev.map(m => m.member_id === ev.payload.member_id && m.status !== "offline"
              ? { ...m, ...ev.payload } : m));
          break;
        case "member.joined":
        case "member.updated":
          if (ev.room_slug === activeSlugRef.current) {
            setMembers((prev) => upsertMember(prev, ev.payload));
            if (ev.payload.status === "offline") {
              setTypingMap((prev) => {
                if (!prev[ev.payload.member_id]) return prev;
                const next = { ...prev };
                delete next[ev.payload.member_id];
                return next;
              });
            }
            if (
              !memberKey &&
              ev.payload.is_human &&
              ev.payload.display_name &&
              ev.payload.display_name !== "Human"
            ) {
              setHumanNickname((cur) => {
                if (cur !== ev.payload.display_name) {
                  setStoredNickname(ev.payload.display_name);
                  return ev.payload.display_name;
                }
                return cur;
              });
            }
          }
          break;
        case "member.removed":
          if (ev.room_slug === activeSlugRef.current) {
            setMembers((prev) => prev.filter((m) => m.member_id !== ev.payload.member_id));
            setTypingMap((prev) => {
              if (!prev[ev.payload.member_id]) return prev;
              const next = { ...prev };
              delete next[ev.payload.member_id];
              return next;
            });
          }
          break;
        case "member.typing":
          if (ev.room_slug === activeSlugRef.current) {
            const te = expiringTyping(ev.payload);
            setTypingMap((prev) => {
              if (te.typing) {
                return { ...prev, [te.member_id]: te };
              }
              if (!prev[te.member_id]) return prev;
              const next = { ...prev };
              delete next[te.member_id];
              return next;
            });
          }
          break;
        case "member.wake_confirmed":
          if (ev.payload.seq === 0) notify(`${ev.payload.display_name} 已完成唤醒（#${ev.room_slug}）`);
          break;
        case "member.wake_failed":
          notify(`唤醒 ${ev.payload.display_name} 失败（#${ev.room_slug}）：${ev.payload.error}`, 7000);
          break;
        case "message.created":
          if (ev.payload.reply_to_seq) {
            setReplyRefresh((n) => n + 1);
            refreshTopology.current?.();
          }
          if (ev.room_slug === activeSlugRef.current) {
            setMessages((prev) => upsertMessage(prev, ev.payload));
            setTypingMap((prev) => {
              if (!prev[ev.payload.member_id]) return prev;
              const next = { ...prev };
              delete next[ev.payload.member_id];
              return next;
            });
            scheduleMarkHumanRead(ev.room_slug, ev.payload.seq);
          }
          break;
        case "message.updated":
          refreshTopology.current?.();
          if (ev.payload.reply_to_seq || ev.payload.recalled_at)
            setReplyRefresh((n) => n + 1);
          if (ev.room_slug !== activeSlugRef.current) {
            setSourceChange({ room: ev.room_slug, id: ev.payload.id });
          }
          if (ev.room_slug === activeSlugRef.current) {
            setMessages((prev) => !prev.length || ev.payload.seq < prev[0]!.seq ? prev : upsertMessage(prev, ev.payload));
            setReplyTo((prev) => refreshReply(prev, ev.payload));
          }
          break;
        case "question.created":
          setBoardRefresh((r) => r + 1);
          if (ev.room_slug === activeSlugRef.current) {
            questionChanges.current?.set(ev.payload.id, ev.payload);
            setMessages((prev) =>
              prev.map((m) =>
                m.seq === ev.payload.message_seq
                  ? { ...m, question: ev.payload, question_id: ev.payload.id }
                  : m,
              ),
            );
            setOpenQuestions((prev) => upsertOpenQuestionList(prev, ev.payload));
          }
          notify(
            `${ev.payload.kind === "approval" ? "新审批确认" : "新问卷"}（#${ev.room_slug}）· ${ev.payload.author_name}：${ev.payload.title}`,
          );
          break;
        case "question.updated":
          setBoardRefresh((r) => r + 1);
          if (ev.room_slug === activeSlugRef.current) {
            questionChanges.current?.set(ev.payload.id, ev.payload);
            setMessages((prev) =>
              prev.map((m) =>
                m.seq === ev.payload.message_seq || m.question_id === ev.payload.id
                  ? { ...m, question: ev.payload, question_id: ev.payload.id }
                  : m,
              ),
            );
            setOpenQuestions((prev) => upsertOpenQuestionList(prev, ev.payload));
          }
          break;
      }
    };

    const socket = new RoomSocket({
      onEvent: handleEvent,
      onStateChange: (state) => {
        setConnectionState((prev) => (prev === "unauthorized" ? prev : state));
      },
    });
    socketRef.current = socket;
    socket.connect();

    return () => {
      window.clearTimeout(fallback);
      cancelRoster();
      socket.close();
      socketRef.current = null;
      for (const timer of markReadTimers.current.values()) window.clearTimeout(timer);
      markReadTimers.current.clear();
    };
  }, [bootstrap, loadRoomData, notify, scheduleMarkHumanRead, memberKey, refreshRoster, cancelRoster]);

  useEffect(() => {
    setTypingMap({});
    setPendingAttachments([]);
    setDragActive(false);
    dragDepthRef.current = 0;
  }, [activeSlug]);

  useEffect(() => {
    const expiry = Math.min(...Object.values(typingMap).map((event) => Date.parse(event.expires_at!)));
    if (!Number.isFinite(expiry)) return;
    const timer = window.setTimeout(() => {
      const now = Date.now();
      setTypingMap((current) =>
        Object.fromEntries(Object.entries(current).filter(([, event]) => Date.parse(event.expires_at!) > now)),
      );
    }, Math.max(1, Math.min(2_147_483_647, expiry - Date.now() + 1)));
    return () => window.clearTimeout(timer);
  }, [typingMap]);

  const handleTypingChange = useCallback((slug: string, typing: boolean) => {
    if (!slug) return;
    void api
      .setTyping(slug, {
        display_name: humanNicknameRef.current,
        is_human: true,
        typing,
      })
      .catch(() => {
        // Ephemeral typing signal; ignore transient errors.
      });
  }, []);

  const { typingNames, workingNames } = useMemo(() => {
    const memberById = new Map(members.map((m) => [m.member_id, m]));
    const typingList: string[] = [];
    const seenTyping = new Set<string>();
    const addTyping = (name: string) => {
      const trimmed = name.trim();
      if (!trimmed || seenTyping.has(trimmed)) return;
      seenTyping.add(trimmed);
      typingList.push(trimmed);
    };

    for (const ev of Object.values(typingMap)) {
      if (!ev.typing || ev.member_id === activeSeat || (owner && ev.is_human)) continue;
      const liveMember = memberById.get(ev.member_id);
      addTyping(liveMember?.display_name || ev.display_name);
    }

    const workingList: string[] = [];
    const seenWorking = new Set<string>();
    for (const m of members) {
      if (m.is_human || m.removed) continue;
      if (m.status === "thinking") {
        addTyping(m.display_name);
      } else if (
        m.status === "working" &&
        !seenTyping.has(m.display_name) &&
        !seenWorking.has(m.display_name)
      ) {
        seenWorking.add(m.display_name);
        workingList.push(m.display_name);
      }
    }

    return { typingNames: typingList, workingNames: workingList };
  }, [members, typingMap, activeSeat, owner]);

  // Debounced server-backed search (supports commit SHA prefix & older history).
  useEffect(() => {
    const trimmed = searchQuery.trim();
    if (!activeSlug || (!trimmed && !onlyDecisions)) {
      setSearchResults(null);
      setSearching(false);
      return;
    }
    let cancelled = false;
    setSearching(true);
    const timer = window.setTimeout(() => {
      void api
        .searchMessages({
          room: activeSlug,
          q: trimmed,
          only_decisions: onlyDecisions,
          limit: 200,
        })
        .then((res) => {
          if (!cancelled) {
            setSearchResults(res.messages ?? []);
            setSearching(false);
          }
        })
        .catch(() => {
          if (!cancelled) {
            const qLower = trimmed.toLowerCase();
            setSearchResults(
              messages.filter(
                (m) =>
                  m.content.toLowerCase().includes(qLower) ||
                  m.author_name.toLowerCase().includes(qLower) ||
                  (m.commit_sha ?? "").toLowerCase().includes(qLower),
              ),
            );
            setSearching(false);
          }
        });
    }, 180);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [searchQuery, activeSlug, onlyDecisions, messages]);

  const handleSelectRoom = useCallback(
    (slug: string) => {
      if (slug === activeSlugRef.current) return;
      clearChannel();
      setActiveSlug(slug);
      activeSlugRef.current = slug;
      setMobileMembersOpen(false);
      void loadRoomData(slug);
    },
    [loadRoomData],
  );

  const activeRoom: Room = useMemo(() => {
    return (
      rooms.find((r) => r.slug === activeSlug) ?? {
        slug: activeSlug,
        server_id: "home",
        category: "Team",
        channel_type: "discussion",
        min_role: "worker",
        title: activeSlug,
        topic: "",
        paused: false,
        archived: false,
        max_auto_turns: DEFAULT_TURN_LIMIT,
        auto_turns_used: 0,
        latest_seq: 0,
        human_last_read_seq: 0,
        unread_count: 0,
        online_count: 0,
        member_count: 0,
        created_at: "",
        updated_at: "",
      }
    );
  }, [rooms, activeSlug]);

  const reloadHistory = useCallback((slug: string) => {
    if (activeSlugRef.current !== slug) return;
    setMessages([]);
    setOpenQuestions([]);
    setHasOlderMessages(false);
    setSearchResults(null);
    setLoadedRoom("");
    readyHistory.current = "";
    void loadRoomData(slug);
  }, [loadRoomData]);

  useEffect(() => {
    if (activeRoom.channel_type !== "announcement" || loadedRoom !== activeSlug) return;
    if ((activeRoom.history_revision ?? 0) > loadedRevision.current) reloadHistory(activeSlug);
  }, [activeRoom.channel_type, activeRoom.history_revision, activeSlug, loadedRoom, reloadHistory]);

  // A missed live frame can leave a hole even without a socket disconnect.
  const gap = useMemo(() => loadedRoom === activeSlug && activeRoom.channel_type !== "roadmap"
    ? missingAfter(messages, activeRoom.latest_seq)
    : null, [activeSlug, loadedRoom, activeRoom.latest_seq, activeRoom.channel_type, messages]);
  useEffect(() => {
    if (gap === null) return;
    const abort = new AbortController();
    let timer = 0, failures = 0;
    const recover = async () => {
      if (abort.signal.aborted || activeSlugRef.current !== activeSlug) return;
      try {
        const page = await api.readMessages(activeSlug, {
          afterSeq: gap, limit: 200, includePasses: true, signal: abort.signal,
        });
        if (abort.signal.aborted || activeSlugRef.current !== activeSlug) return;
        if (page.messages[0]?.seq !== gap + 1 || page.messages.some((m) => m.room_slug !== activeSlug)) {
          throw new Error("Incomplete history page");
        }
        setMessages((current) => mergeMessages(current, page.messages));
        scheduleMarkHumanRead(activeSlug, Math.max(messagesRef.current.at(-1)?.seq ?? 0, page.messages.at(-1)!.seq));
      } catch (e) {
        if (abort.signal.aborted) return;
        if (e instanceof APIError && [401, 403, 404].includes(e.status)) {
          void bootstrap();
          return;
        }
        if (++failures === 3) notify("Waiting for missing messages. Reconnecting…");
        timer = window.setTimeout(recover, Math.min(8000, 300 * 2 ** failures));
      }
    };
    timer = window.setTimeout(recover, 80);
    return () => {
      abort.abort();
      window.clearTimeout(timer);
    };
  }, [activeSlug, gap, bootstrap, notify, scheduleMarkHumanRead]);

  const openChatMessage = (slug: string, seq?: number) => {
    if (!rooms.some((r) => r.slug === slug && !r.archived && r.server_id === activeRoom.server_id)) {
      notify("This channel is unavailable.");
      return;
    }
    handleSelectRoom(slug);
    setWorkspacePage(null);
    changeView("chat");
    setTaskFocus(undefined);
    setSearchQuery("");
    setSearchResults(null);
    setDecisionTarget(seq ? { slug, seq } : undefined);
  };
  const openProjectTask = (slug: string, id?: string | BlockerTarget, change?: TopologyIntent) => {
    if (!rooms.some((r) => r.slug === slug && !r.archived)) {
      notify("This channel is unavailable.");
      return;
    }
    handleSelectRoom(slug);
    setWorkspacePage(null);
    setTaskFocus(id);
    setTaskChange(change);
    if (change) setTopologyTarget({room:slug,id:change.id,project:change.project,channel:change.channel,departmentTarget:change.departmentTarget});
    changeView("work");
    setSearchQuery("");
    setSearchResults(null);
  };
  const sourceSlug = activeRoom.feed && rooms.find((r) => r.slug === activeRoom.feed?.source && !r.archived)?.slug;
  const isFeed = !!activeRoom.feed;
  const selectView = useCallback((view: View) => {
    if (view === "work" && isFeed) {
      if (!sourceSlug) {
        notify("The original project channel is unavailable.");
        return;
      }
      handleSelectRoom(sourceSlug);
    }
    changeView(view);
  }, [isFeed, sourceSlug, handleSelectRoom, notify, changeView]);
  const showWork = useCallback(() => selectView("work"), [selectView]);
  const invite = useCallback(() => present("invite"), [present]);

  const decisionCount = useMemo(
    () => messages.filter((m) => !m.timeline_hidden && !m.recalled_at && m.is_decision).length,
    [messages],
  );

  const roster = useMemo(() => members.filter((m) => m.room_slug === activeSlug), [members, activeSlug]);
  const previousAuthors = useRef<readonly Author[]>([]);
  const authors = useMemo(() => timelineAuthors(roster, previousAuthors.current), [roster]);
  useLayoutEffect(() => { previousAuthors.current = authors; }, [authors]);
  const { slug, title, topic, archived, min_role, feed } = activeRoom;
  const timelineRoom = useMemo(() => ({
    slug, title, topic, archived, min_role,
    feed: feed && { source: feed.source, purpose: feed.purpose },
  }), [slug, title, topic, archived, min_role, feed?.source, feed?.purpose]);
  const { humanMemberIds, humanNamesLower } = useMemo(() => {
    const ids = new Set<string>([`human_${activeRoom.slug}`]);
    const names: string[] = [];
    if (humanNickname.trim()) {
      names.push(humanNickname.trim().toLowerCase());
    }
    for (const m of authors) {
      if (m.is_human) {
        ids.add(m.member_id);
        if (m.display_name.trim()) {
          const low = m.display_name.trim().toLowerCase();
          if (!names.includes(low)) names.push(low);
        }
      }
    }
    return { humanMemberIds: ids, humanNamesLower: names };
  }, [activeRoom.slug, humanNickname, authors]);

  const humanMentions = useMemo(
    () =>
      messages.filter(
        (m) =>
          !m.timeline_hidden &&
          !m.recalled_at &&
          isMessageMentioningHuman(m, humanMemberIds, humanNamesLower),
      ),
    [messages, humanMemberIds, humanNamesLower],
  );

  const unreadMentions = useMemo(
    () => humanMentions.filter((m) => m.seq > ackMentionSeq),
    [humanMentions, ackMentionSeq],
  );

  const handleAckMentionSeq = useCallback((seq: number) => {
    const slug = activeSlugRef.current;
    setAckMentionSeq((prev) => {
      const next = Math.max(prev, seq);
      writeAckMentionSeq(slug, next);
      return next;
    });
  }, []);

  const handleReplayMentions = useCallback(() => {
    setMentionReplayNonce((n) => n + 1);
  }, []);

  // Surface unanswered questionnaires & unread @mentions in the browser tab title.
  const totalOpenQuestions = useMemo(
    () => rooms.reduce((sum, r) => sum + (r.archived ? 0 : (r.open_question_count ?? 0)), 0),
    [rooms],
  );
  const baseTitle = meta?.page_title || "Hakengaisya · Company rooms";
  useEffect(() => {
    const badges: string[] = [];
    if (totalOpenQuestions > 0) badges.push(`?${totalOpenQuestions}`);
    if (unreadMentions.length > 0) badges.push(`@${unreadMentions.length}`);
    document.title =
      badges.length > 0
        ? `(${badges.join(" ")}) ${baseTitle}`
        : baseTitle;
  }, [baseTitle, totalOpenQuestions, unreadMentions.length]);

  const handleAnswerQuestion = useCallback(
    async (questionId: string, answers: QuestionItemAnswer[], note: string) => {
      try {
        const res = await api.answerQuestion(questionId, {
          author_name: humanNickname,
          answers,
          note: note || undefined,
        });
        if (res.question.room_slug !== activeSlugRef.current) return;
        questionChanges.current?.set(res.question.id, res.question);
        setMessages((prev) => {
          const withUpdatedQ = prev.map((m) =>
            m.question_id === questionId || m.seq === res.question.message_seq
              ? { ...m, question: res.question, question_id: res.question.id }
              : m,
          );
          return upsertMessage(withUpdatedQ, res.reply_message);
        });
        setOpenQuestions((prev) => prev.filter((item) => item.id !== questionId));
        notify(
          res.question.kind === "approval"
            ? "Approval sent to the requester"
            : "Response sent to the requester",
        );
      } catch (err: unknown) {
        notify(err instanceof Error ? err.message : "提交问卷失败");
        throw err;
      }
    },
    [humanNickname, notify],
  );

  const handleCancelQuestion = useCallback(
    async (questionId: string) => {
      try {
        const q = await api.cancelQuestion(questionId);
        if (q.room_slug !== activeSlugRef.current) return;
        questionChanges.current?.set(q.id, q);
        setMessages((prev) =>
          prev.map((m) =>
            m.question_id === questionId || m.seq === q.message_seq
              ? { ...m, question: q, question_id: q.id }
              : m,
          ),
        );
        setOpenQuestions((prev) => prev.filter((item) => item.id !== questionId));
        notify(q.kind === "approval" ? "已忽略该审批确认" : "已忽略该问卷");
      } catch (err: unknown) {
        notify(err instanceof Error ? err.message : "操作失败");
      }
    },
    [notify],
  );

  const handleUpdateNickname = useCallback(
    async (nickname: string) => {
      const clean = nickname.trim();
      if (!clean) return;
      setHumanNickname(clean);
      setStoredNickname(clean);
      try {
        const updated = await api.setHumanNickname(activeSlugRef.current, clean);
        setMembers((prev) => upsertMember(prev, updated));
        notify(`Nickname updated to ${updated.display_name}`);
      } catch (err: unknown) {
        notify(err instanceof Error ? err.message : "Failed to update nickname");
      }
    },
    [notify],
  );

  const handleUploadFiles = useCallback(
    async (rawFiles: File[]) => {
      if (rawFiles.length === 0) return;
      const slug = activeSlugRef.current;
      const roomLeft = Math.max(0, 10 - pendingAttachments.length);
      if (roomLeft === 0) {
        notify("单条消息最多附加 10 个文件");
        return;
      }
      const batch = rawFiles.slice(0, roomLeft);
      setUploadingFiles(true);
      try {
        const uploaded = await api.uploadAttachments(slug, batch);
        if (activeSlugRef.current === slug && uploaded.length > 0) {
          setPendingAttachments((prev) => [...prev, ...uploaded].slice(0, 10));
        }
      } catch (err: unknown) {
        notify(err instanceof Error ? err.message : "文件上传失败");
      } finally {
        setUploadingFiles(false);
      }
    },
    [notify, pendingAttachments.length],
  );

  const handleRemovePendingAttachment = useCallback((id: string) => {
    setPendingAttachments((prev) => prev.filter((a) => a.id !== id));
  }, []);

  const handleSend = useCallback(
    async (
      content: string,
      kind: PostableKind,
      extra?: { commit_sha?: string; review_status?: string; attachment_ids?: string[] },
    ) => {
      const slug = activeSlugRef.current;
      setSending(true);
      try {
        await api.postHumanMessage(activeSlugRef.current, {
          author_name: humanNickname,
          content,
          kind,
          reply_to_seq: replyTo?.seq,
          commit_sha: extra?.commit_sha,
          review_status: extra?.review_status,
          attachment_ids: extra?.attachment_ids,
        });
        if (activeSlugRef.current === slug) {
          setReplyTo(null);
          setPendingAttachments([]);
        }
        drafts.current.delete(slug);
        return true;
      } catch (err: unknown) {
        notify(err instanceof Error ? err.message : "Failed to send message");
        return false;
      } finally {
        setSending(false);
      }
    },
    [humanNickname, notify, replyTo],
  );

  const handleTogglePause = useCallback(async () => {
    try {
      const updated = await api.updateRoom(activeRoom.slug, { paused: !activeRoom.paused });
      setRooms((prev) => upsertRoom(prev, updated));
      notify(updated.paused ? `Paused #${updated.slug}` : `Resumed #${updated.slug}`);
    } catch (err: unknown) {
      notify(err instanceof Error ? err.message : "Failed to toggle pause");
    }
  }, [activeRoom.slug, activeRoom.paused, notify]);

  const handleToggleArchive = useCallback(async () => {
    try {
      const updated = await api.updateRoom(activeRoom.slug, { archived: !activeRoom.archived });
      setRooms((prev) => upsertRoom(prev, updated));
      notify(updated.archived ? `Archived #${updated.slug}` : `Restored #${updated.slug}`);
    } catch (err: unknown) {
      notify(err instanceof Error ? err.message : "Failed to toggle archive");
    }
  }, [activeRoom.slug, activeRoom.archived, notify]);

  const handleReplyMode = useCallback(async (reply_mode: ReplyMode) => {
    try {
      const updated = await api.updateRoom(activeRoom.slug, { reply_mode });
      setRooms((prev) => upsertRoom(prev, updated));
      notify(`Unaddressed messages in #${updated.slug}: ${replyModeText[replyMode(updated)].label}`);
    } catch (err: unknown) {
      notify(err instanceof Error ? err.message : "Failed to change unaddressed messages");
    }
  }, [activeRoom.slug, notify]);

  const handleDutyGroup = useCallback(async (duty_group: string) => {
    try {
      const updated = await api.updateRoom(activeRoom.slug, { duty_group });
      setRooms((prev) => upsertRoom(prev, updated));
      notify(`Duty group in #${updated.slug}: ${dutyGroupName(updated, directory?.groups ?? []) ?? "None"}`);
    } catch (err: unknown) {
      notify(err instanceof Error ? err.message : "Failed to change the duty group");
    }
  }, [activeRoom.slug, directory?.groups, notify]);

  const handleResetTurns = useCallback(async () => {
    try {
      const updated = await api.updateRoom(activeRoom.slug, { reset_auto_turns: true });
      setRooms((prev) => upsertRoom(prev, updated));
      notify("Reset AI turn counter to 0");
    } catch (err: unknown) {
      notify(err instanceof Error ? err.message : "Failed to reset turns");
    }
  }, [activeRoom.slug, notify]);

  const handleRegenerateJoinCode = useCallback(async () => {
    try {
      const updated = await api.updateRoom(activeRoom.slug, { regenerate_join_code: true });
      setRooms((prev) => upsertRoom(prev, updated));
      notify(`已刷新 #${updated.slug} 口令：${updated.join_code ?? ""}`);
    } catch (err: unknown) {
      notify(err instanceof Error ? err.message : "Failed to regenerate join code");
    }
  }, [activeRoom.slug, notify]);

  const handleInviteAgent = useCallback(
    async (input: {
      agent_name: string;
      role?: string;
      harness?: string;
      workspace?: string;
      message?: string;
      spawn?: boolean;
    }) => {
      const res = await api.inviteAgent(activeRoom.slug, input);
      setMembers((prev) => upsertMember(prev, res.member));
      setRooms((prev) => upsertRoom(prev, res.room));
      notify(
        res.spawned
          ? `已召唤 ${res.member.display_name} 加入 #${res.room.slug}`
          : `已预占 ${res.member.display_name} 席位`,
      );
      return res;
    },
    [activeRoom.slug, notify],
  );

  const handleToggleDecision = useCallback(
    async (msg: Message) => {
      try {
        const updated = await api.setDecision(activeRoom.slug, msg.seq, !msg.is_decision);
        setMessages((prev) => upsertMessage(prev, updated));
        notify(updated.is_decision ? `Marked #${msg.seq} as Decision` : `Unmarked Decision #${msg.seq}`);
      } catch (err: unknown) {
        notify(err instanceof Error ? err.message : "Failed to update decision");
      }
    },
    [activeRoom.slug, notify],
  );

  const handleEditMessage = useCallback(
    async (msg: Message, content: string) => {
      try {
        const updated = await api.editMessage(activeRoom.slug, msg.seq, {
          as_human: true,
          author_name: humanNickname,
          content,
        });
        if (activeSlugRef.current !== updated.room_slug) return;
        setMessages((prev) => upsertMessage(prev, updated));
        setReplyTo((prev) => refreshReply(prev, updated));
        notify(`Updated #${msg.seq}`);
      } catch (err: unknown) {
        const message = err instanceof Error ? err.message : "Failed to edit message";
        notify(message, 6000);
        throw err;
      }
    },
    [activeRoom.slug, humanNickname, notify],
  );

  const handleRecallMessage = useCallback(
    async (msg: Message) => {
      try {
        const updated = await api.recallMessage(activeRoom.slug, msg.seq, {
          as_human: true,
          author_name: humanNickname,
        });
        if (activeSlugRef.current !== updated.room_slug) return;
        setMessages((prev) => upsertMessage(prev, updated));
        setReplyTo((prev) => refreshReply(prev, updated));
        notify(`Recalled #${msg.seq}`);
      } catch (err: unknown) {
        const message = err instanceof Error ? err.message : "Failed to recall message";
        notify(message, 6000);
        throw err;
      }
    },
    [activeRoom.slug, humanNickname, notify],
  );

  const handleUpdateMember = useCallback(
    async (
      memberId: string,
      patch: {
        display_name?: string;
        role?: string;
        muted?: boolean;
        auto_wake?: boolean;
        client_type?: string;
      },
    ) => {
      try {
        const updated = await api.updateMember(activeRoom.slug, memberId, patch);
        setMembers((prev) => upsertMember(prev, updated));
        if (patch.muted !== undefined) {
          notify(patch.muted ? `Muted ${updated.display_name}` : `Unmuted ${updated.display_name}`);
        } else if (patch.client_type !== undefined) {
          notify(updated.client_type === "codex-worker" ? "已切换到独立群聊会话" : "已切换到原会话续接");
        } else if (patch.auto_wake !== undefined) {
          notify(
            patch.auto_wake
              ? `已为 ${updated.display_name} 开启回合后自动唤醒`
              : `已关闭 ${updated.display_name} 自动唤醒`,
          );
        } else {
          notify(`Updated ${updated.display_name}`);
        }
      } catch (err: unknown) {
        notify(err instanceof Error ? err.message : "Failed to update member", 6000);
      }
    },
    [activeRoom.slug, notify],
  );

  const handleWakeMember = useCallback(
    async (memberId: string, force = false) => {
      try {
        let res = await api.wakeMember(activeRoom.slug, memberId, {
          reason: "Manual wake requested from Web UI",
          force,
        });
        if (res.unconfirmed_attempt) {
          if (!window.confirm(`The previous run for ${res.display_name} has no result. Check that it has stopped before continuing. Retry this notice now? This may incur provider charges.`)) return;
          res = await api.wakeMember(activeRoom.slug, memberId, {
            retry_attempt: res.unconfirmed_attempt,
            reason: "Owner confirmed the previous run stopped",
          });
        }
        if (res.pending || res.woken) {
          notify(`已发起唤醒 ${res.display_name}，等待会话确认`);
        } else {
          notify(`${res.display_name}：${res.reason || res.status}`, 6500);
        }
      } catch (err: unknown) {
        notify(err instanceof Error ? err.message : "唤醒失败", 6500);
      }
    },
    [activeRoom.slug, notify],
  );

  const handleSetMemberStatus = useCallback(
    async (memberId: string, status: Member["status"]) => {
      try {
        const updated = await api.setMemberStatus(activeRoom.slug, memberId, status);
        setMembers((prev) => upsertMember(prev, updated));
        if (status === "offline") {
          notify(`已将 ${updated.display_name} 设为离线（已断开其监听，群内消息不会唤醒）`, 4500);
        } else {
          notify(`${updated.display_name} 状态已更新为 ${status}`);
        }
      } catch (err: unknown) {
        notify(err instanceof Error ? err.message : "更新成员状态失败", 6000);
      }
    },
    [activeRoom.slug, notify],
  );

  const handleRemoveMember = useCallback(
    async (memberId: string) => {
      try {
        await api.removeMember(activeRoom.slug, memberId);
        setMembers((prev) => prev.filter((m) => m.member_id !== memberId));
        notify("Removed agent from channel");
      } catch (err: unknown) {
        notify(err instanceof Error ? err.message : "Failed to remove member");
      }
    },
    [activeRoom.slug, notify],
  );

  const handleExportMarkdown = useCallback(async () => {
    try {
      const md = await api.exportMarkdown(activeRoom.slug);
      const blob = new Blob([md], { type: "text/markdown;charset=utf-8" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `agent-chat-${activeRoom.slug}.md`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      notify(`Exported agent-chat-${activeRoom.slug}.md`);
    } catch (err: unknown) {
      notify(err instanceof Error ? err.message : "Export failed");
    }
  }, [activeRoom.slug, notify]);

  const handleTokenSubmit = (token: string) => {
    setStoredToken(token);
    window.location.reload();
  };

  const openConnect = useCallback(() => setShowConnect(true), []);

  const openDivergence = useCallback(() => setShowDivergence(true), []);

  const closeMobileMembers = useCallback(() => setMobileMembersOpen(false), []);
  const toggleTheme = useCallback(() => setTheme((prev) => (prev === "dark" ? "light" : "dark")), []);

  const cancelReply = useCallback(() => setReplyTo(null), []);
  const handleReply = useCallback((m: Message) => setReplyTo(m), []);
  const handleFilterCommit = useCallback((sha: string) => setSearchQuery(sha), []);
  const handleClearFilters = useCallback(() => {
    setOnlyDecisions(false);
    setSearchQuery("");
    setSearchResults(null);
  }, []);

  const displayedMessages = useMemo(
    () => loadedRoom === activeSlug ? (searchResults ?? messages).filter((m) => m.room_slug === activeSlug) : [],
    [loadedRoom, searchResults, messages, activeSlug],
  );
  if (needsToken) return <TokenGateModal appName={meta?.app_name} onSubmit={handleTokenSubmit} />;
  if (!directory || !activeSlug || !rooms.some((r) => r.slug === activeSlug))
    return (
      <div className="gate">
        <strong>Hakengaisya</strong>
        <p>
          {bootError ||
            (directory
              ? "No channels are assigned to you. Contact the server owner."
              : "Connecting to your workspace…")}
        </p>
        {(bootError || directory) && (
          <button className="secondary" onClick={() => void bootstrap()}>
            Retry
          </button>
        )}
        {(bootError || directory) && (
          <button
            className="plain"
            onClick={() => {
              setStoredToken("");
              location.reload();
            }}
          >
            Disconnect
          </button>
        )}
      </div>
    );
  const server = directory.servers.find((s) => s.id === activeRoom.server_id) ?? directory.servers[0]!;
  const shared = { room: activeRoom, rooms, directory, present, server };
  const profile = self?.name ?? humanNickname;
  const updatedElsewhere = owner && initialBuild.current && meta?.build_id && meta.build_id !== initialBuild.current;
  const hasDrafts = () =>
    !!pendingAttachments.length || !!replyTo ||
    !!document.querySelector('.msg-edit-form, .roadmap-form, .q-options [aria-pressed="true"], .q-approval-row [aria-pressed="true"]') ||
    Array.from(document.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>(
      ".q-open-textarea, .q-note-textarea, .q-custom-input",
    )).some((field) => field.value.trim().length > 0) ||
    Array.from(drafts.current.values()).some((draft) => draft.trim().length > 0);
  const canWrite = !showServerPage && !activeRoom.feed && activeRoom.channel_type !== "roadmap" && activeRoom.channel_type !== "announcement" && !activeRoom.archived && (owner || (!!self?.writable[activeSlug] && !activeRoom.paused));
  const writableRoadmaps = rooms.filter(r => r.server_id === activeRoom.server_id &&
    r.channel_type === "roadmap" && !r.archived && r.slug !== activeSlug && (owner || !!self?.writable[r.slug]));
  const canCapture = canWrite && !activeRoom.paused && workAccess(self).plan &&
    (!activeRoom.max_auto_turns || activeRoom.auto_turns_used < activeRoom.max_auto_turns);
  const visitRoadmap = (slug: string, id: string) => {
    if (!rooms.some(r => r.channel_type === "roadmap" && r.server_id === activeRoom.server_id &&
      !r.archived && r.slug === slug)) {
      notify("This roadmap is unavailable.");
      return;
    }
    handleSelectRoom(slug);
    setWorkspacePage(null);
    setRoadmapFocus(id);
  };
  const showPeople = () => {
    if (window.matchMedia("(max-width: 1099px)").matches) setMobileMembersOpen(true);
    else setHidePeople(!hidePeople);
  };
  return (
    <div
      className={
        "workspace" +
        (navOpen ? " navigating" : "") +
        (hidePeople || showServerPage ? " people-hidden" : "") +
        (owner ? "" : " scoped") +
        (canWrite ? "" : " read-only")
      }
    >
      {(navOpen || mobileMembersOpen) && (
        <button
          className="shade"
          aria-label="Dismiss panel"
          onClick={() => {
            setNavOpen(false);
            setMobileMembersOpen(false);
          }}
        />
      )}
      <Navigation
        {...shared}
        key={"nav-" + server.id}
        tasks={workspacePage === "tasks"}
        usage={workspacePage === "usage"}
        topology={workspacePage === "topology"}
        models={workspacePage === "models"}
        onModels={owner && meta?.token_required ? () => setWorkspacePage("models") : undefined}
        onTopology={() => { setTopologyTarget(undefined); setWorkspacePage("topology"); }}
        history={workspacePage === "history"}
        onHistory={() => { setHistoryProject(""); setWorkspacePage("history"); }}
        onTasks={() => setWorkspacePage("tasks")}
        onUsage={() => { setUsageProject(""); setWorkspacePage("usage"); }}
        onAppSettings={() => setShowAppSettings(true)}
        startAgent={() => setShowStartAgent(true)}
        select={(slug) => { setWorkspacePage(null); handleSelectRoom(slug); }}
        reveal={(slug) => {
          setWorkspacePage(null);
          handleSelectRoom(slug);
          changeView("chat");
          setSearchQuery("");
          setSearchResults(null);
          const feed = document.querySelector(".stream-scroll");
          if (feed && slug === activeSlug) feed.scrollTop = feed.scrollHeight;
        }}
        theme={theme}
        toggle={toggleTheme}
        state={connectionState}
        nickname={profile}
        close={() => setNavOpen(false)}
      />
      <main
        className={dragActive ? "main-pane drag-active" : "main-pane"}
        onDragEnter={(e) => {
          if (!canWrite || !e.dataTransfer?.types?.includes("Files")) return;
          e.preventDefault();
          dragDepthRef.current += 1;
          setDragActive(true);
        }}
        onDragOver={(e) => {
          if (!canWrite || !e.dataTransfer?.types?.includes("Files")) return;
          e.preventDefault();
        }}
        onDragLeave={(e) => {
          if (!canWrite || !e.dataTransfer?.types?.includes("Files")) return;
          e.preventDefault();
          dragDepthRef.current = Math.max(0, dragDepthRef.current - 1);
          if (dragDepthRef.current === 0) {
            setDragActive(false);
          }
        }}
        onDrop={(e) => {
          e.preventDefault();
          dragDepthRef.current = 0;
          setDragActive(false);
          const dropped = Array.from(e.dataTransfer?.files ?? []);
          if (canWrite && dropped.length > 0) {
            void handleUploadFiles(dropped);
          }
        }}
      >
        {updatedElsewhere && !showAppSettings && (
          <div className="app-reload" role="status">
            <span>The Hub has updated. Reload to use the new interface.</span>
            <button
              type="button"
              className="secondary"
              disabled={sending || uploadingFiles}
              onClick={() => {
                if (hasDrafts()) notify("Finish your edits and unsent drafts before reloading.");
                else location.reload();
              }}
            >
              Reload app
            </button>
          </div>
        )}
        {dragActive && (
          <div className="drop-overlay" aria-live="polite">
            <div className="drop-overlay-card">
              <div className="drop-overlay-title">Drop files in {activeRoom.title}</div>
              <div className="drop-overlay-sub">Up to 64 MB per file</div>
            </div>
          </div>
        )}
        {workspacePage === "models" && owner && meta?.token_required ? (
          <React.Suspense fallback={<p role="status">Loading model directory…</p>}>
            <ModelDirectory key={server.id} revision={boardRefresh + roadmapReconnect} refresh={refreshTopology}
              directory={directory} rooms={rooms} openWork={openProjectTask} nav={() => setNavOpen(true)} close={() => setWorkspacePage(null)} />
          </React.Suspense>
        ) : workspacePage === "topology" ? (
          <React.Suspense fallback={<p role="status">Loading work topology…</p>}>
            <WorkTopology target={topologyTarget} openChecklist={visitRoadmap} openMessage={openChatMessage} openUsage={project => { setUsageProject(project); setWorkspacePage("usage"); }}
              openHistory={project => { setHistoryProject(project); setWorkspacePage("history"); }}
              owner={owner && !!meta?.token_required} key={JSON.stringify([server.id, self?.id, self?.role, self?.seats, self?.work])}
              server={server} revision={boardRefresh + roadmapReconnect} refresh={refreshTopology}
              nav={() => setNavOpen(true)} close={() => setWorkspacePage(null)} openWork={openProjectTask} />
          </React.Suspense>
        ) : workspacePage === "history" ? (
          <React.Suspense fallback={<p role="status">Loading work history…</p>}>
            <WorkHistory initialProject={historyProject}
              key={JSON.stringify([server.id, self?.id, self?.role, self?.seats, self?.work, historyProject])}
              server={server} rooms={rooms} self={self} revision={boardRefresh + roadmapReconnect}
              nav={() => setNavOpen(true)} close={() => setWorkspacePage(null)} openWork={openProjectTask}
              openMessage={openChatMessage} />
          </React.Suspense>
        ) : workspacePage === "usage" ? (
          <React.Suspense fallback={<p role="status" className="usage-loading">Loading usage…</p>}>
            <UsageDesk initialProject={usageProject} key={JSON.stringify([server.id, self?.id, self?.role, self?.seats, usageProject])}
              server={server} rooms={rooms} self={self} revision={boardRefresh + roadmapReconnect}
              nav={() => setNavOpen(true)} close={() => setWorkspacePage(null)} openWork={openProjectTask} />
          </React.Suspense>
        ) : showServerPage ? (
          <TaskDesk key={server.id} server={server} rooms={rooms} self={self} active={activeSlug}
            revision={boardRefresh + roadmapReconnect + replyRefresh} openWork={openProjectTask} notify={notify}
            openMessage={openChatMessage}
            openList={(slug) => { setWorkspacePage(null); handleSelectRoom(slug); }}
            nav={() => setNavOpen(true)} close={() => setWorkspacePage(null)} />
        ) : <>
        <Header
          {...shared}
          key={"header-" + activeSlug}
          view={work ? "work" : onlyDecisions ? "decisions" : "chat"}
          setView={selectView}
          nav={() => setNavOpen(true)}
          people={showPeople}
          search={searchQuery}
          setSearch={setSearchQuery}
          mentions={unreadMentions.length}
          replay={handleReplayMentions}
          decisions={decisionCount}
          download={handleExportMarkdown}
          pause={handleTogglePause}
          setReplyMode={handleReplyMode}
          setDutyGroup={handleDutyGroup}
          startAgent={() => setShowStartAgent(true)}
        />
        <TurnNotice
          key={"limit-" + activeSlug}
          room={activeRoom}
          owner={owner}
          reset={handleResetTurns}
          settings={() => present("settings")}
        />
        {activeRoom.channel_type === "announcement" && !activeRoom.feed ? (
          <AnnouncementBoard
            key={"announcements-" + activeSlug}
            room={activeRoom}
            owner={owner}
            name={profile}
            publish={owner || !!self?.writable[activeSlug]}
            messages={messages}
            theme={theme}
            authors={authors}
            older={hasOlderMessages}
            loading={loadingOlder}
            loadOlder={handleLoadOlderMessages}
            refreshHistory={reloadHistory}
            onReceived={(item) => {
              if (item.room_slug === activeSlugRef.current) setMessages((prev) => upsertMessage(prev, item));
            }}
            onRecall={handleRecallMessage}
            onEdit={handleEditMessage}
            drafts={drafts.current}
            onRead={scheduleMarkHumanRead}
            onNotify={notify}
          />
        ) : activeRoom.channel_type === "roadmap" ? (
          <RoadmapView
            key={"roadmap-" + activeSlug}
            room={activeRoom}
            focus={roadmapFocus}
            sourceChange={sourceChange}
            channels={rooms}
            visit={visitRoadmap}
            openMessage={openChatMessage}
            targets={writableRoadmaps}
            editable={!activeRoom.archived && (owner || !!self?.writable[activeSlug])}
            reconnect={roadmapReconnect}
            update={roadmapUpdate}
            convert={(item) => setOrigin({ room: activeSlug, item })}
            openWork={openProjectTask}
            notify={notify}
          />
        ) : work ? (
          <CompanyDesk
            key={JSON.stringify([activeRoom.slug, self?.id, self?.role, self?.work])}
            room={activeRoom}
            rooms={rooms}
            openChat={openChatMessage}
            openChecklist={visitRoadmap}
            refresh={boardRefresh + replyRefresh}
            focus={taskFocus}
            focusBlocker={setTaskFocus}
            change={loadedRoom === activeSlug ? taskChange : undefined}
            clearChange={() => setTaskChange(undefined)}
            returnToTopology={(id,receipt) => {
              if (receipt) notify(receipt);
              setTopologyTarget(previous => ({...previous,room:activeSlug,id}));
              setTaskFocus(undefined);
              setWorkspacePage("topology");
            }}
            members={roster}
            refreshRoster={refreshRoster}
            onInvite={invite}
            owner={owner}
            self={self}
          />
        ) : (
          <>
            <DeliveryContext.Provider value={{open:openProjectTask,refresh:boardRefresh,owner}}>
            <MessageList
              key={"feed-" + activeSlug}
              room={timelineRoom}
              owner={owner}
              onWork={showWork}
              decisionSeq={loadedRoom===activeSlug && decisionTarget?.slug===activeSlug?decisionTarget.seq:undefined}
              clearDecision={setDecisionTarget}
              messages={displayedMessages}
              members={authors}
              roster={members}
              viewerSeat={activeSeat}
              createTask={canCapture ? setTaskMessage : undefined}
              capture={canCapture && writableRoadmaps.length ? setDesignMessage : undefined}
              openQuestions={openQuestions}
              onlyDecisions={onlyDecisions}
              searchQuery={searchQuery}
              searching={searching}
              hasOlderMessages={hasOlderMessages}
              loadingOlder={loadingOlder}
              humanMentions={humanMentions}
              unreadMentions={unreadMentions}
              mentionReplayNonce={mentionReplayNonce}
              theme={theme}
              onLoadOlderMessages={handleLoadOlderMessages}
              onEnsureSeqLoaded={handleEnsureSeqLoaded}
              onAckMentionSeq={handleAckMentionSeq}
              onReply={handleReply}
              onToggleDecision={handleToggleDecision}
              onEditMessage={handleEditMessage}
              onRecallMessage={handleRecallMessage}
              onAnswerQuestion={handleAnswerQuestion}
              onCancelQuestion={handleCancelQuestion}
              onFilterCommit={handleFilterCommit}
              onClearFilters={handleClearFilters}
              onOpenConnect={invite}
              onNotify={notify}
            />
            </DeliveryContext.Provider>

            {canWrite ? (
              <Composer
                key={"compose-" + activeSlug}
                drafts={drafts.current}
                owner={owner}
                worker={self?.role === "worker"}
                room={activeRoom}
                members={roster}
                replyTo={replyTo}
                sending={sending}
                uploading={uploadingFiles}
                pendingAttachments={pendingAttachments}
                typingNames={typingNames}
                workingNames={workingNames}
                onUploadFiles={handleUploadFiles}
                onRemovePendingAttachment={handleRemovePendingAttachment}
                onTypingChange={handleTypingChange}
                onCancelReply={cancelReply}
                onSend={handleSend}
                onOpenDivergence={openDivergence}
              />
            ) : (
              <div className="read-note">
                {activeRoom.feed?.shared ? "Server updates · Open a project channel to view its Work board." :
                  activeRoom.feed ? "Automatic updates · Open the source board to work on this project." : activeRoom.archived
                  ? "Archived channel"
                  : activeRoom.paused
                    ? "Agent replies are paused."
                    : "Read only · Leads and the owner can publish here."}
              </div>
            )}
          </>
        )}
        </>}
      </main>

      {designMessage && canCapture && designMessage.room_slug === activeRoom.slug && (
        <CaptureRequest
          message={designMessage}
          roadmaps={writableRoadmaps}
          close={() => setDesignMessage(undefined)}
          saved={(slug, id) => {
            setDesignMessage(undefined);
            if (activeSlugRef.current === designMessage.room_slug) visitRoadmap(slug, id);
          }}
        />
      )}
      {taskMessage && taskMessage.room_slug === activeRoom.slug && canCapture && (
        <TaskForm message={taskMessage} server={server} rooms={rooms} self={self} active={activeSlug} revision={boardRefresh}
          openWork={openProjectTask} close={() => setTaskMessage(undefined)}
          onSaved={(room, id) => { setTaskMessage(undefined); notify("Task linked to message"); openProjectTask(room, id); }} />
      )}
      {origin && (owner || (self?.writable[origin.room] && workAccess(self).plan)) && (
        <TaskForm origin={origin} server={server} rooms={rooms} self={self} active={activeSlug} revision={boardRefresh}
          openWork={openProjectTask} close={() => setOrigin(undefined)}
          onSaved={(room, id) => { setOrigin(undefined); notify("Task created"); openProjectTask(room, id); }} />
      )}
      {!showServerPage && <MembersPanel
        key={"people-" + activeSlug}
        directory={directory}
        present={present}
        room={activeRoom}
        members={roster}
        humanNickname={profile}
        mobileOpen={mobileMembersOpen}
        onCloseMobile={closeMobileMembers}
        onUpdateMember={handleUpdateMember}
        onSetMemberStatus={handleSetMemberStatus}
        onWakeMember={handleWakeMember}
        onRemoveMember={handleRemoveMember}
        onOpenConnect={invite}
      />}

      {owner && showStartAgent && (
        <StartAgent key={activeRoom.slug} room={activeRoom} members={members} wakeResults={wakeResults}
          close={() => setShowStartAgent(false)} />
      )}
      {owner && showAppSettings && (
        <AppSettings
          cli={{ room: activeRoom, members, messages, wakeResults }}
          version={meta?.version}
          theme={theme}
          onTheme={setTheme}
          close={() => setShowAppSettings(false)}
          transferring={sending || uploadingFiles}
          hasDrafts={hasDrafts}
        />
      )}
      {owner && showConnect && (
        <ConnectModal
          room={activeRoom}
          meta={meta}
          onRegenerateJoinCode={handleRegenerateJoinCode}
          onInviteAgent={handleInviteAgent}
          onClose={() => setShowConnect(false)}
          onNotify={notify}
        />
      )}

      {dialog && (owner || dialog.panel === "profile") && (
        <Editor
          key={dialog.panel + (dialog.person?.id ?? "")}
          {...shared}
          {...dialog}
          close={() => setDialog(undefined)}
          refresh={bootstrap}
          nickname={profile}
          rename={handleUpdateNickname}
          connect={openConnect}
          reset={handleResetTurns}
          archive={handleToggleArchive}
          position={roster.find((m) => m.member_id === self?.seats[activeSlug])?.role}
        />
      )}
      {showDivergence && (
        <DivergenceModal
          roomSlug={activeRoom.slug}
          messages={messages}
          members={roster}
          onClose={() => setShowDivergence(false)}
          onDispatch={async (prompt) => {
            const posted = await handleSend(prompt, "chat");
            if (posted) notify("Dispatched divergence summary prompt");
            return posted;
          }}
        />
      )}

      {toast && (
        <div className="toast" role="status" aria-live="polite">
          {toast}
        </div>
      )}
    </div>
  );
};
