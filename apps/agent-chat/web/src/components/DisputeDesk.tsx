import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { Gavel, Plus, Scale, Trash2, X } from "lucide-react";
import { APIError } from "../api/client";
import {
  betterLabels,
  buildAddCheck,
  buildDisputeOpen,
  defaultDispute,
  describeRun,
  disputeView,
  emptyCheck,
  emptyOpenFields,
  emptyProposal,
  ownerAction,
  ownerActions,
  spikeTasks,
  stateLabels,
  undecided,
  verdictOptions,
  type CheckFields,
  type ClaimView,
  type Dispute,
  type FilingView,
  type OpenFields,
  type OwnerOp,
  type ProposalFields,
  type ProposalJob,
  type SpikeTask,
} from "../disputes";
import "../styles/disputes.css";

type Team = { id: string; name: string; lead: string; staff: string[] };
type Draft = { op: "open" } | { op: OwnerOp | "addCheck"; dispute: string; version: number };
type Receipt = { id?: string; seq: number; reused: boolean };
const titles: Record<Draft["op"], string> = {
  open: "Open dispute",
  escalate: "Escalate to verdict",
  cancel: "Cancel dispute",
  reopen: "Reopen dispute",
  verdict: "Give verdict",
  addCheck: "Add check",
};
// Same cap as the policy's check catalog.
const maxChecks = 16;
const ruleFields: [keyof OpenFields["rules"], string, number][] = [
  ["max_rounds", "Max rounds", 3],
  ["no_shrink_rounds", "Stop after rounds without progress", 2],
  ["max_claims", "Claims per submission", 4],
  ["max_rebuttals", "Rebuttals per round", 3],
];

/** The fields of one check, shared by the open form and the add-check dialog. */
function CheckInputs({
  value,
  prefix,
  set,
  fieldError,
  autoFocus,
}: {
  value: CheckFields;
  /** Prefix of this check's error keys, such as "checks.0.". */
  prefix: string;
  set: (patch: Partial<CheckFields>) => void;
  fieldError: (key: string) => ReactNode;
  autoFocus?: boolean;
}) {
  return (
    <>
      <div className="dispute-pair">
        <label>
          Name
          <input
            className="input mono"
            autoFocus={autoFocus}
            maxLength={40}
            placeholder="build"
            value={value.id}
            onChange={(e) => set({ id: e.target.value })}
          />
          {fieldError(`${prefix}id`)}
        </label>
        <label>
          Timeout (s, optional)
          <input
            className="input"
            inputMode="numeric"
            placeholder="300"
            value={value.timeout}
            onChange={(e) => set({ timeout: e.target.value })}
          />
          {fieldError(`${prefix}timeout`)}
        </label>
      </div>
      <label>
        Command, one argument per line
        <textarea
          className="input mono"
          rows={3}
          placeholder={"npm\nrun\nbuild"}
          value={value.argv}
          onChange={(e) => set({ argv: e.target.value })}
        />
        {fieldError(`${prefix}argv`)}
      </label>
      <label>
        Description
        <input
          className="input"
          maxLength={300}
          value={value.description}
          onChange={(e) => set({ description: e.target.value })}
        />
        {fieldError(`${prefix}description`)}
      </label>
      <div className="dispute-pair">
        <label>
          Metric (optional)
          <input
            className="input mono"
            maxLength={64}
            value={value.metric}
            onChange={(e) => set({ metric: e.target.value })}
          />
          {fieldError(`${prefix}metric`)}
        </label>
        <label>
          Ranking
          <select
            className="input"
            value={value.better}
            onChange={(e) => set({ better: e.target.value as CheckFields["better"] })}
          >
            <option value="">Not ranked</option>
            <option value="higher">{betterLabels.higher}</option>
            <option value="lower">{betterLabels.lower}</option>
          </select>
          {fieldError(`${prefix}better`)}
        </label>
      </div>
    </>
  );
}

function Filing({ item, label }: { item: FilingView; label: string }) {
  return (
    <li className="dispute-filing">
      <span className="mono company-id">{item.id}</span>
      <span className={"dispute-badge " + item.status}>{item.status}</span>
      <span>
        {label}
        {item.by ? ` by ${item.by}` : ""} · {item.text}
      </span>
      <small>
        {item.check} · expects {item.expect}
        {item.checkDescription ? ` · ${item.checkDescription}` : ""}
        {item.run ? ` · ${describeRun(item.run)}` : ""}
      </small>
    </li>
  );
}

function ClaimRow({ claim }: { claim: ClaimView }) {
  return (
    <li className="dispute-claim">
      <div className="company-row">
        <span className="mono company-id">{claim.id}</span>
        <span className={"dispute-badge " + claim.status}>{claim.status}</span>
        <small>
          Round {claim.round}
          {claim.revises ? ` · revises ${claim.revises}` : ""}
        </small>
      </div>
      <p>{claim.text}</p>
      <small>
        {claim.check} · expects {claim.expect}
        {claim.run ? ` · ${describeRun(claim.run)}` : " · not run"}
      </small>
      {(claim.rebuttals.length > 0 || claim.defenses.length > 0) && (
        <ul className="dispute-filings">
          {claim.rebuttals.map((b) => (
            <Filing key={b.id} item={b} label="Rebuttal" />
          ))}
          {claim.defenses.map((f) => (
            <Filing key={f.id} item={f} label="Defense" />
          ))}
        </ul>
      )}
    </li>
  );
}

export function DisputeDesk({
  disputes,
  jobs,
  teams,
  name,
  up,
  unavailableReason,
  owner,
  room,
  send,
  createSpike,
}: {
  disputes: Dispute[];
  jobs: ProposalJob[];
  teams: Team[];
  name: (id: string) => string;
  up: (id: string) => boolean;
  unavailableReason: (id: string) => string;
  /** The owner on a writable board; everyone else gets a read-only desk. */
  owner: boolean;
  room: string;
  send: (action: Record<string, unknown>) => Promise<Receipt | undefined>;
  /** Opens the board's task form prefilled for one spike; the owner picks the department. */
  createSpike: (draft: NonNullable<SpikeTask["draft"]>) => void;
}) {
  const [selected, setSelected] = useState<string>();
  const [draft, setDraft] = useState<Draft | null>(null);
  const [fields, setFields] = useState<OpenFields>(emptyOpenFields);
  const [added, setAdded] = useState<CheckFields>(emptyCheck);
  const [choice, setChoice] = useState("");
  const [rationale, setRationale] = useState("");
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [error, setError] = useState("");
  const [conflict, setConflict] = useState(false);
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  const pending = useRef<{ body: string; id: string } | undefined>(undefined);
  useEffect(() => {
    if (draft && !dialog.current?.open) dialog.current?.showModal();
    if (!draft) dialog.current?.close();
  }, [draft]);
  const current =
    disputes.find((d) => d.id === selected) ??
    disputes.find((d) => d.id === defaultDispute(disputes));
  const view = current && disputeView(current, jobs);
  const spikes = current ? spikeTasks(current, jobs) : [];
  const target = draft && draft.op !== "open" ? disputes.find((d) => d.id === draft.dispute) : undefined;
  const allowed = !draft || draft.op === "open" || (!!target && ownerActions(target)[draft.op]);
  // The owner decided on what they saw; a newer dispute version must be reviewed first.
  const changed =
    !!draft && draft.op !== "open" && (conflict || !target || target.version !== draft.version);
  const begin = (next: Draft) => {
    setDraft(next);
    setErrors({});
    setError("");
    setConflict(false);
    setNotice("");
    setChoice("");
    setRationale("");
    if (next.op === "open") {
      setFields(emptyOpenFields());
      pending.current = undefined;
    }
    if (next.op === "addCheck") setAdded(emptyCheck());
  };
  const exit = () => {
    if (!busy) setDraft(null);
  };
  const review = () => {
    if (!draft || draft.op === "open" || !target) return;
    setDraft({ ...draft, version: target.version });
    // The owner reviews the new version from scratch: a proposal may no longer be eligible.
    setChoice("");
    setConflict(false);
    setError("");
  };
  const submit = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (!draft || busy || changed || !allowed) return;
    let action: Record<string, unknown>;
    if (draft.op === "open") {
      const built = buildDisputeOpen(fields);
      if (!built.ok) return setErrors(built.errors);
      // Retry the same request under the same ID so a lost response cannot open it twice.
      const body = JSON.stringify(built.payload);
      if (pending.current?.body !== body) pending.current = { body, id: crypto.randomUUID() };
      action = { ...built.payload, request_id: pending.current.id };
    } else if (draft.op === "addCheck") {
      if (!target) return;
      const built = buildAddCheck(target, draft.version, added);
      if (!built.ok) return setErrors(built.errors);
      action = { ...built.payload };
    } else {
      const built = ownerAction({ id: draft.dispute }, draft.op, draft.version, { choice, rationale });
      if (!built.ok) return setErrors(built.errors);
      action = built.payload;
    }
    setErrors({});
    setError("");
    setBusy(true);
    try {
      const receipt = await send(action);
      if (draft.op === "open" && receipt?.id) setSelected(receipt.id);
      if (receipt?.reused) setNotice(`Already opened · ${receipt.id ?? "Dispute"} · See #${receipt.seq}`);
      pending.current = undefined;
      setDraft(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to save. Refresh and try again.");
      if (err instanceof APIError && err.status === 409) setConflict(true);
    } finally {
      setBusy(false);
    }
  };
  const fieldError = (key: string) =>
    errors[key] ? <small className="dispute-field-error">{errors[key]}</small> : null;
  const setCheck = (i: number, patch: Partial<CheckFields>) =>
    setFields((f) => ({ ...f, checks: f.checks.map((c, n) => (n === i ? { ...c, ...patch } : c)) }));
  const setProposal = (i: number, patch: Partial<ProposalFields>) =>
    setFields((f) => ({
      ...f,
      proposals: f.proposals.map((p, n) => (n === i ? { ...p, ...patch } : p)),
    }));
  const open = disputes.filter(undecided).length;

  return (
    <section className="dispute-desk" aria-label="Disputes">
      <header className="company-row dispute-head">
        <Scale size={15} />
        <strong>Disputes</strong>
        <small>{disputes.length ? `${open} open · ${disputes.length} total` : "None"}</small>
        {owner && (
          <button
            className="btn"
            disabled={teams.length < 2 || open >= 8}
            title={
              teams.length < 2
                ? "Needs two departments"
                : open >= 8
                  ? "Decide or cancel an open dispute first"
                  : undefined
            }
            onClick={() => begin({ op: "open" })}
          >
            <Plus size={14} />
            Open dispute
          </button>
        )}
      </header>
      {notice && (
        <p className="company-note" role="status">
          {notice}
        </p>
      )}
      {!disputes.length && (
        <p className="company-note">
          {teams.length < 2
            ? "A dispute needs two departments, one per competing proposal."
            : "Open a dispute when teams disagree on how to reach one objective."}
        </p>
      )}
      {disputes.length > 1 && (
        <div className="dispute-list">
          {disputes.map((d) => (
            <button
              key={d.id}
              className="dispute-pick"
              aria-pressed={d.id === view?.id}
              onClick={() => setSelected(d.id)}
            >
              <span className="mono">{d.id}</span>
              <span>{d.title}</span>
              <span className={"dispute-state " + d.state}>{stateLabels[d.state]}</span>
            </button>
          ))}
        </div>
      )}
      {view && (
        <article className="dispute-detail" aria-label={`Dispute ${view.id}`}>
          <div className="company-row">
            <span className="mono company-id">{view.id}</span>
            <strong>{view.title}</strong>
            <span className={"dispute-state " + view.state}>{view.status}</span>
            <small className="mono">v{view.version}</small>
          </div>
          <p className="company-note">{view.objective}</p>
          <p className="company-note mono">
            Base {view.base.repository} @ {view.base.commit.slice(0, 12)}
          </p>
          <p className="company-note">
            Up to {view.rules.max_rounds} rounds · stops after {view.rules.no_shrink_rounds} without
            progress · {view.rules.max_claims} claims and {view.rules.max_rebuttals} rebuttals per
            round
          </p>
          {owner && (
            <div className="company-row company-actions">
              {view.actions.verdict && (
                <button
                  className="btn btn-primary"
                  onClick={() => begin({ op: "verdict", dispute: view.id, version: view.version })}
                >
                  <Gavel size={14} />
                  Give verdict
                </button>
              )}
              {view.actions.escalate && (
                <button
                  className="btn"
                  onClick={() => begin({ op: "escalate", dispute: view.id, version: view.version })}
                >
                  Escalate
                </button>
              )}
              {view.actions.addCheck && (
                <button
                  className="btn"
                  disabled={view.checks.length >= maxChecks}
                  title={
                    view.checks.length >= maxChecks
                      ? `A dispute holds at most ${maxChecks} checks`
                      : undefined
                  }
                  onClick={() => begin({ op: "addCheck", dispute: view.id, version: view.version })}
                >
                  <Plus size={14} />
                  Add check
                </button>
              )}
              {view.actions.reopen && (
                <button
                  className="btn"
                  onClick={() => begin({ op: "reopen", dispute: view.id, version: view.version })}
                >
                  Reopen
                </button>
              )}
              {view.actions.cancel && (
                <button
                  className="btn btn-ghost"
                  onClick={() => begin({ op: "cancel", dispute: view.id, version: view.version })}
                >
                  Cancel dispute
                </button>
              )}
            </div>
          )}
          {view.verdict && (
            <section className="dispute-block dispute-verdict">
              <h4>Verdict · {view.verdict.label}</h4>
              <p>{view.verdict.rationale}</p>
              <small>
                By {name(view.verdict.by)} in revision {view.verdict.revision}
              </small>
              {view.verdict.dissent.length > 0 && (
                <>
                  <h5>Dissent</h5>
                  <ul>
                    {view.verdict.dissent.map((entry) =>
                      entry.claims.map((c) => (
                        <li key={entry.job + c.id}>
                          <span className="mono company-id">
                            {entry.job} {c.id}
                          </span>{" "}
                          <span className={"dispute-badge " + c.status}>{c.status}</span> {c.text}{" "}
                          <small>· {c.check}</small>
                        </li>
                      )),
                    )}
                  </ul>
                </>
              )}
              {view.verdict.spikes.length > 0 && (
                <>
                  <h5>Spikes</h5>
                  <ul className="dispute-spikes">
                    {spikes.map((s) => (
                      <li key={s.claim}>
                        <span>{s.question}</span>
                        {s.task ? (
                          <small className="mono">
                            {s.task.id} · {s.task.state}
                          </small>
                        ) : (
                          s.draft &&
                          owner && (
                            <button className="btn" onClick={() => s.draft && createSpike(s.draft)}>
                              <Plus size={14} />
                              {s.draft.previous ? `Replace ${s.draft.previous}` : "Create task"}
                            </button>
                          )
                        )}
                      </li>
                    ))}
                  </ul>
                </>
              )}
            </section>
          )}
          {view.earlierVerdicts > 0 && (
            <p className="company-note">Earlier deferred verdicts: {view.earlierVerdicts}</p>
          )}
          {view.package && (
            <section className="dispute-block">
              <h4>Decision package · round {view.package.round}</h4>
              <p>
                <strong>Recommendation · {view.package.recommendation}</strong>
                <br />
                <small>{view.package.reason}</small>
              </p>
              <small>Stop reason · {view.package.stop}</small>
              <ul className="dispute-scores">
                {view.package.scores.map((s) => (
                  <li key={s.job}>
                    <span className="mono">{s.job}</span> {s.title}
                    {s.withdrawn ? " · withdrawn" : ""} · score {s.score} · {s.counts.supported}{" "}
                    supported · {s.counts.refuted} refuted · {s.counts.contested} contested
                    {view.package?.metrics.length
                      ? ` · ${s.metricWins} metric win${s.metricWins === 1 ? "" : "s"}`
                      : ""}
                    {s.commit ? <span className="mono"> · {s.commit.slice(0, 12)}</span> : ""}
                  </li>
                ))}
              </ul>
              {view.package.metrics.length > 0 && (
                <>
                  <h5>Metrics</h5>
                  <table className="dispute-metrics">
                    <thead>
                      <tr>
                        <th scope="col">Check</th>
                        <th scope="col">Metric</th>
                        <th scope="col">Ranking</th>
                        {view.package.columns.map((job) => (
                          <th key={job} scope="col" className="mono">
                            {job}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {view.package.metrics.map((m) => (
                        <tr key={m.check}>
                          <th scope="row" className="mono">
                            {m.check}
                          </th>
                          <td className="mono" data-label="Metric">
                            {m.metric}
                          </td>
                          <td data-label="Ranking">{m.direction}</td>
                          {m.values.map((v) => (
                            <td key={v.job} data-label={v.job} data-leader={v.leader || undefined}>
                              {v.value === undefined ? (
                                <small>Not measured</small>
                              ) : (
                                <>
                                  <span className="mono">{v.value}</span>
                                  {v.leader && <span className="dispute-badge leader">Leader</span>}
                                  <small className="mono">{v.run}</small>
                                </>
                              )}
                            </td>
                          ))}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </>
              )}
            </section>
          )}
          {undecided(view) && view.openPoints.length > 0 && (
            <section className="dispute-block">
              <h4>Open points · {view.openPoints.length}</h4>
              <ul className="dispute-claims">
                {view.openPoints.map((c) => (
                  <li key={c.id} className="dispute-claim">
                    <span className="mono company-id">
                      {c.id} · {c.proposal} · round {c.round}
                    </span>
                    <p>{c.text}</p>
                    <small>
                      Holds on {c.check} ({c.checkDescription})
                    </small>
                    <ul className="dispute-filings">
                      {c.rebuttals.map((b) => (
                        <Filing key={b.id} item={b} label="Rebuttal" />
                      ))}
                      {c.defenses.map((f) => (
                        <Filing key={f.id} item={f} label="Defense" />
                      ))}
                    </ul>
                  </li>
                ))}
              </ul>
            </section>
          )}
          {view.history.length > 0 && (
            <p className="company-note">
              {view.history
                .map(
                  (h) =>
                    `Round ${h.round} · ${h.openPoints} open point${h.openPoints === 1 ? "" : "s"}${h.stop ? ` · ${h.stop}` : ""}`,
                )
                .join(" / ")}
            </p>
          )}
          <div className="dispute-proposals">
            {view.proposals.map((p) => (
              <section key={p.job} className="dispute-proposal" data-withdrawn={p.withdrawn}>
                <div className="company-row">
                  <span className="mono company-id">{p.job}</span>
                  <strong>{p.title || p.job}</strong>
                  {view.verdict?.proposal === p.job && (
                    <span className="dispute-state adopted">Adopted</span>
                  )}
                  {p.withdrawn && <span className="dispute-state cancelled">Withdrawn</span>}
                  {p.owes && <span className="dispute-state arguing">Owes a filing</span>}
                </div>
                <small>
                  {teams.find((t) => t.id === p.department)?.name ?? p.department}
                  {p.worker ? ` · ${name(p.worker)}` : " · Unassigned"} · score {p.score}
                </small>
                <small className="mono">
                  {p.commit ? `Commit ${p.commit.slice(0, 12)}` : "No commit yet"}
                </small>
                {p.claims.length ? (
                  <ul className="dispute-claims">
                    {p.claims.map((c) => (
                      <ClaimRow key={c.id} claim={c} />
                    ))}
                  </ul>
                ) : (
                  <p className="company-note">No claims yet.</p>
                )}
              </section>
            ))}
          </div>
          <details className="company-note">
            <summary>Checks · {view.checks.length}</summary>
            <ul className="dispute-checks">
              {view.checks.map((c) => (
                <li key={c.id}>
                  <strong className="mono">{c.id}</strong> {c.description}
                  <br />
                  <code>{c.argv.join(" ")}</code>
                  <small>
                    {" "}
                    · {c.timeout} s{c.metric ? ` · metric ${c.metric}` : ""}
                    {c.better ? ` · ${c.better.toLowerCase()}` : ""}
                  </small>
                </li>
              ))}
            </ul>
          </details>
        </article>
      )}
      <dialog
        className="company-form dispute-form"
        ref={dialog}
        onCancel={(e) => {
          e.preventDefault();
          exit();
        }}
        aria-labelledby="dispute-form-heading"
      >
        {draft && (
          <form onSubmit={submit} noValidate>
            <header className="company-row">
              <strong id="dispute-form-heading">{titles[draft.op]}</strong>
              <button type="button" disabled={busy} aria-label="Close" className="icon-btn" onClick={exit}>
                <X size={16} />
              </button>
            </header>
            <small>
              #{room}
              {draft.op !== "open" ? ` / ${draft.dispute} v${draft.version}` : ""}
            </small>
            {draft.op !== "open" && (changed || !allowed) && (
              <div className="company-notice" role="status">
                {!target || !allowed
                  ? "This dispute changed and this action no longer applies."
                  : `Changed to v${target.version}. Review the dispute again.`}
              </div>
            )}
            {draft.op === "escalate" && (
              <p>Stop the argument now and ask for a verdict on the current evidence?</p>
            )}
            {draft.op === "cancel" && <p>Cancel {draft.dispute} and stop every proposal task?</p>}
            {draft.op === "reopen" && (
              <p>Reopen {draft.dispute} in a new round? Teams submit again before a new decision.</p>
            )}
            {draft.op === "addCheck" && (
              <>
                <p className="company-note">
                  Teams can cite the new check in their next filings. It runs under your account.
                </p>
                <CheckInputs
                  value={added}
                  prefix=""
                  set={(patch) => setAdded((c) => ({ ...c, ...patch }))}
                  fieldError={fieldError}
                  autoFocus
                />
                {fieldError("checks")}
              </>
            )}
            {draft.op === "verdict" && target && (
              <>
                <fieldset className="dispute-choices">
                  <legend>Outcome</legend>
                  {verdictOptions(target, jobs).map((o) => (
                    <label key={o.value}>
                      <input
                        type="radio"
                        name="choice"
                        value={o.value}
                        checked={choice === o.value}
                        onChange={() => setChoice(o.value)}
                      />
                      {o.label}
                      {o.recommended ? " · Recommended" : ""}
                    </label>
                  ))}
                  {fieldError("choice")}
                </fieldset>
                <label>
                  Rationale
                  <textarea
                    className="input"
                    rows={4}
                    maxLength={2000}
                    value={rationale}
                    onChange={(e) => setRationale(e.target.value)}
                  />
                  {fieldError("rationale")}
                </label>
              </>
            )}
            {draft.op === "open" && (
              <>
                <p className="company-note">
                  Each proposal gets its own department and worktree from the base commit. Checks run
                  under your account.
                </p>
                <label>
                  Title
                  <input
                    className="input"
                    autoFocus
                    maxLength={120}
                    value={fields.title}
                    onChange={(e) => setFields({ ...fields, title: e.target.value })}
                  />
                  {fieldError("title")}
                </label>
                <label>
                  Objective
                  <textarea
                    className="input"
                    rows={2}
                    maxLength={500}
                    value={fields.objective}
                    onChange={(e) => setFields({ ...fields, objective: e.target.value })}
                  />
                  {fieldError("objective")}
                </label>
                <label>
                  Acceptance
                  <input
                    className="input"
                    maxLength={500}
                    value={fields.acceptance}
                    onChange={(e) => setFields({ ...fields, acceptance: e.target.value })}
                  />
                  {fieldError("acceptance")}
                </label>
                <div className="dispute-pair">
                  <label>
                    Base repository
                    <input
                      className="input"
                      maxLength={200}
                      placeholder="Remote URL or name"
                      value={fields.repository}
                      onChange={(e) => setFields({ ...fields, repository: e.target.value })}
                    />
                    {fieldError("repository")}
                  </label>
                  <label>
                    Base commit
                    <input
                      className="input mono"
                      maxLength={64}
                      value={fields.commit}
                      onChange={(e) => setFields({ ...fields, commit: e.target.value })}
                    />
                    {fieldError("commit")}
                  </label>
                </div>
                {fields.checks.map((c, i) => (
                  <fieldset key={i} className="dispute-fieldset">
                    <legend>Check {i + 1}</legend>
                    {fields.checks.length > 1 && (
                      <button
                        type="button"
                        className="icon-btn"
                        aria-label={`Remove check ${i + 1}`}
                        onClick={() =>
                          setFields({ ...fields, checks: fields.checks.filter((_, n) => n !== i) })
                        }
                      >
                        <Trash2 size={14} />
                      </button>
                    )}
                    <CheckInputs
                      value={c}
                      prefix={`checks.${i}.`}
                      set={(patch) => setCheck(i, patch)}
                      fieldError={fieldError}
                    />
                  </fieldset>
                ))}
                {fieldError("checks")}
                {fields.checks.length < maxChecks && (
                  <button
                    type="button"
                    className="btn"
                    onClick={() => setFields({ ...fields, checks: [...fields.checks, emptyCheck()] })}
                  >
                    <Plus size={14} />
                    Check
                  </button>
                )}
                {fields.proposals.map((p, i) => {
                  const team = teams.find((t) => t.id === p.department);
                  return (
                    <fieldset key={i} className="dispute-fieldset">
                      <legend>Proposal {i + 1}</legend>
                      {fields.proposals.length > 2 && (
                        <button
                          type="button"
                          className="icon-btn"
                          aria-label={`Remove proposal ${i + 1}`}
                          onClick={() =>
                            setFields({
                              ...fields,
                              proposals: fields.proposals.filter((_, n) => n !== i),
                            })
                          }
                        >
                          <Trash2 size={14} />
                        </button>
                      )}
                      <label>
                        Approach
                        <input
                          className="input"
                          maxLength={120}
                          value={p.title}
                          onChange={(e) => setProposal(i, { title: e.target.value })}
                        />
                        {fieldError(`proposals.${i}.title`)}
                      </label>
                      <div className="dispute-pair">
                        <label>
                          Department
                          <select
                            className="input"
                            value={p.department}
                            onChange={(e) => setProposal(i, { department: e.target.value, worker: "" })}
                          >
                            <option value="">Choose a department</option>
                            {teams.map((t) => (
                              <option key={t.id} value={t.id}>
                                {t.name} · {name(t.lead)}
                              </option>
                            ))}
                          </select>
                          {fieldError(`proposals.${i}.department`)}
                        </label>
                        <label>
                          Employee
                          <select
                            className="input"
                            value={p.worker}
                            disabled={!team}
                            onChange={(e) => setProposal(i, { worker: e.target.value })}
                          >
                            <option value="">Let the lead assign</option>
                            {team &&
                              [team.lead, ...team.staff].map((id) => (
                                <option key={id} value={id} disabled={!up(id)}>
                                  {name(id)}
                                  {id === team.lead ? " · Lead" : ""}
                                  {up(id) ? "" : " · " + unavailableReason(id)}
                                </option>
                              ))}
                          </select>
                        </label>
                      </div>
                    </fieldset>
                  );
                })}
                {fieldError("proposals")}
                {fields.proposals.length < Math.min(6, teams.length) && (
                  <button
                    type="button"
                    className="btn"
                    onClick={() =>
                      setFields({ ...fields, proposals: [...fields.proposals, emptyProposal()] })
                    }
                  >
                    <Plus size={14} />
                    Proposal
                  </button>
                )}
                <fieldset className="dispute-fieldset">
                  <legend>Rules (blank for defaults)</legend>
                  <div className="dispute-pair">
                    {ruleFields.map(([key, label, fallback]) => (
                      <label key={key}>
                        {label}
                        <input
                          className="input"
                          inputMode="numeric"
                          placeholder={String(fallback)}
                          value={fields.rules[key]}
                          onChange={(e) =>
                            setFields({ ...fields, rules: { ...fields.rules, [key]: e.target.value } })
                          }
                        />
                        {fieldError(`rules.${key}`)}
                      </label>
                    ))}
                  </div>
                </fieldset>
                <label>
                  Writable paths
                  <textarea
                    className="input"
                    rows={2}
                    placeholder="One relative path per line. Blank for read only."
                    value={fields.writes}
                    onChange={(e) => setFields({ ...fields, writes: e.target.value })}
                  />
                </label>
              </>
            )}
            {error && (
              <div role="alert" className="company-error">
                {error}
              </div>
            )}
            <footer className="company-row">
              <button type="button" className="btn" disabled={busy} onClick={exit}>
                Back
              </button>
              {changed && allowed ? (
                <button type="button" className="btn btn-primary" onClick={review}>
                  Review again
                </button>
              ) : (
                <button
                  type="submit"
                  className={draft.op === "cancel" ? "btn btn-danger" : "btn btn-primary"}
                  disabled={busy || !allowed}
                >
                  {busy ? "Saving…" : titles[draft.op]}
                </button>
              )}
            </footer>
          </form>
        )}
      </dialog>
    </section>
  );
}
