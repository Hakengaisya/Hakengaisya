import { useState, type FormEvent } from "react";
import { BookOpen, ChartNoAxesColumn, FolderKanban, Pencil, Plus } from "lucide-react";
import { request } from "../api/client";
import type { Snapshot } from "../workTopology";
import type { ProjectView } from "../projectViews";
import { Dialog } from "./Workspace";
import "../styles/project-views.css";

type Props = {
  data: Snapshot; owner: boolean; active: string; select: (id: string) => void;
  saved: (view: ProjectView) => void;
  openHistory: (project: string) => void;
  openUsage: (project: string) => void;
};
function Editor({ data, original, close, saved }: Pick<Props,"data"|"saved"> & { original?: ProjectView; close: () => void }) {
  const [name, rename] = useState(original?.name ?? "");
  const [rooms, setRooms] = useState(original?.rooms ?? []);
  const [busy, setBusy] = useState(false);
  const [error, problem] = useState("");
  const stale = !!original && data.projects?.find(p => p.id === original.id)?.revision !== original.revision;
  const available = data.rooms.filter(p => rooms.includes(p.room));
  const submit = async (ev: FormEvent) => {
    ev.preventDefault();
    if (busy || stale || !available.length || !name.trim()) return;
    setBusy(true);
    problem("");
    try {
      const result = await request<ProjectView>("/api/v1/project-views" + (original ? "/" + encodeURIComponent(original.id) : ""), {
        method: original ? "PATCH" : "POST",
        headers: { "X-Hakengaisya-Owner":"board" },
        body: JSON.stringify({ name: name.trim(), revision: original?.revision ?? 0,
          server_id: data.server_id, rooms:available.map(p => p.room) }),
      });
      saved(result);
      close();
    } catch (e) {
      problem(e instanceof Error ? e.message : "Unable to save the project view.");
      setBusy(false);
    }
  };
  return <Dialog title={original ? "Edit project view" : "New project view"} close={() => { if (!busy) close(); }}>
    <form className="ws-fields project-view-editor" onSubmit={submit}>
      <label>Project name<input required maxLength={80} value={name} onChange={e => rename(e.target.value)}
        placeholder="Name this project" disabled={busy} /></label>
      <small>Anyone in a selected channel can see this name. Each person sees only the channels they can access.</small>
      <fieldset disabled={busy}>
        <legend>Channels · {available.length} selected</legend>
        <div>{[...data.rooms].sort((a,b) => a.title.localeCompare(b.title)).map(p =>
          <label key={p.room}>
            <input type="checkbox" aria-label={p.title} checked={rooms.includes(p.room)} onChange={e => setRooms(e.target.checked
              ? [...rooms,p.room] : rooms.filter(slug => slug !== p.room))}/>
            <span>{p.title}<small>#{p.room}</small></span>
          </label>)}
        </div>
      </fieldset>
      <small>This view groups existing boards. It leaves permissions, assignments and chat delivery unchanged.</small>
      {(stale || error) && <p role="alert">{stale ? "This view changed. Reopen it to see the latest selection." : error}</p>}
      <footer>
        <button type="button" disabled={busy} className="secondary" onClick={close}>Cancel</button>
        <button type="submit" disabled={busy || stale || !name.trim() || !available.length} className="primary">
          {busy ? "Saving…" : "Save view"}
        </button>
      </footer>
    </form>
  </Dialog>;
}

export function ProjectViews({data, active, owner, select, saved, openHistory, openUsage}: Props) {
  const [editing, edit] = useState<ProjectView | "new">();
  const options = data.projects ?? [];
  const current = options.find(p => p.id === active);
  if (!owner && !options.length) return null;
  return <div className="project-view-bar">
    {options.length > 0 && <>
      <label><FolderKanban size={16}/><select value={current?.id ?? ""} aria-label="Project view"
        onChange={event => select(event.target.value)}>
        <option value="">All projects</option>
        {options.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
      </select></label>
      {current && <small>{current.rooms.length} {current.rooms.length === 1 ? "channel" : "channels"}</small>}
    </>}
    {current && <button type="button" aria-label="Project history" title="Project history" onClick={() => openHistory(current.id)}>
      <BookOpen size={14}/><span>Project history</span>
    </button>}
    {current && <button type="button" aria-label="Project usage" title="Project usage" onClick={() => openUsage(current.id)}>
      <ChartNoAxesColumn size={14}/><span>Project usage</span>
    </button>}
    {owner && <>
      {current && <button type="button" aria-label="Edit project view" title="Edit project view" onClick={() => edit(current)}>
        <Pencil size={14}/><span>Edit</span>
      </button>}
      <button type="button" disabled={!data.rooms.length} aria-label="New project view" title="New project view" onClick={() => edit("new")}>
        <Plus size={15}/><span>New project view</span>
      </button>
      {editing && <Editor data={data} original={editing === "new" ? undefined : editing} close={() => edit(undefined)} saved={saved}/>}
    </>}
  </div>;
}
