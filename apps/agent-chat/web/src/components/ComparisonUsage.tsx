import { useEffect, useState } from "react";
import { ChartNoAxesColumn, RefreshCw } from "lucide-react";
import { request } from "../api/client";
import type { Access } from "../types/domain";
import {
  cost, count, duration, rate, taskUsage, tokens, usageURL, type Summary, type UsageTotals,
} from "../usage";

type Props = { server: string; room: string; earlier: string; current: string; self?: Access };
type Reading = { totals?: UsageTotals; status: "pending" | "loaded" | "failed" | "proposal" };

function values(t: UsageTotals) {
  return [
    [count(t.submissions)], [count(t.rework)], [tokens(t,"input"),t.input_reported],
    [t.cache_reported ? count(t.cached_input_tokens) : "—",t.cache_reported],
    [rate(t),t.cache_reported], [tokens(t,"output"),t.output_reported],
    [duration(t),t.wall_reported], [cost(t),t.cost_reported],
  ] as const;
}
const labels = ["Submissions","Resubmissions","Input tokens","Cached input","Cache hit rate","Output tokens","Reported time","Reported cost"];
function Metric({ reading, index }: { reading: Reading; index: number }) {
  if (reading.status !== "loaded" || !reading.totals?.submissions) {
    const text = reading.status === "proposal" ? "Proposed" : reading.status === "pending" ? "Loading…" :
      reading.status === "failed" ? "Unavailable" : "No visible submissions";
    return <td>{index === 0 ? text : "—"}</td>;
  }
  const t = reading.totals;
  const [value,coverage] = values(t)[index]!;
  return <td>{value}{coverage !== undefined && coverage < t.submissions &&
    <small>{coverage}/{t.submissions} {index === 3 || index === 4 ? "eligible" : "reported"}</small>}</td>;
}

function PairUsage({ server, room, earlier, current, self }: Props) {
  const [readings, setReadings] = useState<Record<string,Reading>>({});
  const [retry, reload] = useState(0);
  const scope = self ? self.role === "lead" ? "lead" : "self" : "owner";
  const seat = self?.seats[room];
  useEffect(() => {
    const controller = new AbortController();
    const save = (id: string, reading: Reading) => {
      if (!controller.signal.aborted) setReadings(prev => ({...prev,[id]:reading}));
    };
    for (const id of new Set([earlier,current])) {
      if (!id) continue;
      const url = usageURL(server,"task",{},{room,task:id});
      request<Summary>(url,{signal:controller.signal,cache:"no-store",redirect:"error"}).then(data => {
        const totals = taskUsage(data,server,room,id,scope,seat);
        save(id,totals ? {status:"loaded",totals} : {status:"failed"});
      }).catch(() => save(id,{status:"failed"}));
    }
    return () => controller.abort();
  },[server,room,earlier,current,scope,seat,retry]);
  const reading = (id: string): Reading => !id ? {status:"proposal"} : readings[id] ?? {status:"pending"};
  const left = reading(earlier), right = reading(current);
  const failed = left.status === "failed" || right.status === "failed";
  return <div className="wc-usage">
    <div className="wc-usage-head">
      <span>{scope === "self" ? "Your submissions only" : "Recorded task submissions"}</span>
      <button type="button" onClick={() => { setReadings({}); reload(n => n + 1); }}>
        <RefreshCw size={13}/> {failed ? "Retry" : "Refresh"}
      </button>
    </div>
    <table aria-label="Reported usage by task">
      <thead><tr><th scope="col">Measure</th><th scope="col">{earlier}</th><th scope="col">{current || "Proposal"}</th></tr></thead>
      <tbody>{labels.map((label,i) => <tr key={label}>
        <th scope="row">{label}</th><Metric reading={left} index={i}/><Metric reading={right} index={i}/>
      </tr>)}</tbody>
    </table>
    <small>Each ticket includes its own retries. Partial totals cover reported values only. A dash means no measurement. Cache rates use paired input counts.</small>
  </div>;
}

export function ComparisonUsage(props: Props) {
  const [shown, show] = useState(false);
  if (props.self && !props.self.seats[props.room]) return null;
  return <div className="wc-report">
    <button type="button" aria-expanded={shown} onClick={() => show(!shown)}>
      <ChartNoAxesColumn size={15}/>{shown ? "Hide usage" : "Compare usage"}
    </button>
    {shown && <PairUsage {...props} key={JSON.stringify([props.server,props.room,props.earlier,props.current,
      props.self?.id,props.self?.role,props.self?.seats[props.room]])} />}
  </div>;
}
