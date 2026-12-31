export const workKinds = {
  implementation: "Implementation", debugging: "Debugging", testing: "Testing",
  "code-review": "Code review", research: "Research", "technical-product-design": "Product design",
} as const;
export const workLevels = {routine:"Routine",standard:"Standard",complex:"Complex"} as const;

export type PlanTeam = {ref:string;title:string;member:string;capacity:number;parent:string};
export type PlanTask = {
  ref:string; department:string; title:string; acceptance:string; writes:string;
  constraints:string; depends_on:string[]; task_type:keyof typeof workKinds;
  difficulty:keyof typeof workLevels; ownerReview:boolean;
};
export type DraftPlan = {
  goal:number; director:string; objective:string; departments:PlanTeam[];tasks:PlanTask[];
};
export type BoardTeam = {id:string;name:string;parent:string;lead:string;staff:string[];capacity:number};
export type ConfirmedPlan = {
  request_id:string; revision:number; actor:string;
  departments:Record<string,string>; tasks:Record<string,string>;
};
export type BoardTask = {
  id:string;title:string;department:string;state:string;dispute?:string;
  superseded_by?:string;goal_version?:number;depends_on?:string[];
};
export type PlanContext = {
  version:number; director:string; owner:boolean; actor:string; objective:string;
  teams:BoardTeam[];jobs:BoardTask[];leads:string[];held:boolean;
};

export const lines = (s:string) => s.split(/\r?\n/).map(text=>text.trim()).filter(Boolean);
export const makeTeam = (ref:string,member=""):PlanTeam => ({ref,title:"",member,parent:"",capacity:1});
export const makeTask = (ref:string,department:string):PlanTask => ({
  ref,department,title:"",acceptance:"",writes:"",constraints:"",depends_on:[],
  task_type:"implementation",difficulty:"standard",ownerReview:false,
});
export const nextRef = (type:"team"|"task", rows:{ref:string}[]) => {
  let n=1;
  while(rows.some(row=>row.ref===type+n))n++;
  return type+n;
};
export function eligibleTeam(ctx:PlanContext, team:BoardTeam) {
  return ctx.owner || team.lead===ctx.actor ||
    (team.parent ? ctx.teams.find(d=>d.id===team.parent)?.lead===ctx.actor : ctx.director===ctx.actor);
}
export function beginPlan(ctx:PlanContext):DraftPlan {
  const director=ctx.director||(!ctx.owner?ctx.actor:"");
  const existing=ctx.teams.find(team=>eligibleTeam(ctx,team));
  const departments=existing?[]:[makeTeam("team1",director)];
  return {director,goal:ctx.version,objective:ctx.objective,departments,
    tasks:[makeTask("task1",existing?.id??"team1")]};
}

export function parentFirst(teams:PlanTeam[]) {
  const ordered:PlanTeam[]=[];
  const seen=new Set<string>();
  const byRef=new Map(teams.map(d=>[d.ref,d]));
  const visit=(d:PlanTeam)=>{
    if(seen.has(d.ref))return;
    seen.add(d.ref);
    const parent=byRef.get(d.parent);
    if(parent)visit(parent);
    ordered.push(d);
  };
  teams.forEach(visit);
  return ordered;
}

export function planAction(plan:DraftPlan,id:string,opening:boolean,owner:boolean) {
  return {
    op:"plan",request_id:id,goal_version:plan.goal,
    ...(opening?{title:plan.objective.trim(),...(owner?{member:plan.director}:{})}:{}),
    departments:parentFirst(plan.departments).map(d=>({
      ref:d.ref,title:d.title.trim(),member:d.member,capacity:d.capacity,...(d.parent?{parent:d.parent}:{}),
    })),
    tasks:plan.tasks.map(t=>({
      ref:t.ref,department:t.department,title:t.title.trim(),acceptance:t.acceptance.trim(),
      writes:lines(t.writes).map(normalize),requirements:{task_type:t.task_type,difficulty:t.difficulty},
      ...(t.depends_on.length?{depends_on:t.depends_on}:{}),
      ...(lines(t.constraints).length?{constraints:lines(t.constraints)}:{}),
      ...(t.ownerReview?{review_policy:{mode:"human_only",required_count:1,pass_ratio:100}}:{}),
    })),
  };
}

function normalize(s:string) {return s.replaceAll("\\","/").replace(/\/+$/,"")}
function validPath(s:string){
  const v=normalize(s);
  return !!v&&!/^(?:\/|[A-Za-z]:)/.test(v)&&!/[?*]/.test(v)&&
    !v.split("/").some(p=>p===""||p==="."||p==="..");
}
function overlaps(a:string[],b:string[]){
  return a.some(x=>b.some(y=>x===y||x.startsWith(y+"/")||y.startsWith(x+"/")));
}

export type PlanIssue={ref:string;message:string};
export function checkDraft(plan:DraftPlan,ctx:PlanContext):PlanIssue[] {
  const issues:PlanIssue[]=[];
  const issue=(ref:string,message:string)=>issues.push({ref,message});
  const {departments,tasks}=plan;
  if(ctx.held)issue("","Resume this channel before confirming.");
  if(plan.goal!==ctx.version)issue("","Review the updated project goal.");
  if(!plan.objective.trim()||plan.objective.trim().length>500)issue("","Enter the project goal.");
  if(!plan.director||ctx.director&&plan.director!==ctx.director||
    !ctx.director&&!ctx.leads.includes(plan.director)||!ctx.owner&&plan.director!==ctx.actor)
    issue("","Check the current project director.");
  if(departments.length>12||!tasks.length||tasks.length>26)issue("","Use up to 12 new departments and 1 to 26 tasks.");
  const validRefs=(items:{ref:string}[])=>new Set(items.map(d=>d.ref)).size===items.length &&
    items.every(d=>/^[a-z0-9][a-z0-9_-]{0,31}$/.test(d.ref));
  if(!validRefs(departments)||!validRefs(tasks))issue("","Use unique department and task references.");
  const parents=new Map(departments.map(d=>[d.ref,d.parent]));
  const teams=new Map(ctx.teams.map(d=>[d.id,d]));
  const names=new Set(ctx.teams.map(d=>d.name.toLowerCase()));
  const leads=new Set<string>();
  const jobs=new Map(ctx.jobs.map(t=>[t.id,t]));
  const draft=new Map(tasks.map(t=>[t.ref,t]));
  for(const d of departments){
    const title=d.title.trim().toLowerCase();
    if(!title||title.length>60)issue(d.ref,"Give the department a name of up to 60 characters.");
    else if(names.has(title))issue(d.ref,"Choose a distinct department name.");
    names.add(title);
    if(!d.member||!ctx.leads.includes(d.member))issue(d.ref,"Choose a connected lead with management access.");
    else if(d.member===plan.director&&d.parent||d.member!==plan.director&&leads.has(d.member))issue(d.ref,"This lead already has a reporting line.");
    leads.add(d.member);
    if(!Number.isSafeInteger(d.capacity)||d.capacity<1||d.capacity>1000)issue(d.ref,"Choose 1 to 1,000 staff seats.");
    if(d.parent&&!parents.has(d.parent)){
      const parent=teams.get(d.parent);
      if(!parent||(!ctx.owner&&parent.lead!==ctx.actor))issue(d.ref,"Choose a department you lead as the parent.");
    }
    const path=new Set<string>();
    let id=d.ref;
    while(id){
      if(path.has(id)){issue(d.ref,"A department cannot report to itself.");break}
      path.add(id);id=parents.get(id)??"";
    }
  }
  const ancestors=new Map<string,Set<string>>();
  const writes=new Map<string,string[]>();
  for(const t of tasks){
    const team=teams.get(t.department);
    if(!parents.has(t.department)&&!(team&&eligibleTeam(ctx,team)))issue(t.ref,"Choose a department you can plan for.");
    if(!t.title.trim()||t.title.trim().length>500)issue(t.ref,"Enter a task objective.");
    if(!t.acceptance.trim()||t.acceptance.trim().length>500)issue(t.ref,"Enter a completion check.");
    const paths=lines(t.writes);
    if(paths.some(v=>!validPath(v)))issue(t.ref,"Use exact relative paths without wildcards or parent folders.");
    if(paths.length>32||paths.some(v=>normalize(v).length>255))issue(t.ref,"Use up to 32 paths of 255 characters each.");
    const keys=paths.map(v=>normalize(v).toLowerCase());
    if(new Set(keys).size!==keys.length)issue(t.ref,"List each write path once.");
    writes.set(t.ref,keys);
    const rules=lines(t.constraints);
    if(rules.length>12||rules.some(s=>s.length>500)||new Set(rules).size!==rules.length)issue(t.ref,"Use up to 12 distinct rules of 500 characters each.");
    if(t.depends_on.length>12||new Set(t.depends_on).size!==t.depends_on.length)issue(t.ref,"Choose up to 12 different inputs.");
    for(const parent of t.depends_on){
      const existing=jobs.get(parent);
      if(draft.get(parent)?.department!==t.department&&(!existing||existing.department!==t.department||
        existing.dispute||["cancelled","stopping"].includes(existing.state))){
        issue(t.ref,"Remove the missing input or use a handoff for another department.");break
      }
    }
    const found=new Set<string>(),stack=[...t.depends_on];
    while(stack.length){
      const dep=stack.pop();
      if(!dep||found.has(dep))continue;
      found.add(dep);stack.push(...(draft.get(dep)?.depends_on??[]));
    }
    if(found.has(t.ref))issue(t.ref,"The inputs form a cycle. Remove a dependency.");
    ancestors.set(t.ref,found);
  }
  const normalized=(text:string)=>text.trim().replace(/\s+/g," ");
  for(const [index,t] of tasks.entries())for(const other of tasks.slice(0,index)){
    if(t.department===other.department&&t.title.trim()&&normalized(t.title)===normalized(other.title)&&
      normalized(t.acceptance)===normalized(other.acceptance)&&
      JSON.stringify(writes.get(t.ref)?.slice().sort())===JSON.stringify(writes.get(other.ref)?.slice().sort())){
      issue(t.ref,"This task duplicates "+other.title+". Keep one copy.");
    }
    if(ancestors.get(t.ref)?.has(other.ref)||ancestors.get(other.ref)?.has(t.ref))continue;
    if(overlaps(writes.get(t.ref)??[],writes.get(other.ref)??[])){
      issue(t.ref,"Writes overlap with "+(other.title.trim()||other.ref)+". "+(other.department===t.department?"Set an input or split the paths.":"Split the paths or use a handoff."));
    }
  }
  if(new TextEncoder().encode(JSON.stringify(planAction(plan,"0".repeat(36),!ctx.director,ctx.owner))).length>32*1024)
    issue("","This plan is over 32 KiB. Shorten the entries or split it into two plans.");
  return issues;
}
