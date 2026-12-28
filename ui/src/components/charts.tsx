import { useEffect, useRef, useState } from "preact/hooks";
import { fmtSeconds, percent } from "../lib.ts";
import type { Event, Stats } from "../types.ts";

export interface Bar { label: string; count: number; onPick?: () => void }

/** How many recipients got how far. One hue; the order carries the meaning. */
export function Funnel({ bars, total }: { bars: Bar[]; total: number }) {
  return (
    <ul class="funnel">
      {bars.map((b) => (
        <li key={b.label} title={`${b.label}: ${b.count} of ${total}`}>
          {b.onPick && b.count > 0 ? <button type="button" class="link funnel-label" onClick={b.onPick}>{b.label}</button> : <span class="funnel-label">{b.label}</span>}
          <span class="track"><span style={{ width: `${total ? (b.count / total) * 100 : 0}%` }} /></span>
          <b>{b.count.toLocaleString("en-GB")}</b>
          <span class="soft">{percent(b.count, total)}%</span>
        </li>
      ))}
    </ul>
  );
}

/** The funnel squeezed into a table cell. */
export function MiniFunnel({ s, sms }: { s: Stats; sms: boolean }) {
  const steps: [string, number][] = [...(sms ? [] : [["sent", s.sent], ["opened", s.opened]] as [string, number][]), ["clicked", s.clicked], ["submitted data", s.submitted_data]];
  const text = steps.map(([l, n]) => `${n} ${l}`).join(", ");
  return <span class="mini" role="img" aria-label={`${text}, of ${s.total}`} title={text}>{steps.map(([l, n]) => <span key={l}><i style={{ height: `${s.total ? Math.max((n / s.total) * 100, n ? 6 : 0) : 0}%` }} /></span>)}</span>;
}

const LANES: [string, string][] = [["Email Sent", "Sent"], ["Email Opened", "Opened"], ["Clicked Link", "Clicked"], ["Clicked Attachment", "Attachment"], ["Submitted Data", "Submitted"], ["Email Reported", "Reported"], ["Error Sending Email", "Failed"]];
const HOUR = 3_600_000;
const RANGES: [string, (from: number, to: number) => [number, number]][] = [
  ["All", (a, b) => [a, b]], ["First hour", (a) => [a, a + HOUR]], ["First day", (a) => [a, a + 24 * HOUR]], ["Last day", (a, b) => [Math.max(a, b - 24 * HOUR), b]],
];

/** One lane per kind of event, a mark per event, on a shared time axis. */
export function EventLanes({ events }: { events: Event[] }) {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(800);
  const [range, setRange] = useState(0);
  const [hover, setHover] = useState<{ x: number; y: number; e: Event }>();
  useEffect(() => {
    const o = new ResizeObserver(([e]) => setWidth(Math.max(320, e!.contentRect.width)));
    o.observe(box.current!);
    return () => o.disconnect();
  }, []);
  const lanes = LANES.map(([message, label]) => ({ label, events: events.filter((e) => e.message === message) })).filter((l) => l.events.length);
  const times = lanes.flatMap((l) => l.events.map((e) => Date.parse(e.time)));
  if (!times.length) return <div ref={box}><p class="none">No events yet. They appear here as recipients react.</p></div>;
  const span = times.reduce(([a, b], t) => [Math.min(a, t), Math.max(b, t)] as [number, number], [Infinity, -Infinity] as [number, number]);
  let [from, to] = RANGES[range]![1](...span);
  if (to - from < 60_000) [from, to] = [from - 30_000, to + 30_000];
  const LEFT = 84, RIGHT = 14, ROW = 26, top = 6;
  const x = (t: number) => LEFT + ((t - from) / (to - from)) * (width - LEFT - RIGHT);
  const height = top + lanes.length * ROW + 26;
  const count = Math.max(2, Math.min(7, Math.floor((width - LEFT) / 130)));
  const ticks = Array.from({ length: count }, (_, i) => from + ((to - from) * i) / (count - 1));
  const long = to - from > 36 * HOUR;
  const tick = new Intl.DateTimeFormat("en-GB", long ? { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" } : { hour: "2-digit", minute: "2-digit", ...(to - from < 10 * 60_000 ? { second: "2-digit" } : {}) });
  const find = (ev: PointerEvent) => {
    const r = (ev.currentTarget as Element).getBoundingClientRect();
    const px = ev.clientX - r.left;
    const i = Math.floor((ev.clientY - r.top - top) / ROW);
    let best: Event | undefined, d = 14;
    for (const e of lanes[i]?.events ?? []) {
      const dist = Math.abs(x(Date.parse(e.time)) - px);
      if (dist < d) [best, d] = [e, dist];
    }
    setHover(best && { x: x(Date.parse(best.time)), y: top + i * ROW, e: best });
  };
  return (
    <div class="lanes" ref={box}>
      <div class="segments" role="group" aria-label="Time range">{RANGES.map(([l], i) => <button key={l} type="button" aria-pressed={i === range} onClick={() => setRange(i)}>{l}</button>)}</div>
      <svg width={width} height={height} role="img" aria-label={`Events over time: ${lanes.map((l) => `${l.events.length} ${l.label.toLowerCase()}`).join(", ")}`} onPointerMove={find} onPointerLeave={() => setHover(undefined)}>
        {ticks.map((t, i) => <g key={i}><line x1={x(t)} x2={x(t)} y1={top} y2={height - 22} class="grid" /><text x={x(t)} y={height - 6} text-anchor={i === 0 ? "start" : i === count - 1 ? "end" : "middle"}>{tick.format(t)}</text></g>)}
        {lanes.map((l, i) => (
          <g key={l.label} transform={`translate(0 ${top + i * ROW})`}>
            <text class="lane" x="0" y={ROW / 2 + 4}>{l.label}</text>
            <path class="marks" d={l.events.map((e) => Date.parse(e.time)).filter((t) => t >= from && t <= to).map((t) => `M${x(t).toFixed(1)} 5v${ROW - 10}`).join("")} />
          </g>
        ))}
        {hover && <circle cx={hover.x} cy={hover.y + ROW / 2} r="5" class="focus" />}
      </svg>
      {hover && <div class="tip" style={{ left: `${Math.min(Math.max(hover.x, 120), width - 120)}px`, top: `${hover.y + 36}px` }}><b>{hover.e.message}</b><span class="mono">{hover.e.email}</span><span>{fmtSeconds(hover.e.time)}</span></div>}
    </div>
  );
}
