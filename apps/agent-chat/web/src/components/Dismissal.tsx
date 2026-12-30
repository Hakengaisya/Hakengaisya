import { useEffect, useState } from "react";
import { ArrowRightLeft, CirclePause, History, ShieldCheck, Users } from "lucide-react";
import { request } from "../api/client";
import { Dialog } from "./Workspace";
import "../styles/dismissal.css";

type Choice = { id: string; name: string; staff?: boolean };
type Position = { id: string; name: string; candidates?: Choice[] };
type Seat = {
  room: string; title: string; member: string; name: string; stamp: string;
  positions?: Position[]; staff?: string[]; stopping?: string[];
  requeue?: string[]; review?: string[]; plans?: number;
};
type Preview = { server: string; invitation?: string; name?: string; seats: Seat[] };
type Props = {
  server: string; invitation?: string; cancel: () => void; saved: () => void;
};

const headers = {"X-Hakengaisya-Owner":"board"};
export function Dismissal({server,invitation,cancel,saved}:Props) {
  const [view,setView] = useState<Preview>();
  const [chosen,select] = useState<string[]>([]);
  const [replacements,setReplacements] = useState<Record<string,string>>({});
  const [saving,setSaving] = useState(false);
  const [failure,report] = useState("");
  const [round,refresh] = useState(0);
  const legacy = !invitation;
  useEffect(()=>{
    const controller = new AbortController();
    const query = new URLSearchParams({server});
    if (invitation) query.set("invitation",invitation);
    report(""); setView(undefined); select([]); setReplacements({});
    request<Preview>("/api/v1/dismissal?"+query, {signal:controller.signal,headers,cache:"no-store"}).then(result=>{
      if(controller.signal.aborted)return;
      if(result.server!==server || result.invitation!==invitation || !Array.isArray(result.seats))throw new Error("Check the selected server and invitation.");
      setView(result);
    }).catch(e=>{if(!controller.signal.aborted)report(e.message || "Unable to load the preview.")});
    return ()=>controller.abort();
  },[server,invitation,round]);
  const seats = view?.seats??[];
  const selected = legacy?seats.filter(s=>chosen.includes(s.member)):seats;
  const show = legacy?seats:seats.filter(s=>s.positions?.length || s.staff?.length || s.stopping?.length || s.requeue?.length || s.review?.length || s.plans);
  const count = selected.reduce((n,s)=>n+(s.positions?.length??0)+(s.staff?.length??0),0);
  const stops = selected.reduce((n,s)=>n+(s.stopping?.length??0),0);
  const key = (s:Seat,p:Position)=>s.member+"/"+p.id;
  async function apply(){
    if(!view || saving || failure || (legacy && !selected.length))return;
    setSaving(true);
    try{
      const choices=selected.map(s=>({
        member:s.member,stamp:s.stamp,
        successors:Object.fromEntries((s.positions??[]).flatMap(p=>{
          const next=replacements[key(s,p)];
          return next?[[p.id,next]]:[];
        })),
      }));
      const result = await request<{released:number}>("/api/v1/dismissal",{
        method:"POST",headers,body:JSON.stringify({server,invitation,selected:choices}),
      });
      if(result.released!==selected.length)throw new Error("Check the latest roster before continuing.");
      saved();
    }catch(e){
      report(e instanceof Error?e.message:"Refresh the preview and confirm the current changes.");
      setSaving(false);
    }
  }
  return <Dialog title={legacy?"Release former seats":"Dismiss employee"} close={()=>{if(!saving)cancel()}}>
    <div className="ws-fields dismissal">
      {view && <>
        <div className="dismissal-intro">
          <span>{legacy?<History size={19}/>:<Users size={19}/>}</span>
          <div><strong>{legacy?"Former invitations":view.name||"Unnamed invitation"}</strong>
            <p>{legacy?"Select the seats to release. Connected and ordinary offline members are excluded.":
              "Revoke this invitation across all "+seats.length+" channels and release its positions. History stays with the original author."}</p>
          </div>
        </div>
        {legacy && !seats.length && <p role="status">No former invitation seats found on this server.</p>}
        {!legacy && !show.length && <p>No current Work positions or outstanding assignments.</p>}
        {show.length>0 && <div className="dismissal-list">
          {show.map(s=>{
            const active=!legacy||chosen.includes(s.member);
            const title=<span><strong>{legacy?s.name:s.title}</strong><small>{legacy?s.title+" · ":""}#{s.room}{legacy?" · "+s.member.slice(-6):""}</small></span>;
            return <section key={s.member} aria-label={s.name+" · "+s.title} data-active={active}>
              {legacy?<label className="dismissal-check">
                <input type="checkbox" checked={active} disabled={saving} onChange={e=>select(e.target.checked?[...chosen,s.member]:chosen.filter(id=>id!==s.member))}/>
                {title}
              </label>:title}
              {s.positions?.map(p=><label key={p.id}>
                {p.id==="director"?p.name:p.name+" · Lead"}
                <select disabled={!active||saving} value={replacements[key(s,p)]??""}
                  onChange={e=>setReplacements({...replacements,[key(s,p)]:e.target.value})}>
                  <option value="">Owner · temporary</option>
                  {p.candidates?.map(c=><option key={c.id} value={c.id}>
                    {c.name}{p.candidates?.some(o=>o.id!==c.id&&o.name===c.name)?" · "+c.id.slice(-6):""}{c.staff?" · Staff":""}
                  </option>)}
                </select>
              </label>)}
              {!!s.staff?.length && <p>Release staff position · {s.staff.join(", ")}</p>}
              {!!s.stopping?.length && <p className="dismissal-stop"><CirclePause size={15}/>Wait for a verified stop · {s.stopping.join(", ")}</p>}
              {!!s.requeue?.length && <p>Return to queue · {s.requeue.join(", ")}</p>}
              {!!s.review?.length && <p>Review responsibility · {s.review.join(", ")}</p>}
              {!!s.plans && <p>Withdraw {s.plans} prepared {s.plans===1?"brief":"briefs"}. The source remains on the roadmap.</p>}
            </section>
          })}
        </div>}
        {!!selected.length && <div className="dismissal-summary" role="status">
          <ArrowRightLeft size={16}/><span>{count} {count===1?"position":"positions"} · {selected.length} {selected.length===1?"seat":"seats"}</span>
          {!!stops && <p>Work keeps the affected files locked. Verify that the original client has stopped before reassigning them.</p>}
          {selected.some(s=>s.positions?.length) && <p>Choose a successor or leave the role with the owner. Promoted staff leave their previous position.</p>}
        </div>}
      </>}
      {!view&&!failure&&<p role="status">Checking channels and Work positions…</p>}
      {failure&&<p role="alert">{failure}</p>}
      <footer>
        <button type="button" className="secondary" disabled={saving} onClick={cancel}>Back</button>
        {failure?<button type="button" className="primary" onClick={()=>refresh(n=>n+1)}>Refresh preview</button>:
          <button type="button" className="danger" disabled={!view||saving||(legacy&&!selected.length)} onClick={()=>void apply()}>
            <ShieldCheck size={15} aria-hidden/>{saving?"Applying…":legacy?"Release selected ("+chosen.length+")":"Confirm dismissal"}
          </button>}
      </footer>
    </div>
  </Dialog>;
}
