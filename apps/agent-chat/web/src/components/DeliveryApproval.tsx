import { createContext, useContext, useEffect, useRef, useState } from "react";
import { ArrowUpRight, ClipboardCheck, GitMerge, RotateCw } from "lucide-react";
import { APIError, request } from "../api/client";
import type { Question, Room } from "../types/domain";
import { Dialog } from "./Workspace";
import { ReviewMeter, peersPending, reviewRequirements, type ReviewData } from "./PeerReview";
import "../styles/delivery-approval.css";

export type DeliveryRef = {
  server: string;
  project: string;
  task: string;
  version: number;
  fingerprint: string;
};
type Receipt = {
  request_id: string;
  expired_at?: string;
  actor: string;
  actor_name?: string;
  at: string;
  decision: string;
  seq?: number;
  version: number;
  evidence?: string;
  note?: string;
};
export type Delivery = DeliveryRef &
  ReviewData & {
    question_id?: string;
    message_seq?: number;
    chat: string;
    project_title: string;
    worker: string;
    worker_name: string;
    reviewer: string;
    reviewer_name: string;
    result: string;
    evidence: string;
    acceptance: string;
    title: string;
    state: string;
    current_version: number;
    review?: Receipt;
    merge?: Receipt;
    stale: boolean;
    closed: boolean;
    can_review: boolean;
    can_merge: boolean;
  };

export const DeliveryContext = createContext<{
  open: (slug: string, id?: string) => void;
  refresh: number;
  owner: boolean;
}>({ open: () => {}, refresh: 0, owner: false });

function reference(c: Delivery): DeliveryRef {
  const { server, project, task, version, fingerprint } = c;
  return { server, project, task, version, fingerprint };
}

export function DeliveryRequest({
  task,
  rooms,
  owner,
  done,
  close,
}: {
  task: Delivery;
  rooms: Room[];
  owner: boolean;
  done: (chat: string, seq: number) => void;
  close: () => void;
}) {
  const [chat, setChat] = useState(task.project);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function create() {
    if (busy) return;
    setBusy(true);
    try {
      const posted = await request<{ question: Question }>(
        "/api/v1/rooms/" + encodeURIComponent(chat) + "/questions",
        {
          method: "POST",
          headers: owner ? { "X-Hakengaisya-Owner": "board" } : { "X-Hakengaisya-Member": "board" },
          body: JSON.stringify({ delivery: reference(task) }),
        },
      );
      done(chat, posted.question.message_seq);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Card could not be created.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <Dialog
      title={peerSignoff(task) ? "Request merge permission" : "Request delivery decisions"}
      close={() => {
        if (!busy) close();
      }}
    >
      <div className="ws-fields delivery-request">
        <strong>
          {task.task} · v{task.version} · {task.title}
        </strong>
        <p>
          {task.project_title} · {task.worker_name} → {task.reviewer_name}
        </p>
        <dl>
          <dt>Delivery</dt>
          <dd>{task.result}</dd>
          <dt>Evidence</dt>
          <dd>{task.evidence}</dd>
        </dl>
        <label>
          Post the card in
          <select value={chat} onChange={(e) => setChat(e.target.value)}>
            {rooms
              .filter(
                (r) =>
                  r.server_id === task.server &&
                  !r.archived &&
                  !r.feed &&
                  !["announcement", "roadmap"].includes(r.channel_type),
              )
              .map((r) => (
                <option key={r.slug} value={r.slug}>
                  {r.title} · #{r.slug}
                </option>
              ))}
          </select>
        </label>
        <p>
          Only people with access to both channels can see the delivery details.{" "}
          {reviewGuidance(task)} The owner decides local merge permission separately.
        </p>
        {error && <p role="alert">{error}</p>}
        <footer>
          <button className="secondary" disabled={busy} onClick={close}>
            Cancel
          </button>
          <button className="primary" disabled={busy} onClick={() => void create()}>
            Post decision card
          </button>
        </footer>
      </div>
    </Dialog>
  );
}

const peerSignoff = (card: Delivery) =>
  card.review_policy?.mode === "cross_review" &&
  (card.reviewer === "peer_review" || card.reviewer === "human_" + card.project);

const label: Record<string, string> = {
  allow: "Local merge allowed",
  expired: "Earlier permission expired",
  deny: "Local merge denied",
  defer: "Deferred",
  accept: "Delivery accepted",
  return: "Returned for changes",
  accepted: "Accepted",
  queued: "Queued",
  review: "Awaiting review",
  cancelled: "Cancelled",
};
function reviewGuidance(card: Delivery) {
  if (card.closed || card.stale || card.state !== "review") return null;
  if (peerSignoff(card)) {
    return "Independent peers decide acceptance. Vote in Work. A chat reply does not count.";
  }
  if (card.reviewer === "human_" + card.project) return "The workspace owner decides acceptance.";
  if (peersPending(card)) return "Vote in Work. The supervisor signs after the ballot.";
  return "The assigned supervisor decides acceptance.";
}

export function DeliveryStatus({ card }: { card: Delivery }) {
  return (
    <div className="delivery-results">
      {card.review && (
        <p>
          <ClipboardCheck size={15} />
          {label[card.review.decision]} · v{card.review.version}
          {card.review.seq && <span>#{card.review.seq}</span>}
        </p>
      )}
      {card.merge && (
        <p>
          <GitMerge size={15} />
          {card.stale && card.merge.decision === "allow"
            ? "Earlier permission expired"
            : label[card.merge.decision]}
          {card.merge.decision === "allow" && !card.stale && <span>Execution unverified</span>}
        </p>
      )}
    </div>
  );
}

function Choices({
  legend,
  options,
  value,
  set,
  disabled,
}: {
  legend: string;
  options: [string, string][];
  value: string;
  set: (value: string) => void;
  disabled: boolean;
}) {
  return (
    <fieldset className="delivery-choices" disabled={disabled}>
      <legend>{legend}</legend>
      <div>
        {options.map(([id, text]) => (
          <button
            key={id}
            type="button"
            aria-pressed={value === id}
            onClick={() => set(value === id ? "" : id)}
          >
            {text}
          </button>
        ))}
      </div>
    </fieldset>
  );
}

export function DeliveryApproval({ question }: { question: Question }) {
  const { open, refresh, owner } = useContext(DeliveryContext);
  const [card, setCard] = useState<Delivery>();
  const [review, setReview] = useState("");
  const [seenVotes, setSeenVotes] = useState<number>();
  const [merge, setMerge] = useState("");
  const [note, setNote] = useState("");
  const [evidence, setEvidence] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [retry, setRetry] = useState(0);
  const version = useRef(0);
  const pending = useRef<{ id: string; body: string } | undefined>(undefined);
  const path =
    "/api/v1/rooms/" +
    encodeURIComponent(question.room_slug) +
    "/delivery/" +
    encodeURIComponent(question.id);
  useEffect(() => {
    const n = ++version.current;
    const abort = new AbortController();
    request<Delivery>(path, { signal: abort.signal })
      .then((data) => {
        if (n === version.current) {
          setCard(data);
          setError("");
        }
      })
      .catch((e) => {
        if (n !== version.current || abort.signal.aborted) return;
        if (e instanceof APIError && [403, 404].includes(e.status)) setCard(undefined);
        setError(e instanceof Error ? e.message : "Check the current project before deciding.");
      });
    return () => abort.abort();
  }, [path, question.status, refresh, retry]);
  const staleVote = Boolean(review && seenVotes !== card?.review_revision);
  const selectedReview = card?.can_review && !staleVote ? review : "";
  const selectedMerge = card?.can_merge ? merge : "";
  const showReviewFields = ["accept", "return"].includes(selectedReview);
  const requiredReview = reviewRequirements(owner, selectedReview, card?.review_policy);
  const incompleteReview =
    showReviewFields &&
    ((requiredReview.note && !note.trim()) || (requiredReview.evidence && !evidence.trim()));
  const invalid = selectedReview === "return" && selectedMerge === "allow";
  async function submit() {
    if (
      !card ||
      busy ||
      invalid ||
      incompleteReview ||
      staleVote ||
      (!selectedReview && !selectedMerge) ||
      (selectedReview === "accept" && peersPending(card))
    )
      return;
    const data = {
      ...reference(card),
      review: selectedReview,
      review_revision: selectedReview ? card.review_revision : undefined,
      merge: selectedMerge,
      evidence: showReviewFields ? evidence.trim() : "",
      note: showReviewFields ? note.trim() : "",
    };
    const body = JSON.stringify(data);
    if (!pending.current || pending.current.body !== body)
      pending.current = { body, id: crypto.randomUUID() };
    ++version.current;
    setBusy(true);
    setError("");
    try {
      const result = await request<Delivery>(path, {
        method: "POST",
        headers: owner ? { "X-Hakengaisya-Owner": "board" } : { "X-Hakengaisya-Member": "board" },
        body: JSON.stringify({ ...data, request_id: pending.current.id }),
      });
      ++version.current;
      setCard(result);
      setReview("");
      setMerge("");
      setEvidence("");
      setNote("");
      pending.current = undefined;
    } catch (e) {
      setError(e instanceof Error ? e.message : "No verified receipt. Retry these choices or refresh.");
      if (e instanceof APIError && e.status === 409) setRetry((n) => n + 1);
      if (e instanceof APIError && [403, 404].includes(e.status)) setCard(undefined);
    } finally {
      setBusy(false);
    }
  }
  const canDecide = card && (card.can_merge || card.can_review);
  const guidance = card && reviewGuidance(card);
  return (
    <section className="delivery-approval" aria-label="Delivery decisions">
      <header>
        <ClipboardCheck size={18} />
        <strong>Delivery decisions</strong>
        <button
          className="plain"
          aria-label="Refresh decisions"
          disabled={busy}
          onClick={() => setRetry((n) => n + 1)}
        >
          <RotateCw size={14} />
        </button>
      </header>
      {!card && !error && <p>Loading delivery…</p>}
      {card && (
        <>
          <div className="delivery-title">
            <strong>
              {card.task} · v{card.version} · {card.title}
            </strong>
            <button type="button" onClick={() => open(card.project, card.task)}>
              Open Work <ArrowUpRight size={14} />
            </button>
          </div>
          <p className="delivery-meta">
            {card.project_title} · {card.worker_name} → {card.reviewer_name}
          </p>
          <dl>
            <dt>Criteria</dt>
            <dd>{card.acceptance}</dd>
            <dt>Delivery</dt>
            <dd>{card.result}</dd>
            <dt>Evidence</dt>
            <dd>{card.evidence}</dd>
          </dl>
          <DeliveryStatus card={card} />
          {(card.review || card.merge) && (
            <details className="delivery-log">
              <summary>Decision history</summary>
              {card.review && (
                <p>
                  {card.reviewer_name} · {label[card.review.decision]} ·{" "}
                  {new Date(card.review.at).toLocaleString()}
                </p>
              )}
              {card.merge && (
                <p>
                  Workspace owner ·{" "}
                  {card.merge.decision === "expired" ? "Previously allowed" : label[card.merge.decision]} ·{" "}
                  {new Date(card.merge.at).toLocaleString()}
                  {card.merge.expired_at && (
                    <> · Expired {new Date(card.merge.expired_at).toLocaleString()}</>
                  )}
                </p>
              )}
              {card.merge?.decision === "allow" && !card.stale && (
                <p>
                  Applies to {card.task} v{card.version} only. No merge execution has been recorded.
                </p>
              )}
            </details>
          )}
          {(card.review?.evidence || card.review?.note) && (
            <details>
              <summary>Review details</summary>
              {peerSignoff(card) && (card.review_votes?.length ?? 0) > 1 ? (
                card.review_votes?.map((vote, i) => (
                  <div key={vote.revision}>
                    <b>{vote.member === card.review?.actor && card.review.actor_name ? card.review.actor_name : "Reviewer " + (i + 1)} · {vote.decision === "approve" ? "Approved" : "Changes requested"}</b>
                    <p>{vote.note}</p>
                    <p>Evidence · {vote.evidence}</p>
                  </div>
                ))
              ) : (<>
                {card.review.evidence && <p>Evidence · {card.review.evidence}</p>}
                {card.review.note && <p>Note · {card.review.note}</p>}
              </>)}
            </details>
          )}
          <p className="delivery-meta" role="status">
            {card.stale && !card.closed ? "This version changed. Check the current delivery. " : ""}
            {label[card.state] ?? card.state} · v{card.current_version}
            {card.state === "review" && " · Review by " + card.reviewer_name}
            {card.closed && !card.review && " · Card closed"}
          </p>
          <ReviewMeter item={card} panel={peerSignoff(card)} />
          {guidance && <p className="delivery-meta">{guidance}</p>}
          {!card.stale && !card.closed && (!card.merge || card.merge.decision === "defer") && (
            <p className="delivery-meta">The owner can decide local merge permission separately.</p>
          )}
          {staleVote && <p role="alert">Peer votes changed. Check the current evidence and choose again.</p>}
          {canDecide && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void submit();
              }}
            >
              {card.can_review && (
                <Choices
                  legend="Review this delivery"
                  value={selectedReview}
                  set={(choice) => {
                    setSeenVotes(card.review_revision);
                    setReview(choice);
                  }}
                  disabled={busy}
                  options={[
                    ...(!peersPending(card) ? [["accept", "Accept"] as [string, string]] : []),
                    ["return", "Return for changes"],
                    ["defer", "Decide later"],
                  ]}
                />
              )}
              {showReviewFields && (
                <div className="delivery-notes">
                  <label>
                    Review evidence{requiredReview.evidence ? "" : " (optional)"}
                    <input
                      value={evidence}
                      disabled={busy}
                      required={requiredReview.evidence}
                      maxLength={500}
                      onChange={(e) => setEvidence(e.target.value)}
                    />
                  </label>
                  <label>
                    Review note{requiredReview.note ? "" : " (optional)"}
                    <input
                      value={note}
                      disabled={busy}
                      required={requiredReview.note}
                      maxLength={500}
                      onChange={(e) => setNote(e.target.value)}
                    />
                  </label>
                </div>
              )}
              {card.can_merge && (
                <Choices
                  legend="Allow local merge"
                  value={merge}
                  set={setMerge}
                  disabled={busy}
                  options={[
                    ["allow", "Allow"],
                    ["deny", "Do not allow"],
                    ["defer", "Decide later"],
                  ]}
                />
              )}
              <p className="delivery-meta">
                The worker can take independent work during review. Merge permission applies only to this version.
                No merge, push or release will run.
              </p>
              {invalid && <p role="alert">A returned delivery needs changes before merging.</p>}
              <button
                className="primary"
                disabled={
                  busy ||
                  staleVote ||
                  invalid ||
                  (!selectedReview && !selectedMerge) ||
                  (selectedReview === "accept" && !!peersPending(card)) ||
                  incompleteReview
                }
              >
                {busy ? "Saving…" : "Submit selected decisions"}
              </button>
            </form>
          )}
        </>
      )}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}
