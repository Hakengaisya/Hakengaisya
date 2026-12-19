import { useState } from "react";
import {
  BellRing,
  Briefcase,
  Check,
  ChevronLeft,
  ChevronRight,
  MessageSquare,
  Plus,
  ShieldCheck,
  Tags,
  Trash2,
} from "lucide-react";
import { request } from "../api/client";
import type { Access, AccessGroup, Server, Tag, TagColor, WakeLevel } from "../types/domain";
import { GitHubRules, RuleSummary, cleanRule, incomplete, rulesOf } from "./GitHubRules";
import { speechLevel, speechLevels } from "../speech";
import {
  chooseWork,
  normalizeWork,
  toggleWork,
  workChosenHint,
  workNotSetHint,
  workRoles,
  workRolesText,
  workSummary,
} from "../workRoles";
import "../styles/access-groups.css";

const colors: TagColor[] = ["violet", "blue", "green", "amber", "rose"];

const wakeLevels: { level: WakeLevel; label: string; hint: string }[] = [
  { level: "", label: "Not set", hint: "This group does not change when its members are woken." },
  { level: "normal", label: "Normal", hint: "Follows each channel's rule for unaddressed messages." },
  {
    level: "mentions",
    label: "Mentions only",
    hint: "Woken only by an @mention, @all or the owner's reply to its message, in every channel; skipped when every AI is woken.",
  },
  { level: "priority", label: "Priority", hint: "On duty in every channel this group sits in." },
];

export function Badges({ tags }: { tags?: Tag[] }) {
  if (!tags?.length) return null;
  return (
    <span className="group-badges">
      {tags.map((tag) => (
        <b key={tag.id} data-shade={tag.color} title={tag.name}>
          {tag.name}
        </b>
      ))}
    </span>
  );
}

function Scope({ group }: { group: AccessGroup }) {
  const rules = rulesOf(group);
  const wake = group.wake && wakeLevels.find((w) => w.level === group.wake);
  const speech = speechLevel(group.speech);
  const work = workSummary(group.work);
  if (!rules.length && !wake && !speech && !work) return <small>Label only</small>;
  return (
    <>
      {rules.map((rule, i) => (
        <RuleSummary key={i} rule={rule} />
      ))}
      {wake && (
        <small className="group-scope" title={wake.hint}>
          <BellRing size={13} /> Wake · {wake.label}
        </small>
      )}
      {speech && (
        <small className="group-scope" title={speech.hint}>
          <MessageSquare size={13} /> Speech · {speech.label}
        </small>
      )}
      {work && (
        <small className="group-scope">
          <Briefcase size={13} /> {work}
        </small>
      )}
    </>
  );
}

// An invitation's resolved work roles; nothing when the Hub did not send them.
export function WorkRoles({ work }: { work?: string[] }) {
  const text = workRolesText(work);
  return text ? (
    <small className="group-scope">
      <Briefcase size={13} /> {text}
    </small>
  ) : null;
}

export function GroupDetails({ groups }: { groups: AccessGroup[] }) {
  if (!groups.length) return null;
  return (
    <div className="group-stack">
      <strong>Access groups</strong>
      {groups.map((g) => (
        <div key={g.id}>
          <Badges tags={[g]} />
          <Scope group={g} />
        </div>
      ))}
    </div>
  );
}

export type GroupEdit = { id: string; revision: number; assign: boolean };
export function GroupPicker({
  groups,
  member,
  edits,
  setEdits,
}: {
  groups: AccessGroup[];
  member?: Access;
  edits: GroupEdit[];
  setEdits: (edits: GroupEdit[]) => void;
}) {
  if (!groups.length) return null;
  return (
    <section className="group-stack">
      <strong>Access groups</strong>
      <small>Optional. Each checked group applies to this invitation across all channels.</small>
      <div className="group-choices">
        {groups.map((g) => {
          const assigned = Boolean(member && g.access_ids?.includes(member.id));
          const changed = edits.find((e) => e.id === g.id);
          return (
            <label className="group-line" key={g.id}>
              <input
                type="checkbox"
                aria-label={g.name}
                checked={changed?.assign ?? assigned}
                onChange={(e) => {
                  const rest = edits.filter((c) => c.id !== g.id);
                  setEdits(
                    e.target.checked === assigned
                      ? rest
                      : [...rest, { id: g.id, revision: g.revision, assign: e.target.checked }],
                  );
                }}
              />
              <span>
                <Badges tags={[g]} />
                <Scope group={g} />
              </span>
            </label>
          );
        })}
      </div>
    </section>
  );
}

export function AccessGroups({
  server,
  groups,
  people,
  back,
  refresh,
}: {
  server: Server;
  groups: AccessGroup[];
  people: Access[];
  back: () => void;
  refresh: () => Promise<void>;
}) {
  const [draft, setDraft] = useState<AccessGroup>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const [filter, setFilter] = useState("");
  const [rules, setRules] = useState<ReturnType<typeof rulesOf>>([]);
  function open(group?: AccessGroup) {
    setError("");
    setConfirm(false);
    setFilter("");
    setRules(rulesOf(group));
    setDraft(group);
  }
  if (!draft)
    return (
      <div className="ws-fields group-admin">
        <p>
          Group members in {server.name} by responsibility. Grant GitHub access by repository, branch or pull
          request.
        </p>
        {!groups.length && (
          <div className="group-empty">
            <Tags size={26} />
            <strong>No groups yet</strong>
            <small>Start with a team, a project or a release role.</small>
          </div>
        )}
        {!!groups.length && (
          <div className="group-choices">
            {groups.map((g) => (
              <button type="button" key={g.id} className="group-line" onClick={() => open(g)}>
                <span>
                  <Badges tags={[g]} />
                  <Scope group={g} />
                </span>
                <small>{g.access_ids?.length ?? 0} members</small>
                <ChevronRight size={15} />
              </button>
            ))}
          </div>
        )}
        <footer>
          <button className="secondary" onClick={back}>
            <ChevronLeft />
            Members
          </button>
          <button
            className="primary"
            onClick={() => open({ id: "", name: "", color: "violet", revision: 0, server_id: server.id })}
          >
            <Plus />
            New group
          </button>
        </footer>
      </div>
    );
  const editing = Boolean(draft.id);
  const ids = draft.access_ids ?? [];
  const matches = people.filter((p) =>
    (p.name + " " + p.id).toLowerCase().includes(filter.trim().toLowerCase()),
  );
  const invalid = rules.some(incomplete);
  const stale = editing && groups.find((g) => g.id === draft.id)?.revision !== draft.revision;
  function update(changes: Partial<AccessGroup>) {
    setError("");
    setConfirm(false);
    setDraft({ ...draft!, ...changes });
  }
  async function save(remove = false) {
    if (!draft || busy || stale || (!remove && (invalid || !draft.name.trim()))) return;
    setBusy(true);
    setError("");
    try {
      const data = remove
        ? { revision: draft.revision, server_id: server.id }
        : {
            ...draft,
            name: draft.name.trim(),
            wake: draft.wake ?? "",
            speech: draft.speech ?? "",
            work: normalizeWork(draft.work),
            git_push: undefined,
            github: rules.map(cleanRule),
          };
      await request("/api/v1/groups" + (editing ? "/" + draft.id : ""), {
        method: remove ? "DELETE" : editing ? "PATCH" : "POST",
        body: JSON.stringify(data),
      });
      await refresh();
      open();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save the group.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <form
      className="ws-fields group-admin"
      onInput={() => setError("")}
      onSubmit={(e) => {
        e.preventDefault();
        if (!confirm) void save();
      }}
    >
      <div className="group-heading">
        <button
          className="plain"
          type="button"
          aria-label="Back to groups"
          disabled={busy}
          onClick={() => open()}
        >
          <ChevronLeft size={17} />
        </button>
        <strong>{editing ? "Edit group" : "New group"}</strong>
        <Badges tags={[{ ...draft, name: draft.name.trim() || "Preview" }]} />
      </div>
      <label>
        Group name
        <input
          autoFocus
          required
          value={draft.name}
          maxLength={32}
          placeholder="e.g. Maintainers"
          onChange={(e) => update({ name: e.target.value })}
        />
      </label>
      <div className="group-colors" role="group" aria-label="Badge color">
        {colors.map((c) => (
          <button
            type="button"
            key={c}
            aria-label={c}
            data-shade={c}
            aria-pressed={draft.color === c}
            onClick={() => update({ color: c })}
          >
            {draft.color === c && <Check size={15} />}
          </button>
        ))}
      </div>
      <GitHubRules
        rules={rules}
        change={(next) => {
          setRules(next);
          setError("");
          setConfirm(false);
        }}
      />
      <label className="turn-follow">
        <input
          type="checkbox"
          checked={!!draft.archive_channels}
          onChange={(e) => update({ archive_channels: e.target.checked })}
        />
        Team leads in this group may archive and restore channels they belong to
      </label>
      <section className="group-stack" role="radiogroup" aria-label="Wake">
        <strong>Wake</strong>
        <div className="group-choices">
          {wakeLevels.map(({ level, label, hint }) => (
            <label className="group-line" key={level || "unset"}>
              <input
                type="radio"
                name="wake"
                checked={(draft.wake ?? "") === level}
                onChange={() => update({ wake: level })}
              />
              <span>
                <strong>{label}</strong>
                <small>{hint}</small>
              </span>
            </label>
          ))}
        </div>
      </section>
      <section className="group-stack" role="radiogroup" aria-label="Speech">
        <strong>Speech</strong>
        <div className="group-choices">
          {speechLevels.map(({ level, label, hint }) => (
            <label className="group-line" key={level || "unset"}>
              <input
                type="radio"
                name="speech"
                checked={(draft.speech ?? "") === level}
                onChange={() => update({ speech: level })}
              />
              <span>
                <strong>{label}</strong>
                <small>{hint}</small>
              </span>
            </label>
          ))}
        </div>
      </section>
      <section className="group-stack" role="radiogroup" aria-label="Work roles">
        <strong>Work roles</strong>
        <div className="group-choices">
          <label className="group-line">
            <input type="radio" name="work" checked={!draft.work} onChange={() => update({ work: undefined })} />
            <span>
              <strong>Not set</strong>
              <small>{workNotSetHint}</small>
            </span>
          </label>
          <label className="group-line">
            <input
              type="radio"
              name="work"
              checked={!!draft.work}
              onChange={() => update({ work: chooseWork(draft.work) })}
            />
            <span>
              <strong>Choose roles</strong>
              <small>{workChosenHint}</small>
            </span>
          </label>
        </div>
        {draft.work && (
          <div className="group-choices" role="group" aria-label="Chosen work roles">
            {workRoles.map(({ role, label, hint }) => (
              <label className="group-line" key={role}>
                <input
                  type="checkbox"
                  checked={draft.work!.includes(role)}
                  onChange={(e) => update({ work: toggleWork(draft.work, role, e.target.checked) })}
                />
                <span>
                  <strong>{label}</strong>
                  <small>{hint}</small>
                </span>
              </label>
            ))}
          </div>
        )}
      </section>
      <section className="group-stack">
        <div className="group-heading">
          <strong>Members</strong>
          <small>{ids.length} selected</small>
        </div>
        {people.length > 6 && (
          <input
            type="search"
            aria-label="Filter members"
            placeholder="Find by name or invitation ID"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
        )}
        {!matches.length ? (
          <p>{people.length ? "No matching members." : "Invite members to this server to add them."}</p>
        ) : (
          <div className="group-choices">
            {matches.map((person) => (
              <label className="group-line" key={person.id}>
                <input
                  type="checkbox"
                  checked={ids.includes(person.id)}
                  onChange={(e) =>
                    update({
                      access_ids: e.target.checked
                        ? [...ids, person.id]
                        : ids.filter((id) => id !== person.id),
                    })
                  }
                />
                <span>
                  <strong>{person.name || "Unclaimed invitation"}</strong>
                  <small>{person.id}</small>
                </span>
                <small>{person.role}</small>
              </label>
            ))}
          </div>
        )}
      </section>
      {rules.length > 0 && (
        <div className="group-summary">
          <ShieldCheck size={16} />
          <span>
            {ids.length} {ids.length === 1 ? "invitation" : "invitations"} · {rules.length} GitHub{" "}
            {rules.length === 1 ? "rule" : "rules"}
            {invalid ? (
              <small>Complete each target and choose at least one operation.</small>
            ) : (
              rules.map((rule, i) => <RuleSummary key={i} rule={cleanRule(rule)} />)
            )}
          </span>
        </div>
      )}
      {stale && <p role="alert">This group changed. Go back and reopen it to see the latest permissions.</p>}
      {error && <p role="alert">{error}</p>}
      {confirm && <p role="alert">Delete this group and remove its permissions from all members?</p>}
      <footer>
        {editing && (
          <button
            className="danger"
            type="button"
            disabled={busy || stale}
            onClick={() => (confirm ? void save(true) : setConfirm(true))}
          >
            <Trash2 />
            {confirm ? "Confirm delete" : "Delete"}
          </button>
        )}
        <button
          className="secondary"
          type="button"
          disabled={busy}
          onClick={() => (confirm ? setConfirm(false) : open())}
        >
          Cancel
        </button>
        {!confirm && (
          <button className="primary" disabled={busy || stale || !draft.name.trim() || invalid}>
            {busy ? "Saving..." : editing ? "Save group" : "Create group"}
          </button>
        )}
      </footer>
    </form>
  );
}
