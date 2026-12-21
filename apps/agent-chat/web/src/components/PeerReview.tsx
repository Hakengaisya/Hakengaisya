import { useId, useState } from "react";
import { Check, CircleCheck, CircleUserRound, ClipboardCheck, LockKeyhole, Users } from "lucide-react";
import { getClientVisual, type Member } from "../types/domain";
import "../styles/peer-review.css";

export type ReviewPolicy = {
  mode: "human_only" | "cross_review";
  required_count: number;
  pass_ratio: number;
  reviewers?: string[];
  require_owner_note?: boolean;
  require_owner_evidence?: boolean;
};
type Vote = {
  member: string;
  revision: number;
  decision: "approve" | "changes";
  evidence: string;
  note: string;
};
type CheckResult = {
  version: number;
  result: string;
  criterion: string;
  evidence?: string;
  decision: "accepted" | "returned";
};
type ReviewRecord = CheckResult & {
  goal_version: number;
  revision: number;
  reviewer: string;
  worker: string;
  submitted_evidence: string;
  note?: string;
  votes?: Vote[];
  excluded_votes?: Vote[];
  peer_signoff?: boolean;
};
export type ReviewData = {
  review_history?: ReviewRecord[];
  correction?: CheckResult;
  review_policy?: ReviewPolicy;
  review_votes?: Vote[];
  excluded_votes?: Vote[];
  review_revision?: number;
  review_outcome?: "pending" | "passed" | "failed";
  signed_by?: string;
};
export function ReviewHistory({ item, name }: {
  item: ReviewData;
  name: (id: string) => string;
}) {
  const previous = item.review_history ?? [];
  const last = previous.at(-1) ?? item.correction;
  if (!last) return null;
  return (
    <div className="decision-history">
      {last.decision === "returned" && (
        <div className="returned-check">
          <strong>Recheck from v{last.version} · {last.criterion}</strong>
          <p>{last.evidence}</p>
          <small>Previous delivery · {last.result}</small>
        </div>
      )}
      {!!previous.length && (
        <details>
          <summary>Review history · {previous.length}</summary>
          {[...previous].reverse().map(record => (
            <article key={record.revision}>
              <strong>v{record.version} · {record.decision === "accepted" ? "Accepted" : "Returned"} by {record.peer_signoff && (record.votes?.length ?? 0) > 1 ? "independent peers" : name(record.reviewer)}</strong>
              <small>Goal v{record.goal_version} · Board revision {record.revision}</small>
              <p>Check · {record.criterion}</p>
              <p>Submitted by {name(record.worker)} · {record.result}</p>
              <p>Submission evidence · {record.submitted_evidence}</p>
              {record.note && <p>Decision · {record.note}</p>}
              {record.evidence && <p>Reviewer evidence · {record.evidence}</p>}
              {record.excluded_votes?.map(v => (
                <small key={v.revision}>Excluded after a reviewer change · {name(v.member)} · {v.decision === "approve" ? "Approved" : "Requested changes"} · {v.note} · {v.evidence}</small>
              ))}
              {record.votes?.map(v => (
                <small key={v.revision}>{name(v.member)} · {v.decision === "approve" ? "Approved" : "Requested changes"} · {v.note} · {v.evidence}</small>
              ))}
            </article>
          ))}
        </details>
      )}
    </div>
  );
}
export function FailedCheck({ acceptance, rules }: { acceptance: string; rules: string[] }) {
  const [choice, choose] = useState("");
  const description = useId();
  const index = choice === "" ? -1 : Number(choice);
  return <div className="failed-check">
    <label>
      Failed check
      <select name="failed_constraint" className="input" value={choice} aria-describedby={description}
        onChange={event => choose(event.target.value)}>
        <option value="">Acceptance · {acceptance}</option>
        {rules.map((rule, i) => <option value={i} key={i}>Constraint {i+1} · {rule}</option>)}
      </select>
    </label>
    <div className="failed-preview" id={description} aria-live="polite" aria-atomic="true">
      <strong>{index === -1 ? "Acceptance" : "Constraint " + (index + 1)}</strong>
      <p>{index === -1 ? acceptance : rules[index]}</p>
    </div>
  </div>;
}

export function reviewRequirements(owner: boolean, decision: string | undefined, policy?: ReviewPolicy) {
  const accept = owner && decision === "accept";
  return {
    note: !accept || !!policy?.require_owner_note,
    evidence: !accept || !!policy?.require_owner_evidence,
  };
}
export function readPolicy(form: FormData): ReviewPolicy {
  const flags = {
    ...(form.has("requireOwnerNote") ? { require_owner_note: true } : {}),
    ...(form.has("requireOwnerEvidence") ? { require_owner_evidence: true } : {}),
  };
  if (form.get("reviewMode") === "human_only")
    return { mode: "human_only", required_count: 1, pass_ratio: 100, ...flags };
  const selected = form.getAll("reviewMembers").map(String);
  return {
    mode: "cross_review",
    ...flags,
    required_count: Number(form.get("requiredPeers")),
    pass_ratio: Number(form.get("passPercent")),
    ...(selected.length ? { reviewers: selected } : {}),
  };
}

export function PolicyForm({
  original,
  employees,
  name,
}: {
  original?: ReviewPolicy;
  employees: Member[];
  name?: (id: string) => string;
}) {
  const [mode, setMode] = useState(original?.mode ?? "cross_review");
  const [count, setCount] = useState(original?.required_count ?? 1);
  const [percent, setPercent] = useState(original?.pass_ratio ?? 100);
  const [selected, setSelected] = useState(original?.reviewers ?? []);
  return (
    <fieldset className="policy-form">
      <legend>Review policy</legend>
      <div className="policy-mode">
        <button type="button" aria-pressed={mode === "cross_review"} onClick={() => setMode("cross_review")}>
          <Users size={15} /> Peer review
        </button>
        <button type="button" aria-pressed={mode === "human_only"} onClick={() => setMode("human_only")}>
          <LockKeyhole size={14} /> Human only
        </button>
      </div>
      <input type="hidden" name="reviewMode" value={mode} />
      {mode === "human_only" ? (
        <small>Only the workspace owner can sign off. No agent votes.</small>
      ) : (
        <>
          <div className="policy-numbers">
            <label>
              Reviewers required
              <input
                type="number"
                name="requiredPeers"
                className="input"
                min={1}
                max={100}
                required
                value={count || ""}
                onChange={(e) => setCount(Number(e.target.value))}
              />
            </label>
            <label>
              Approval rate (%)
              <input
                type="number"
                name="passPercent"
                className="input"
                min={1}
                max={100}
                required
                value={percent || ""}
                onChange={(e) => setPercent(Number(e.target.value))}
              />
            </label>
          </div>
          {selected.map((id) => (
            <input type="hidden" name="reviewMembers" value={id} key={id} />
          ))}
          <details>
            <summary>
              {selected.length ? selected.length + " selected" : "Choose reviewers"} <span>Optional</span>
            </summary>
            <div className="review-choices">
              {employees.map((m) => (
                <label key={m.member_id}>
                  <input
                    type="checkbox"
                    value={m.member_id}
                    checked={selected.includes(m.member_id)}
                    onChange={(e) =>
                      setSelected(
                        e.target.checked
                          ? [...selected, m.member_id]
                          : selected.filter((id) => id !== m.member_id),
                      )
                    }
                  />
                  {m.display_name}
                </label>
              ))}
              {selected
                .filter((id) => !employees.some((m) => m.member_id === id))
                .map((id) => (
                  <label key={id}>
                    <input
                      type="checkbox"
                      checked
                      onChange={() => setSelected(selected.filter((member) => member !== id))}
                    />
                    {name?.(id) || "Reviewer"} · Unavailable
                  </label>
                ))}
              {!employees.length && !selected.length && <small>No available peers yet.</small>}
            </div>
          </details>
          {selected.length > 0 && selected.length < count && (
            <small role="alert">Choose at least {count} people or clear your selection.</small>
          )}
          <small>
            {count === 1 && !selected.length
              ? "An independent lead signs a director's work. Other deliveries go to the direct supervisor."
              : "All " +
                count +
                " must vote. At least " +
                Math.ceil((count * percent) / 100) +
                " must approve. The ballot decides a director's delivery. Other work also needs supervisor sign-off."}{" "}
            Authors cannot review their own work.
          </small>
        </>
      )}
      <div className="accept-requirements">
        <strong>When the owner accepts</strong>
        <label>
          <input
            type="checkbox"
            name="requireOwnerNote"
            defaultChecked={original?.require_owner_note ?? false}
          />{" "}
          Require a review note
        </label>
        <label>
          <input
            type="checkbox"
            name="requireOwnerEvidence"
            defaultChecked={original?.require_owner_evidence ?? false}
          />{" "}
          Require separate evidence
        </label>
        <small>Returns and agent reviews always require a note and evidence.</small>
      </div>
    </fieldset>
  );
}

export function peersPending(item: ReviewData) {
  const p = item.review_policy;
  return (
    p?.mode === "cross_review" &&
    (p.required_count > 1 || !!p.reviewers || !!item.review_votes?.length) &&
    item.review_outcome !== "passed"
  );
}

export function ReviewMeter({ item, panel = false }: { item: ReviewData; panel?: boolean }) {
  const p = item.review_policy;
  if (!p) return null;
  if (p.mode === "human_only")
    return (
      <div className="peer-meter">
        <LockKeyhole size={14} />
        Human review only
      </div>
    );
  const votes = item.review_votes ?? [];
  if (!panel && !votes.length && p.required_count === 1 && !p.reviewers) return null;
  const yes = votes.filter((v) => v.decision === "approve").length;
  return (
    <div className="peer-meter" data-result={item.review_outcome}>
      <ClipboardCheck size={15} />
      <b>
        {votes.length}/{p.required_count} reviewed
      </b>
      <div
        className="peer-track"
        role="progressbar"
        aria-label="Reviewers"
        aria-valuenow={votes.length}
        aria-valuemin={0}
        aria-valuemax={p.required_count}
      >
        <i style={{ width: (100 * yes) / p.required_count + "%" }} />
        <i style={{ width: (100 * (votes.length - yes)) / p.required_count + "%" }} />
      </div>
      <span>
        {yes} approved · {p.pass_ratio}% required
      </span>
      {item.review_outcome === "passed" ? (
        <b>
          <CircleCheck size={13} /> Passed
        </b>
      ) : item.review_outcome === "failed" ? (
        <b>Changes needed</b>
      ) : null}
    </div>
  );
}

export function Reviewers({
  item,
  members,
  name,
  signer,
  panel = false,
  previous = false,
}: {
  panel?: boolean;
  previous?: boolean;
  item: ReviewData;
  members: Member[];
  name: (id: string) => string;
  signer: string;
}) {
  const votes = item.review_votes ?? [];
  const list = votes.map((v) => v.member);
  if (signer && !list.includes(signer)) list.push(signer);
  if (!list.length) return null;
  const avatars = (
    <div className="reviewers-row">
      <div className="reviewer-avatars">
        {list.slice(0, 6).map((id) => {
          const peer = members.find((m) => m.member_id === id);
          const human = id.startsWith("human_");
          const vote = votes.find((v) => v.member === id);
          const signed = item.signed_by === id;
          const label =
            name(id) +
            " · " +
            (vote
              ? vote.decision === "approve"
                ? "Approved"
                : "Changes requested"
              : signed
                ? "Reviewed"
                : "Assigned reviewer");
          const vis = getClientVisual(peer?.client_type ?? "", human);
          return (
            <span
              key={id}
              className="peer-avatar"
              data-vote={vote?.decision}
              title={label}
              aria-label={label}
              role="img"
              style={{ color: vis.color, backgroundColor: vis.bg }}
            >
              {human ? (
                <CircleUserRound size={18} />
              ) : vis.monogram === "AI" ? (
                name(id).slice(0, 2).toUpperCase()
              ) : (
                vis.monogram
              )}
              {vote?.decision === "approve" && <Check size={10} strokeWidth={3} />}
            </span>
          );
        })}
        {list.length > 6 && <span className="peer-avatar">+{list.length - 6}</span>}
      </div>
      <span>
        {previous ? "Previous round · " : ""}
        {votes.length
          ? "Review notes · " + votes.length
          : (item.signed_by ? "Reviewed by " : "Review by ") + name(signer)}
      </span>
    </div>
  );
  if (!votes.length) return avatars;
  return (
    <details className="peer-notes">
      <summary>{avatars}</summary>
      {votes.map((v) => (
        <div key={v.member}>
          <b>
            {name(v.member)} · {v.decision === "approve" ? "Approved" : "Changes requested"}
          </b>
          <p>{v.note}</p>
          <small>{v.evidence}</small>
        </div>
      ))}
      {panel && votes.length > 1 && item.signed_by ? (
        <small>Decided by {votes.length} independent reviewers</small>
      ) : signer && (
        <small>
          {item.signed_by ? "Signed by " : "Final review by "}
          {name(signer)}
        </small>
      )}
    </details>
  );
}
