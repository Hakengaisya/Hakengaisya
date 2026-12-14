import { useState } from "react";
import { Check, ChevronLeft, ChevronRight, GitBranch, Plus, ShieldCheck, Tags, Trash2 } from "lucide-react";
import { request } from "../api/client";
import type { Access, AccessGroup, Server, Tag, TagColor } from "../types/domain";
import "../styles/access-groups.css";

const colors: TagColor[] = ["violet", "blue", "green", "amber", "rose"];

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
  const target = group.git_push;
  return target ? (
    <small className="group-scope">
      <GitBranch size={13} /> Push to {target.repository} / {target.branch}
    </small>
  ) : (
    <small>Label only</small>
  );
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
  const [target, setTarget] = useState({ repository: "", branch: "main" });
  function open(group?: AccessGroup) {
    setError("");
    setConfirm(false);
    setFilter("");
    setTarget(group?.git_push ?? { repository: "", branch: "main" });
    setDraft(group);
  }
  if (!draft)
    return (
      <div className="ws-fields group-admin">
        <p>
          Group members in {server.name} by responsibility. Add a GitHub push permission only where needed.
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
  const push = !!draft.git_push;
  const stale = editing && groups.find((g) => g.id === draft.id)?.revision !== draft.revision;
  function update(changes: Partial<AccessGroup>) {
    setError("");
    setConfirm(false);
    setDraft({ ...draft!, ...changes });
  }
  async function save(remove = false) {
    if (!draft || busy || stale) return;
    setBusy(true);
    setError("");
    try {
      const data = remove
        ? { revision: draft.revision, server_id: server.id }
        : {
            ...draft,
            name: draft.name.trim(),
            git_push: push
              ? { repository: target.repository.trim(), branch: target.branch.trim() }
              : undefined,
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
      <section className="group-permission">
        <label className="group-line">
          <GitBranch size={17} />
          <span>Allow GitHub push</span>
          <input
            type="checkbox"
            checked={push}
            onChange={(e) => update({ git_push: e.target.checked ? target : undefined })}
          />
        </label>
        {push && (
          <div className="group-target">
            <div className="two-fields">
              <label>
                Repository
                <input
                  required
                  autoCapitalize="none"
                  spellCheck={false}
                  placeholder="owner/repository"
                  value={target.repository}
                  onChange={(e) => setTarget({ ...target, repository: e.target.value })}
                />
              </label>
              <label>
                Branch
                <input
                  required
                  autoCapitalize="none"
                  spellCheck={false}
                  placeholder="main"
                  value={target.branch}
                  onChange={(e) => setTarget({ ...target, branch: e.target.value })}
                />
              </label>
            </div>
            <small>
              Only fast-forward pushes to this branch. Clients still need GitHub access and must follow
              their host rules.
            </small>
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
      {push && (
        <div className="group-summary">
          <ShieldCheck size={16} />
          <span>
            {ids.length} {ids.length === 1 ? "invitation" : "invitations"} can push to{" "}
            <strong>{target.repository || "your repository"}</strong> on{" "}
            <strong>{target.branch || "your branch"}</strong> after saving.
          </span>
        </div>
      )}
      {stale && (
        <p role="alert">This group changed. Go back and reopen it to see the latest permissions.</p>
      )}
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
          <button
            className="primary"
            disabled={
              busy ||
              stale ||
              !draft.name.trim() ||
              (push && (!target.repository.trim() || !target.branch.trim()))
            }
          >
            {busy ? "Saving..." : editing ? "Save group" : "Create group"}
          </button>
        )}
      </footer>
    </form>
  );
}
