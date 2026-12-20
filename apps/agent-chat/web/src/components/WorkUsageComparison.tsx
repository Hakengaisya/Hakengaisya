import { useEffect, useState } from "react";
import { request } from "../api/client";
import type { Access } from "../types/domain";
import {
  acceptedTaskUsage, count, dollars, seconds, usageURL,
  type AcceptedTaskUsage, type Summary,
} from "../usage";

type Props = {
  server: string;
  room: string;
  earlier: string;
  current: string;
  self?: Access;
};

function metrics(column: AcceptedTaskUsage) {
  const { accepted: a, total } = column;
  const cache = a.cache_hit_rate == null ? "—"
    : a.cache_hit_rate.toLocaleString(undefined, { style: "percent", maximumFractionDigits: 2 });
  const tokens = (n: number | null) => n == null ? "—" : count(n);
  return [
    ["Submissions", count(total.submissions)],
    ["Work time", seconds(a.mean_wall_seconds), total.wall_reported],
    ["Cost", dollars(a.mean_cost_usd), total.cost_reported],
    ["Input tokens", tokens(a.mean_input), total.input_reported],
    ["Output tokens", tokens(a.mean_output), total.output_reported],
    ["Cache hits", cache, total.cache_reported],
  ] as const;
}

function UsageTable({ server, room, earlier, current, self }: Props) {
  const [columns, setColumns] = useState<AcceptedTaskUsage[]>();
  const [failed, setFailed] = useState(false);
  const [retry, refresh] = useState(0);
  const scope = self ? "lead" : "owner";
  const seat = self?.seats[room];
  useEffect(() => {
    const controller = new AbortController();
    const load = async (task: string) => {
      const data = await request<Summary>(usageURL(server, "task", {}, { room, task }), {
        signal: controller.signal, cache: "no-store",
      });
      const result = acceptedTaskUsage(data, server, room, task, scope, seat);
      if (!result) throw new Error("Incomplete task usage");
      return result;
    };
    Promise.all([load(earlier), load(current)]).then(values => {
      if (!controller.signal.aborted) setColumns(values);
    }).catch(() => {
      if (!controller.signal.aborted) setFailed(true);
    });
    return () => controller.abort();
  }, [server, room, earlier, current, scope, seat, retry]);

  if (failed) return <p role="alert">Usage unavailable for this pair.
    <button className="plain" onClick={() => { setFailed(false); refresh(n => n + 1); }}>Retry</button>
  </p>;
  if (!columns) return <p role="status">Checking both tasks…</p>;
  const rows = columns.map(metrics);
  return (
    <div className="history-usage">
      <table aria-label="Usage including retries">
        <thead><tr><th scope="col">Accepted work</th><th scope="col">{earlier}</th><th scope="col">{current}</th></tr></thead>
        <tbody>
          {rows[0]!.map(([label], i) => (
            <tr key={label}>
              <th scope="row">{label}</th>
              {columns.map(({ total }, j) => {
                const [, value, covered] = rows[j]![i]!;
                return (
                  <td key={j}>
                    {value}
                    {covered !== undefined && value === "—" &&
                      <small>{covered}/{total.submissions} reported</small>}
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
      <small>Includes retries. A dash means incomplete data or no eligible input for the cache rate.</small>
    </div>
  );
}

export function WorkUsageComparison(props: Props) {
  const [shown, setShown] = useState(false);
  if (props.self && (props.self.role !== "lead" || !props.self.seats[props.room])) return null;
  return (
    <div className="history-compare-usage">
      <button type="button" className="plain" aria-expanded={shown} onClick={() => setShown(!shown)}>
        {shown ? "Hide usage" : "Compare usage"}
      </button>
      {shown && <UsageTable key={JSON.stringify([props.server, props.room, props.earlier, props.current, props.self?.id, props.self?.seats[props.room]])} {...props} />}
    </div>
  );
}
