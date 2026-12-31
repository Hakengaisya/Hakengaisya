import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ArrowLeft, ArrowRight, Check, ChevronRight, ClipboardList, CornerDownRight, FolderTree,
  GitBranch, ListChecks, Plus, Trash2, X } from "lucide-react";
import { beginPlan, checkDraft, eligibleTeam, lines, makeTask, makeTeam, nextRef, planAction, workKinds, workLevels,
  type PlanContext, type PlanTeam, type PlanTask, type DraftPlan } from "../projectPlan";
import "../styles/project-plan.css";

type Props = {
  context:PlanContext;
  name:(id:string)=>string;
  close:()=>void;
  commit:(change:ReturnType<typeof planAction>)=>Promise<void>;
};

export function ProjectPlan({context:ctx, name, close, commit}:Props) {
  const dialog=useRef<HTMLDialogElement>(null);
  const body=useRef<HTMLDivElement>(null);
  const [draft,setDraft]=useState(()=>beginPlan(ctx));
  const [opening]=useState(!ctx.director);
  const [selection,choose]=useState("");
  const [preview,showPreview]=useState(false);
  const [discard,confirmDiscard]=useState(false);
  const [busy,pending]=useState(false);
  const [failure,report]=useState("");
  const [dirty,markDirty]=useState(false);
  const sent=useRef<{body:string;id:string}|undefined>(undefined);
  const saving=useRef(false);
  const {departments,tasks}=draft;
  const team=departments.find(d=>d.ref===selection);
  const task=tasks.find(t=>t.ref===selection);
  const existing=ctx.teams.filter(d=>eligibleTeam(ctx,d));
  const teams=[...existing.map(d=>({ref:d.id,title:d.name})),...departments];
  const changed=opening ? !!ctx.director : ctx.director!==draft.director;
  const problems=checkDraft(draft,ctx);
  const current=problems.filter(i=>i.ref===selection);
  const teamName=(ref:string)=>teams.find(d=>d.ref===ref)?.title.trim()||"Untitled department";
  const taskName=(ref:string)=>tasks.find(t=>t.ref===ref)?.title.trim()||ctx.jobs.find(j=>j.id===ref)?.title||"Untitled task";
  const sectionName=(ref:string)=>departments.some(d=>d.ref===ref)?teamName(ref):taskName(ref);
  const inputs=task?[
    ...ctx.jobs.filter(j=>j.department===task.department&&!j.dispute&&!["stopping","cancelled"].includes(j.state))
      .map(j=>({id:j.id,title:j.id+" · "+j.title})),
    ...tasks.filter(t=>t.ref!==task.ref&&t.department===task.department)
      .map(t=>({id:t.ref,title:taskName(t.ref)})),
  ]:[];
  const update=(next:Partial<DraftPlan>)=>{
    if(busy)return;
    markDirty(true); report("");confirmDiscard(false);
    setDraft(prev=>({...prev,...next}));
  };
  const editTeam=(change:Partial<PlanTeam>)=>update({departments:departments.map(d=>d===team?{...d,...change}:d)});
  const editTask=(change:Partial<PlanTask>)=>update({tasks:tasks.map(t=>t===task?{...t,...change}:t)});
  const edit=(ref:string)=>{choose(ref);showPreview(false);confirmDiscard(false)};
  const addTeam=()=>{
    const next=makeTeam(nextRef("team",departments));
    update({departments:[...departments,next]}); edit(next.ref);
  };
  const addTask=(department?:string)=>{
    const next=makeTask(nextRef("task",tasks),department||task?.department||team?.ref||teams[0]?.ref||"");
    update({tasks:[...tasks,next]});edit(next.ref);
  };
  const cancel=()=>{
    if(busy)return;
    if (dirty) confirmDiscard(true);
    else close();
  };
  useEffect(()=>{
    const node=dialog.current;
    node?.showModal();
    return ()=>node?.close();
  },[]);
  useEffect(()=>{body.current?.scrollTo(0,0)},[selection,preview]);
  const save=async()=>{
    if(!preview||busy||saving.current||changed||problems.length)return;
    saving.current=true;
    const signature=JSON.stringify(planAction(draft,"",opening,ctx.owner));
    if(sent.current?.body!==signature)sent.current={body:signature,id:crypto.randomUUID()};
    pending(true);report("");
    try{
      await commit(planAction(draft,sent.current.id,opening,ctx.owner));
    }catch(e){
      report(e instanceof Error?e.message:"Could not confirm the plan. Check the latest board.");
      saving.current=false;
      pending(false);
    }
  };
  const summary=(ref:string,title:string,description:string,icon:React.ReactNode)=>
    <button type="button" className="pp-link" key={ref} data-active={!preview&&selection===ref}
      aria-current={!preview&&selection===ref?"step":undefined} onClick={()=>edit(ref)}>
      {icon}<span><strong>{title}</strong><small>{description}</small></span>
      {problems.some(i=>i.ref===ref)?<i aria-label="Needs attention"/>:<Check size={13}/>}
    </button>;
  const names=(id:string)=>ctx.leads.includes(id)?name(id):"Unavailable";
  const newLead=(id:string,pick:(id:string)=>void,field:string)=>
    <label>{field}<select aria-label={field} value={id} onChange={e=>pick(e.target.value)}>
      <option value="">Choose a connected lead</option>
      {id&&!ctx.leads.includes(id)&&<option disabled value={id}>Unavailable</option>}
      {ctx.leads.map(ref=><option key={ref} value={ref}>{names(ref)}</option>)}
    </select></label>;
  const choices=(kind:"team"|"task")=>teams.map(d=><option key={d.ref} value={d.ref} disabled={kind==="team"&&(team?.ref===d.ref||!ctx.owner&&existing.some(e=>e.id===d.ref&&e.lead!==ctx.actor))}>
      {teamName(d.ref)}{existing.some(e=>e.id===d.ref)?" · Existing":""}
    </option>);
  const taskInfo=(row:PlanTask)=><button key={row.ref} className="pp-review-task" onClick={()=>edit(row.ref)}>
    <ListChecks size={16}/><span><strong>{taskName(row.ref)}</strong>
    <small>{workKinds[row.task_type]} · {workLevels[row.difficulty]} · {row.ownerReview?"Owner review":"Peer review"}</small>
    <span>{row.acceptance||"Missing completion check"}</span>
    <small>{lines(row.writes).length?lines(row.writes).join(", "):"Read only"}</small>
    {lines(row.constraints).map((rule,i)=><small key={i}>Rule {i+1} · {rule}</small>)}
    {row.depends_on.length>0 && <small className="pp-after">After {row.depends_on.map(taskName).join(", ")}</small>}
    </span><ChevronRight size={15}/>
  </button>;
  const editHeader=(title:string,subtitle:string)=><div className="pp-edit-heading"><small>{subtitle}</small><h3>{title}</h3></div>;
  const inUse=!!team&&(tasks.some(t=>t.department===team.ref)||departments.some(d=>d.parent===team.ref));
  const usedBy=!!task&&tasks.some(t=>t.depends_on.includes(task.ref));
  const indices=["",...departments.map(d=>d.ref),...tasks.map(t=>t.ref)];
  const next=indices[indices.indexOf(selection)+1];
  const projectGoal=opening?draft.objective:ctx.objective;
  return createPortal(<dialog ref={dialog} className="project-plan" aria-labelledby="plan-title"
    onCancel={e=>{e.preventDefault();if(discard)confirmDiscard(false);else cancel()}}>
    <header className="pp-header">
      <span className="pp-icon"><FolderTree size={20}/></span>
      <div><h2 id="plan-title">{preview?"Review project plan":"Project plan"}</h2>
        <small>{departments.length} new {departments.length===1?"department":"departments"} · {tasks.length} {tasks.length===1?"task":"tasks"} · Goal v{draft.goal}</small>
      </div>
      <button className="icon-btn" type="button" aria-label="Close plan" onClick={cancel} disabled={busy}><X size={18}/></button>
    </header>
    <fieldset className="pp-body" disabled={busy||discard}>
      <nav aria-label="Plan outline">
        {summary("","Project goal",draft.director?name(draft.director):"Choose director",<ClipboardList size={15}/>)}
        <div className="pp-group"><b>Departments</b><button onClick={addTeam} disabled={departments.length>=12} aria-label="Add department"><Plus size={16}/></button></div>
        {departments.map(d=>summary(d.ref,teamName(d.ref),d.member?names(d.member):"Choose lead",d.parent?<CornerDownRight size={15}/>:<FolderTree size={15}/>))}
        {!departments.length&&<small>Using existing departments</small>}
        <div className="pp-group"><b>Tasks</b><button onClick={()=>addTask()} disabled={!teams.length||tasks.length>=26} aria-label="Add task"><Plus size={16}/></button></div>
        {tasks.map(t=>summary(t.ref,taskName(t.ref),teamName(t.department),<ListChecks size={15}/>))}
      </nav>
      <div className="pp-mobile">
        <select aria-label="Edit plan section" value={preview?"preview":selection} onChange={e=>e.target.value==="preview"?showPreview(true):edit(e.target.value)}>
          <option value="">Project goal</option>
          {departments.map(d=><option key={d.ref} value={d.ref}>Department · {teamName(d.ref)}</option>)}
          {tasks.map(t=><option key={t.ref} value={t.ref}>Task · {taskName(t.ref)}</option>)}
          <option value="preview">Review plan</option>
        </select>
        <button className="btn" disabled={departments.length>=12} onClick={addTeam}><Plus size={14}/>Department</button>
        <button className="btn" disabled={!teams.length||tasks.length>=26} onClick={()=>addTask()}><Plus size={14}/>Task</button>
      </div>
      <div className="pp-content" ref={body}>
        {preview?<div className="pp-stack">
          {editHeader(projectGoal.trim()||"Project goal","Project director · "+(draft.director?name(draft.director):"Not selected"))}
          <p>Confirm to queue these tasks. Each team assigns its own people after confirmation.</p>
          {!!problems.length&&<div className="pp-errors" role="alert">{problems.map((i,n)=>
            <button key={n} onClick={()=>edit(i.ref)}>{i.ref?sectionName(i.ref)+" · ":""}{i.message}</button>)}</div>}
          {teams.map(d=>{
            const newTeam=departments.find(t=>t.ref===d.ref);
            const old=existing.find(t=>t.id===d.ref);
            const rows=tasks.filter(t=>t.department===d.ref);
            if(!rows.length&&!newTeam)return null;
            return <section key={d.ref} className="pp-summary">
              <button onClick={()=>edit(newTeam?.ref??rows[0]?.ref??"")}>
                <FolderTree size={17}/><span><strong>{teamName(d.ref)}</strong>
                  <small>{name(newTeam?.member||old?.lead||"")} · {newTeam?.capacity??old?.capacity} staff {(newTeam?.capacity??old?.capacity)===1?"seat":"seats"} · {old?"Existing":"New"}</small>
                  {newTeam?.parent&&<small>Reports to {teamName(newTeam.parent)}</small>}
                </span><ChevronRight size={15}/>
              </button>{rows.map(taskInfo)}
            </section>;
          })}
        </div>:team?<div className="pp-stack">
          {editHeader("Department","Reporting line")}
          <label>Department name<input maxLength={60} value={team.title} placeholder="Publishing" onChange={e=>editTeam({title:e.target.value})}/></label>
          {newLead(team.member,member=>editTeam({member}),"Department lead")}
          <div className="pp-pair">
            <label>Reports to<select aria-label="Reports to" value={team.parent} onChange={e=>editTeam({parent:e.target.value})}>
              <option value="">Project director</option>{choices("team")}</select></label>
            <label>Staff seats<input type="number" min={1} max={1000} value={team.capacity||""} onChange={e=>editTeam({capacity:Number(e.target.value)})}/></label>
          </div>
          <p>Seats set the team's staffing limit. The lead does not use a staff seat.</p>
          <div className="pp-toolbar">
            <button className="btn" disabled={tasks.length>=26} onClick={()=>addTask(team.ref)}><Plus size={14}/>Task in this team</button>
            <button className="pp-delete" disabled={inUse} onClick={()=>{update({departments:departments.filter(d=>d!==team)});edit("")}}><Trash2 size={14}/>Remove</button>
          </div>
          {inUse&&<small>Move dependent tasks and child departments before removing this department.</small>}
        </div>:task?<div className="pp-stack">
          {editHeader("Task brief","Queued on confirmation")}
          <label>Task objective<input value={task.title} maxLength={500} placeholder="Check the cover proof" onChange={e=>editTask({title:e.target.value})}/></label>
          <label>Department<select aria-label="Department" value={task.department} disabled={usedBy||task.depends_on.length>0} onChange={e=>editTask({department:e.target.value})}>
            <option value="">Choose a department</option>{choices("task")}</select></label>
          {(usedBy||task.depends_on.length>0)&&<small>Remove this task's input links before moving it to another team.</small>}
          <label>Completion check<textarea rows={2} maxLength={500} value={task.acceptance} placeholder="Every label matches the approved copy" onChange={e=>editTask({acceptance:e.target.value})}/></label>
          <div className="pp-pair">
            <label>Work type<select aria-label="Work type" value={task.task_type} onChange={e=>editTask({task_type:e.target.value as PlanTask["task_type"]})}>
              {Object.entries(workKinds).map(([key,label])=><option key={key} value={key}>{label}</option>)}
            </select></label>
            <label>Difficulty<select aria-label="Difficulty" value={task.difficulty} onChange={e=>editTask({difficulty:e.target.value as PlanTask["difficulty"]})}>
              {Object.entries(workLevels).map(([key,label])=><option key={key} value={key}>{label}</option>)}
            </select></label>
          </div>
          <label>Write paths<textarea value={task.writes} rows={2} spellCheck={false} placeholder="One relative path per line. Leave blank for read only." onChange={e=>editTask({writes:e.target.value})}/></label>
          <details key={task.ref} className="pp-inputs" open={task.depends_on.length>0||undefined}>
            <summary><GitBranch size={14}/>Required inputs · {task.depends_on.length}</summary>
            {!inputs.length&&<small>Add another task in this department to link an input.</small>}
            {inputs.map(i=><label className="pp-check" key={i.id}>
              <input type="checkbox" checked={task.depends_on.includes(i.id)}
                disabled={task.depends_on.length>=12&&!task.depends_on.includes(i.id)}
                onChange={e=>editTask({depends_on:e.target.checked?[...task.depends_on,i.id]:task.depends_on.filter(id=>id!==i.id)})}/>{i.title}
            </label>)}
            {task.depends_on.filter(id=>!inputs.some(i=>i.id===id)).map(id=>
              <button key={id} className="pp-delete" onClick={()=>editTask({depends_on:task.depends_on.filter(i=>i!==id)})}>Remove unavailable input · {id}</button>)}
          </details>
          <label>Task constraints<textarea value={task.constraints} rows={2} placeholder="One rule per line" onChange={e=>editTask({constraints:e.target.value})}/></label>
          <label className="pp-check"><input type="checkbox" checked={task.ownerReview} onChange={e=>editTask({ownerReview:e.target.checked})}/>Require owner review</label>
          <div className="pp-toolbar">
            <button className="btn" disabled={!task.department||tasks.length>=26} onClick={()=>addTask(task.department)}><Plus size={14}/>Another task</button>
            <button className="pp-delete" disabled={usedBy||tasks.length<=1} onClick={()=>{update({tasks:tasks.filter(t=>t!==task)});edit("")}}><Trash2 size={14}/>Remove</button>
          </div>
          {usedBy&&<small>Remove dependent links before removing this task.</small>}
        </div>:<div className="pp-stack">
          {editHeader("Project goal","Plan the work")}
          {opening?<label>Project objective<textarea rows={3} value={draft.objective} maxLength={500}
            onChange={e=>update({objective:e.target.value})} placeholder="What should the team deliver?"/></label>:
            <div className="pp-goal"><small>Current goal · v{ctx.version}</small><strong>{ctx.objective}</strong></div>}
          {opening&&ctx.owner?newLead(draft.director,director=>update({director,departments:departments.map(d=>
            d.member===draft.director&&!d.parent?{...d,member:director}:d)}),"Project director"):
            <p>Project director · {name(draft.director)}</p>}
          <p>Set up departments, define each task's completion check and link inputs within the team. Use a handoff between departments.</p>
          {!opening&&draft.goal!==ctx.version&&<button className="btn" onClick={()=>update({goal:ctx.version,objective:ctx.objective})}>Use goal v{ctx.version} and review tasks</button>}
          {existing.length>0&&<div className="pp-goal"><small>Existing departments</small>{existing.map(d=><span key={d.id}>{d.name} · {name(d.lead)}</span>)}</div>}
        </div>}
        {!preview&&dirty&&!!current.length&&<div className="pp-errors">{current.map((i,n)=><p key={n}>{i.message}</p>)}</div>}
      </div>
    </fieldset>
    {changed&&<div role="alert" className="pp-alert">The project or director changed. Reopen the current plan before confirming.</div>}
    {failure&&<div role="alert" className="pp-alert">{failure}</div>}
    {discard?<footer className="pp-footer">
      <strong>Discard this draft?</strong>
      <button className="btn" onClick={()=>confirmDiscard(false)}>Keep editing</button>
      <button className="btn btn-danger" onClick={close}>Discard</button>
    </footer>:<footer className="pp-footer">
      {preview?<button className="btn" disabled={busy} onClick={()=>showPreview(false)}><ArrowLeft size={15}/>Edit plan</button>:
        <button className="btn" onClick={cancel}>Cancel</button>}
      <span className="pp-flex"/>
      {!preview&&next&&<button className="btn" onClick={()=>edit(next)}>Next<ChevronRight size={14}/></button>}
      {preview?<button className="btn btn-primary" disabled={busy||changed||!!problems.length} onClick={()=>void save()}>
        {busy?"Confirming…":"Confirm and queue"}<Check size={15}/>
      </button>:<button className="btn btn-primary" onClick={()=>showPreview(true)}>Review plan<ArrowRight size={15}/></button>}
    </footer>}
  </dialog>,document.body);
}
