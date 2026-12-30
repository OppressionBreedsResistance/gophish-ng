import { type ComponentType } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { UAParser } from "ua-parser-js";
import { api } from "../api.ts";
import { CampaignEdit, ResumeDialog } from "../components/campaign-edit.tsx";
import { type Bar, EventLanes, Funnel } from "../components/charts.tsx";
import { ConfigView } from "../components/config-view.tsx";
import { toCsv } from "../csv.ts";
import { AskReadCode, ExportEvents, type Reader, useReader } from "../components/read-code.tsx";
import { RemoveDataDialog } from "../components/remove-data.tsx";
import { type Change, diffConfig } from "../diff.ts";
import { download, fmtDate, fmtSeconds, matches, plural, useLoad } from "../lib.ts";
import { type Details, detailsOf, exportEvents, hasPasswords, isPasswordOf, NOT_SAVED, type Passwords, sealedIds, withPasswords } from "../passwords.ts";
import type { CampaignResults, ConfigHistory, Event, Result } from "../types.ts";
import { Badge, Button, confirm, Dialog, Email, Head, Notice, Ready, SubHead, Table, Tabs, Text, toast } from "../ui.tsx";
import { deleteCampaign } from "./campaigns.tsx";

type Tab = "results" | "configuration" | "edit";
const tabFromHash = (): Tab => (location.hash === "#configuration" ? "configuration" : location.hash === "#edit" ? "edit" : "results");

export default function Campaign({ id }: { id: number }) {
  const load = useLoad(async () => {
    const [results, config] = await Promise.all([api.campaigns.results(id), api.campaigns.config(id)]);
    document.title = `${results.name} · gophish-ng`;
    return { results, config, at: new Date() };
  });
  const [tab, setTabState] = useState(tabFromHash);
  const setTab = (t: Tab) => { setTabState(t); history.replaceState(null, "", location.pathname + location.search + (t === "results" ? "" : `#${t}`)); if (t === "edit") setEditing(true); };
  // The form stays in place once opened, so that looking at another tab doesn't lose the changes.
  const [editing, setEditing] = useState(tab === "edit");
  const [unsaved, setUnsaved] = useState(false);
  const [resuming, setResuming] = useState(false);
  const [removing, setRemoving] = useState(false);
  const reader = useReader(id);
  const status = load.data?.results.status;
  const live = status !== undefined && status !== "Completed";
  useEffect(() => {
    // Editing loads its own data; refreshing underneath would be confusing.
    if (!live || tab === "edit") return;
    const t = setInterval(() => { if (!document.hidden) void load.reload(); }, 60_000);
    return () => clearInterval(t);
  }, [live, tab]);

  return (
    <Ready load={load}>{({ results: c, config, at }) => {
      const people = c.results ?? [];
      const removed = c.personal_data_removed;
      // Changes only matter for a campaign that can run again.
      const shown = removed && tab === "edit" ? "results" : tab;
      const complete = async () => {
        const waiting = config.queue.waiting + config.queue.in_flight;
        if (await confirm({
          title: `Complete “${c.name}”?`, action: "Complete campaign", run: () => api.campaigns.complete(id),
          body: <><p>The links stop working and nothing more is recorded. You can resume the campaign later.</p>{waiting > 0 && <Notice level="warn">{plural(waiting, "email has", "emails have")} not been sent yet and won't be.</Notice>}</>,
        })) { toast("Campaign completed"); await load.reload(); }
      };
      const remove = async () => { if (await deleteCampaign(id, c.name, people.length)) location.assign("/campaigns"); };
      return (
        <>
          <Head title={c.name} back={{ href: "/campaigns", label: "Campaigns" }}
            meta={<><Badge status={c.status} /><span>{plural(people.length, "recipient")}</span>{live && <span>Updated {at.toLocaleTimeString("en-GB")}</span>}</>}
            actions={<>
              {live && <Button icon="refresh" onClick={load.reload}>Refresh</Button>}
              {live ? <Button icon="stop" onClick={() => void complete()}>Complete</Button> : !removed && <Button kind="primary" icon="play" onClick={() => setResuming(true)}>Resume</Button>}
              {!live && !removed && <Button icon="userX" onClick={() => setRemoving(true)}>Remove personal data</Button>}
              <Button icon="copy" href={`/campaigns/new?copy=${id}`}>Copy</Button>
              <Button kind="danger" icon="trash" onClick={() => void remove()}>Delete</Button>
            </>} />
          <Tabs value={shown} onValue={setTab} tabs={[{ key: "results", label: "Results" }, { key: "configuration", label: "Configuration" }, ...(removed ? [] : [{ key: "edit" as const, label: unsaved ? <>Edit<span class="dot" title="Unsaved changes" /><span class="sr"> (unsaved changes)</span></> : "Edit" }])]} />
          {shown === "results" && <Results c={c} config={config} reader={reader} reload={load.reload} />}
          {shown === "configuration" && <Configuration history={config} onEdit={removed ? undefined : () => setTab("edit")} />}
          {editing && !removed && <div class="tab-body" hidden={tab !== "edit"}><CampaignEdit key={config.revisions.at(-1)?.id ?? 0} id={id} history={config} people={people} onDirty={setUnsaved} onResume={() => setResuming(true)} onSaved={async () => { await load.reload(); setTab("configuration"); }} /></div>}
          {resuming && <ResumeDialog id={id} history={config} unsaved={unsaved} onClose={() => setResuming(false)} onDone={async () => { setResuming(false); await load.reload(); }} />}
          {removing && <RemoveDataDialog id={id} name={c.name} onClose={() => setRemoving(false)} onDone={async () => { setRemoving(false); await load.reload(); }} />}
        </>
      );
    }}</Ready>
  );
}

const REACHED = ["Email Sent", "Email Opened", "Clicked Link", "Submitted Data"];

/** The groups of people the table can be narrowed to, by their name in the address. */
type Show = "" | "opened" | "clicked" | "submitted" | "waiting" | "unsent" | "failed" | "attachment" | "reported";
const STEP: Partial<Record<Show, string>> = { opened: "Email Opened", clicked: "Clicked Link", submitted: "Submitted Data" };

function Results({ c, config, reader, reload }: { c: CampaignResults; config: ConfigHistory; reader: Reader; reload: () => Promise<void> }) {
  const [exporting, setExporting] = useState(false);
  const sms = config.current.campaign_type === "sms";
  const people = c.results ?? [];
  const left = new Set(config.queue.not_queued);
  const isWaiting = (r: Result) => !left.has(r.id) && ["Scheduled", "Sending", "Retrying"].includes(r.status);
  const table = useRef<HTMLDivElement>(null);
  const events = c.timeline ?? [];
  const params = new URLSearchParams(location.search);
  const [show, setShow] = useState((params.get("show") ?? "") as Show);
  const [q, setQ] = useState(params.get("q") ?? "");
  useEffect(() => {
    const p = new URLSearchParams({ ...(show && { show }), ...(q.trim() && { q: q.trim() }) }).toString();
    history.replaceState(null, "", location.pathname + (p && `?${p}`) + location.hash);
  }, [show, q]);
  const removed = c.personal_data_removed;
  const pick = (s: Show) => { setShow(s); setQ(""); table.current!.scrollIntoView({ block: "start" }); };
  const at = (step: number) => people.filter((r) => REACHED.indexOf(r.status) >= step).length;
  const failed = people.filter((r) => r.status === "Error").length;
  const waiting = people.filter(isWaiting).length;
  const files = people.some((r) => r.attachment_opened) || !!config.current.template?.attachments.length;
  const bars: Bar[] = [
    ...(sms ? [] : [{ label: "Sent", count: at(0) }, { label: "Opened", count: at(1), onPick: () => pick("opened") }]),
    { label: "Clicked", count: at(2), onPick: () => pick("clicked") }, { label: "Submitted data", count: at(3), onPick: () => pick("submitted") },
    ...(people.some((r) => r.attachment_opened) ? [{ label: "Ran attachment", count: people.filter((r) => r.attachment_opened).length, onPick: () => pick("attachment") }] : []),
    { label: "Reported", count: people.filter((r) => r.reported).length, onPick: () => pick("reported") },
  ];
  const match = (r: Result): boolean => {
    switch (show) {
      case "": return true;
      case "reported": return r.reported;
      case "attachment": return r.attachment_opened;
      case "waiting": return isWaiting(r);
      case "unsent": return left.has(r.id);
      case "failed": return r.status === "Error";
      default: return REACHED.indexOf(r.status) >= REACHED.indexOf(STEP[show] ?? "");
    }
  };
  const text = (r: Result) => `${r.email} ${r.first_name} ${r.last_name} ${r.position} ${r.phone} ${r.id}`;
  const chosen = people.filter(match);
  const listed = chosen.filter((r) => matches(text(r), q));
  const narrowed = show !== "" || q.trim() !== "";
  const csv = (what: string, rows: object[]) => download(toCsv(rows), `${c.name} - ${what}${narrowed ? ` (${listed.length} people)` : ""}.csv`);
  const emails = new Set(listed.map((r) => r.email));
  const theirs = narrowed ? events.filter((e) => emails.has(e.email)) : events;
  const smsList = async () => { const f = await api.campaigns.smsExport(c.id); download(f.blob, f.name); };
  const report = async (r: Result) => {
    if (await confirm({ title: "Mark as reported?", action: "Mark as reported", run: () => api.campaigns.report(c.id, r.id), body: <p>Use this when <span class="mono">{r.email}</span> reported the message some other way, for example by phone.</p> })) await reload();
  };
  return (
    <>
      <div class="columns">
        <section class="panel">
          <h2>How far recipients got</h2>
          <Funnel bars={removed ? bars.map(({ label, count }) => ({ label, count })) : bars} total={people.length} />
          {!removed && (failed > 0 || (!sms && (waiting > 0 || left.size > 0))) && <p class="links">{!sms && waiting > 0 && <button type="button" class="link" onClick={() => pick("waiting")}>{plural(waiting, "email")} waiting to be sent</button>}{left.size > 0 && !sms && <button type="button" class="link" onClick={() => pick("unsent")}>{plural(left.size, "person", "people")} left out</button>}{failed > 0 && <button type="button" class="link" onClick={() => pick("failed")}>{plural(failed, "email")} failed</button>}</p>}
        </section>
        {!removed && <section class="panel"><h2>When it happened</h2><EventLanes events={events} /></section>}
      </div>
      {removed ? <Notice level="info">The personal data of this campaign was removed on {fmtDate(removed)}. What remains is how many people did what.</Notice> : <>
      <MapSection people={people} />
      <div ref={table}><SubHead title="Recipients" actions={<>
        {(sms || people.some((r) => r.phone)) && <Button kind={sms ? "primary" : "plain"} icon="message" onClick={smsList}>Export SMS list</Button>}
        <Button icon="download" disabled={!listed.length} onClick={() => csv("Results", listed)}>{narrowed ? `Export these ${listed.length.toLocaleString("en-GB")}` : "Export results"}</Button>
        <Button icon="download" disabled={!listed.length} onClick={() => (hasPasswords(theirs) ? setExporting(true) : csv("Events", theirs))}>{narrowed ? "Export their events" : "Export events"}</Button>
      </>} /></div>
      {exporting && <ExportEvents missing={(read) => sealedIds(theirs, read).length} reader={reader} run={(read, include) => csv("Events", exportEvents(theirs, read, include))} onClose={() => setExporting(false)} />}
      <Table rows={chosen} id={(r) => r.id} search={text} query={[q, setQ]} placeholder="Search people" sort={["email", 1]}
        filters={<select aria-label="Show" value={show} onChange={(e) => setShow(e.currentTarget.value as Show)}>
          <option value="">Everyone</option>
          {!sms && <><option value="opened">Opened</option><option value="waiting">Waiting to be sent</option>{(left.size > 0 || show === "unsent") && <option value="unsent">Not sent, not queued</option>}<option value="failed">Sending failed</option></>}
          <option value="clicked">Clicked</option><option value="submitted">Submitted data</option>{(files || show === "attachment") && <option value="attachment">Ran attachment</option>}<option value="reported">Reported</option>
        </select>}
        detail={(r) => <PersonEvents r={r} events={events} reader={reader} sms={sms} queued={!left.has(r.id)} />}
        columns={[
          { key: "status", title: "Status", class: "nowrap", sort: (r) => (r.status === "Error" ? -1 : REACHED.indexOf(r.status) + 1), cell: (r) => (sms && r.status === "Scheduled" ? <span class="soft">No reaction yet</span> : <Badge status={left.has(r.id) ? "Not queued" : r.status} />) },
          { key: "email", title: "Email address", sort: (r) => r.email, cell: (r) => <Email address={r.email} /> },
          { key: "name", title: "Name", sort: (r) => `${r.last_name} ${r.first_name}`, class: "nowrap", cell: (r) => `${r.first_name} ${r.last_name}` },
          { key: "position", title: "Position", sort: (r) => r.position, cell: (r) => r.position },
          ...(sms ? [{ key: "phone", title: "Phone", cell: (r: Result) => <span class="nowrap">{r.phone}</span> }] : []),
          ...(files ? [{ key: "attachment", title: "Attachment", sort: (r: Result) => Number(r.attachment_opened), cell: (r: Result) => (r.attachment_opened ? "Ran" : "") }] : []),
          { key: "reported", title: "Reported", class: "nowrap", sort: (r) => Number(r.reported), cell: (r) => (r.reported ? "Yes" : <Button kind="quiet" icon="flag" label={`Mark ${r.email} as reported`} onClick={() => void report(r)} />) },
        ]} />
      </>}
    </>
  );
}

function MapSection({ people }: { people: Result[] }) {
  const [WorldMap, setMap] = useState<{ C: ComponentType<{ results: Result[] }> }>();
  const on = localStorage.getItem("gophish.use_map") === "true";
  useEffect(() => { if (on) void import("../components/world-map.tsx").then((m) => setMap({ C: m.default })); }, []);
  return on && WorldMap ? <section class="panel"><h2>Where clicks came from</h2><WorldMap.C results={people} /></section> : null;
}

const HIDDEN = ["rid", "keyname", "__original_url"];

function device(ua: string): string {
  const { os, browser, device: d } = UAParser(ua);
  const parts = [[d.vendor, d.model], [os.name, os.version], [browser.name, browser.version]].map((p) => p.filter(Boolean).join(" ")).filter(Boolean);
  return parts.join(", ") || "Unknown device";
}

function PersonEvents({ r, events, reader, sms, queued }: { r: Result; events: Event[]; reader: Reader; sms: boolean; queued: boolean }) {
  const [replay, setReplay] = useState<Details>();
  const [asking, setAsking] = useState<{ id: string; then: (read: Passwords) => void }>();
  /** Goes on with the passwords of a submission, after asking for the read code if needed. */
  const unlock = async (d: Details, then: (read: Passwords) => void) => {
    const id = d.sealed?.key ? d.sealed.id : "";
    const read = id && !reader.passwords[id] ? await reader.read() : reader.passwords;
    if (id && !read[id]) setAsking({ id, then });
    else then(read);
  };
  const own = events.filter((e) => e.email === r.email);
  return (
    <div class="stack">
      <div class="soft">Recipient ID <span class="mono">{r.id}</span>{r.ip && <>, last address <span class="mono">{r.ip}</span></>}{r.phone && !sms && <>, phone {r.phone}</>}</div>
      <ul class="events">
        {own.map((e, i) => {
          const d = detailsOf(e);
          const ua = d.browser?.["user-agent"];
          return (
            <li key={i} class={d.error ? "bad" : ""}>
              <b>{e.message}</b><span class="when">{fmtSeconds(e.time)}</span>
              {ua && <div class="soft" title={ua}>{device(ua)}{d.browser?.address && <>, <span class="mono">{d.browser.address}</span></>}</div>}
              {d.error && <div class="mono break">{d.error}</div>}
              {e.message === "Submitted Data" && (
                <>
                  <Fields d={d} read={reader.passwords} unlock={(then) => unlock(d, then)} />
                  <Button icon="play" onClick={() => unlock(d, (read) => setReplay(withPasswords(d, read)))}>Replay submitted data</Button>
                </>
              )}
            </li>
          );
        })}
        {!sms && !queued && <li>Not in the queue. Send to the people left out from the Edit tab.</li>}
        {!sms && queued && ["Scheduled", "Retrying"].includes(r.status) && <li>{r.status === "Retrying" ? "Next attempt" : "Planned for"} {fmtDate(r.send_date)}</li>}
        {!own.length && (sms || r.status !== "Scheduled") && <li>Nothing recorded yet</li>}
      </ul>
      {asking && <AskReadCode ids={[asking.id]} reader={reader} onRead={(read) => { setAsking(undefined); asking.then(read); }} onClose={() => setAsking(undefined)} />}
      {replay && <ReplayDialog details={replay} onClose={() => setReplay(undefined)} />}
    </div>
  );
}

/** Submitted values. Passwords stay hidden until asked for, because results are often shown to others. */
function Fields({ d, read, unlock }: { d: Details; read: Passwords; unlock: (then: () => void) => Promise<void> }) {
  const [show, setShow] = useState(false);
  const fields = Object.entries(withPasswords(d, read).payload ?? {}).filter(([k]) => !HIDDEN.includes(k)).map(([k, v]) => [k, [v].flat().join(", ")] as const);
  if (!fields.length) return null;
  const lost = !!d.sealed && !d.sealed.key;
  const hides = (k: string, v: string) => isPasswordOf(d, k) && !!v && !(lost && v === NOT_SAVED);
  return (
    <>
      <table class="payload"><tbody>{fields.map(([k, v]) => <tr key={k}><td>{k}</td><td class="mono">{hides(k, v) && !show ? <span title="Hidden">••••••••</span> : v}</td></tr>)}</tbody></table>
      {lost && <p class="soft">What may be a password is only saved if the landing page is set to save passwords and you have a read code.</p>}
      {fields.some(([k, v]) => hides(k, v)) && <Button icon="eye" onClick={() => (show ? setShow(false) : unlock(() => setShow(true)))}>{show ? "Hide passwords" : "Show passwords"}</Button>}{" "}
    </>
  );
}

function ReplayDialog({ details, onClose }: { details: Details; onClose: () => void }) {
  const payload = details.payload ?? {};
  const [url, setUrl] = useState([payload.__original_url].flat()[0] ?? "");
  const valid = /^https?:\/\/./i.test(url);
  const submit = () => {
    const form = Object.assign(document.createElement("form"), { method: "POST", action: url, target: "_blank" });
    for (const [name, values] of Object.entries(payload)) {
      if (HIDDEN.includes(name)) continue;
      for (const value of [values].flat()) if (value !== NOT_SAVED) form.append(Object.assign(document.createElement("input"), { type: "hidden", name, value }));
    }
    document.body.append(form);
    form.submit();
    form.remove();
    onClose();
  };
  return (
    <Dialog title="Replay submitted data" onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button kind="primary" disabled={!valid} onClick={submit}>Open and submit</Button></>}>
      <p>Opens a new tab and sends the captured form fields to this address.</p>
      <Text label="Address" type="url" mono value={url} onValue={setUrl} placeholder="https://example.com/login" />
    </Dialog>
  );
}

const ACTIONS = { launched: "Launched", edited: "Edited", resumed: "Resumed" };

function Configuration({ history, onEdit }: { history: ConfigHistory; onEdit?: () => void }) {
  const revisions = history.revisions;
  const [pick, setPick] = useState(-1);
  const last = revisions.at(-1);
  const drift = last ? diffConfig(last.config, history.current) : [];
  const shown = pick === -1 ? history.current : revisions[pick]!.config;
  const changes = pick > 0 ? diffConfig(revisions[pick - 1]!.config, shown) : [];
  return (
    <>
      {!last && <Notice level="info">This campaign was launched before gophish-ng started recording configurations. Below is its current state. If the template, page or sending profile were changed since, that can't be told apart.</Notice>}
      {last && (
        <div class="revisions" role="group" aria-label="Version of the configuration">
          <button type="button" aria-pressed={pick === -1} onClick={() => setPick(-1)}><b>{history.status === "Completed" ? "Latest" : "In use now"}</b><span>{drift.length ? "Changed after launch" : "Same as the last version"}</span></button>
          {revisions.map((r, i) => <button key={r.id} type="button" aria-pressed={pick === i} onClick={() => setPick(i)}><b>{ACTIONS[r.action]}</b><span>{fmtDate(r.created_date)}</span></button>).reverse()}
        </div>
      )}
      {pick === -1 && drift.length > 0 && (
        <section class="panel stack">
          <Notice level="warn">The template, page or sending profile was edited or deleted after this campaign was {last!.action}. People who already got the email saw the earlier version.</Notice>
          <Changes list={drift} />
        </section>
      )}
      {changes.length > 0 && <section class="panel"><h2>What changed</h2><Changes list={changes} /></section>}
      <ConfigView config={shown} onEdit={pick === -1 ? onEdit : undefined} />
    </>
  );
}

export function Changes({ list }: { list: Change[] }) {
  return <div class="scroll"><table class="changes"><thead><tr><th>Setting</th><th>Before</th><th>After</th></tr></thead><tbody>{list.map((c) => <tr key={c.label}><td>{c.label}</td><td>{c.before || "–"}</td><td>{c.after || "–"}</td></tr>)}</tbody></table></div>;
}
