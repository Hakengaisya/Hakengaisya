import { useState, type FormEvent } from "react";
import { ArrowUpRight, Network } from "lucide-react";
import type { RoadmapChange, RoadmapItem, RoadmapRoute, Room } from "../types/domain";
import { Dialog } from "./Workspace";
import { deliverySteps } from "../roadmapChecks";

export function RoadmapLinks({ item, visit, openMessage }: {
  openMessage: (room: string, seq: number) => void;
  item: RoadmapItem;
  visit: (slug: string, id: string) => void;
}) {
  const link = (ref: RoadmapRoute) => (
    <button key={ref.id} type="button" onClick={() => visit(ref.room, ref.id)}>
      <ArrowUpRight size={15} />
      <span>{ref.title}</span>
      <small>
        #{ref.room} · {ref.status.replace("_", " ")}
        {ref.round > 0 ? " · Round " + (ref.round + 1) : ""}
        {ref.source_changed ? " · Source changed" : ""}
      </small>
    </button>
  );
  return (
    <>
      {item.message_source && (
        <section className="roadmap-work">
          <button type="button" onClick={() => openMessage(item.message_source!.room, item.message_source!.seq)}>
            <ArrowUpRight size={15} />
            Source message #{item.message_source.seq} · {item.message_source.room}
            {item.message_changed && <small>Edited after capture</small>}
          </button>
        </section>
      )}
      {item.delivery_check && (
        <div className="route-check">
          <strong>Acceptance at handoff</strong>
          <p>{item.delivery_check}</p>
        </div>
      )}
      {(item.source || !!item.routes?.length) && (
        <section className="roadmap-work roadmap-links">
          {item.source && (
            <>
              <header><Network size={15} /><strong>Source request</strong></header>
              {link(item.source)}
            </>
          )}
          {!!item.routes?.length && (
            <>
              <header><Network size={15} /><strong>Delivery items</strong></header>
              {item.routes.map(link)}
            </>
          )}
        </section>
      )}
    </>
  );
}

export function RouteForm({ item, choices, busy, stale, apply, close }: {
  stale: boolean;
  item: RoadmapItem;
  choices: Room[];
  busy: boolean;
  apply: (changes: RoadmapChange[], onError: (message: string) => void) => Promise<boolean>;
  close: () => void;
}) {
  const [selection, setSelection] = useState<string[]>([]);
  const [error, setError] = useState("");
  const selected = choices.filter(r => selection.includes(r.slug));
  const [title, setTitle] = useState("");
  const [chosen, choose] = useState<number>();
  const steps = deliverySteps(item);
  const active = steps.find(step => step.line === chosen);
  const edited = !!title && title !== active?.title;
  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!selected.length || busy || stale) return;
    const data = new FormData(event.currentTarget);
    const text = (key: string) => String(data.get(key) ?? "").trim();
    const changes = selected.map((room): RoadmapChange => ({
      op: "route", id: item.id, expected_updated_at: item.updated_at, target_room: room.slug,
      title: text("title"), phase: text("phase"), details: text("details"), acceptance: text("acceptance"),
    }));
    setError("");
    if (await apply(changes, setError)) close();
  };
  return (
    <Dialog title="Route to roadmap" close={() => { if (!busy) close(); }}>
      <form className="ws-fields task-form route-form" onSubmit={submit}>
        <p>From {item.title}</p>
        {stale && <p role="alert">This source changed. Reopen the item to check the current scope.</p>}
        {steps.length > 0 && !stale && <section className="delivery-steps" aria-label="Open checklist steps">
          <header>Open steps <small>{steps.length}</small></header>
          <small>Choose a title to start a draft. Check the wording before sharing it. Parent notes stay here.</small>
          <div className="delivery-choices">
            {steps.map(step => <button key={step.line} className="step-choice" type="button"
              aria-pressed={chosen === step.line} disabled={busy || edited}
              onClick={() => { choose(step.line); setTitle(step.title); }}>
              <small>Line {step.line}{step.parents.length > 0 && " · " + step.parents.join(" / ")}</small>
              <span>{step.title}</span>
              {(step.repeated || step.shortened) && <em>
                {step.repeated && "Repeated title. Check the parent step."}
                {step.shortened && " Preview shortened. Read the source."}
              </em>}
            </button>)}
          </div>
          {edited && <small>Clear the edited title to select a different step.</small>}
        </section>}
        <fieldset>
          <legend>Delivery roadmaps</legend>
          {choices.map(room => (
            <label key={room.slug}>
              <input type="checkbox" checked={selection.includes(room.slug)} disabled={busy}
                onChange={event => setSelection(event.target.checked
                  ? [...selection, room.slug] : selection.filter(s => s !== room.slug))}
              />
              {room.title}
            </label>
          ))}
          {!choices.length && <small>No other writable roadmaps are available for this round.</small>}
        </fieldset>
        <small>Each selected channel will see the fields below. Source notes stay in this channel. No tasks start automatically.</small>
        <label>
          Delivery title
          <input name="title" required maxLength={200} value={title} onChange={e => { setTitle(e.target.value); if (!e.target.value) choose(undefined); }} placeholder="Name the result this team owns" />
        </label>
        <label>
          Phase (optional)
          <input name="phase" maxLength={80} />
        </label>
        <label>
          Research summary
          <textarea name="details" required maxLength={4000} rows={3} placeholder="What did you confirm and what remains open?" />
        </label>
        <label>
          Acceptance check
          <textarea name="acceptance" required maxLength={500} rows={2} placeholder="How can the team verify this result?" />
        </label>
        {error && <p role="alert">{error}</p>}
        <footer>
          <button className="secondary" type="button" disabled={busy} onClick={close}>Cancel</button>
          <button className="primary" type="submit" disabled={busy || stale || !selected.length}>
            {busy ? "Saving…" : selected.length > 1 ? "Create " + selected.length + " items" : "Create delivery item"}
          </button>
        </footer>
      </form>
    </Dialog>
  );
}
