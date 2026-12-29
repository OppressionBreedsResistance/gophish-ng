import { useEffect, useState } from "preact/hooks";
import { api, boot } from "../api.ts";
import { byName, options, pageConfig, profileConfig, templateConfig } from "../configs.ts";
import { fmtDate, hasDate, pace, plural, toLocalInput, useLoad, useUnsaved } from "../lib.ts";
import { preflight } from "../preflight.ts";
import type { CampaignConfig, ConfigHistory, GroupSummary, Page, Profile, Result, Template } from "../types.ts";
import { Button, Check, confirm, Dialog, Field, Loading, Notice, Pick, Ready, Text, toast } from "../ui.tsx";
import { PeopleDialog, usePeople } from "./people.tsx";

interface Material { templates: Template[]; pages: Page[]; profiles: Profile[]; groups: GroupSummary[] }
type EditProps = { id: number; history: ConfigHistory; people: Result[]; onDirty: (dirty: boolean) => void; onSaved: () => Promise<void>; onResume: () => void };

/** Changes a campaign that has already been launched. */
export function CampaignEdit(props: EditProps) {
  const material = useLoad(async (): Promise<Material> => {
    const [templates, pages, profiles, groups] = await Promise.all([api.templates.list(), api.pages.list(), api.profiles.list(), api.groups.summary()]);
    return { templates, pages, profiles, groups };
  });
  return <Ready load={material}>{(m) => <EditForm {...props} m={m} />}</Ready>;
}

const inputDate = (s: string) => (hasDate(s) ? toLocalInput(new Date(s)) : "");

function EditForm({ id, history, people, m, onDirty, onSaved, onResume }: EditProps & { m: Material }) {
  const c = history.current;
  const q = history.queue;
  const sms = c.campaign_type === "sms";
  const completed = history.status === "Completed";
  const queued = history.status === "Queued";
  // Kept from when the form was opened, so that a refresh in the background doesn't look like an edit.
  const [initial] = useState(() => ({
    name: c.name, url: c.url, template: c.template?.name ?? "", page: c.page?.name ?? "", profile: c.smtp?.name ?? "",
    launch: inputDate(c.launch_date), end: inputDate(c.send_by_date), groups: [] as string[], retry: false, unsent: false, respread: false,
  }));
  const [d, setD] = useState(initial);
  const [showing, setShowing] = useState(false);
  const set = (p: Partial<typeof d>) => setD({ ...d, ...p });
  const changed = (k: keyof typeof d) => JSON.stringify(d[k]) !== JSON.stringify(initial[k]);
  const dirty = (Object.keys(d) as (keyof typeof d)[]).some(changed);
  useUnsaved(dirty);
  useEffect(() => { onDirty(dirty); return () => onDirty(false); }, [dirty]);
  const iso = (v: string) => (v ? new Date(v).toISOString() : "0001-01-01T00:00:00Z");

  // Who gets an email because of this change.
  const picked = usePeople(m.groups, d.groups);
  const already = new Set(people.map((p) => p.email));
  const added = completed ? [] : picked.people.filter((p) => !already.has(p.email));
  const left = people.filter((r) => q.not_queued.includes(r.id));
  const failed = people.filter((r) => r.status === "Error");
  const receivers = [...(d.unsent && !completed ? left : []), ...(d.retry && !completed ? failed : []), ...added];
  const sends = !sms && receivers.length > 0;

  const template = byName(m.templates, d.template);
  const page = byName(m.pages, d.page);
  const profile = byName(m.profiles, d.profile);
  const next: CampaignConfig = {
    ...c, name: d.name, url: d.url.trim(), launch_date: "", send_by_date: "",
    // Older campaigns don't know their groups; that is no reason for a warning.
    groups: [{ name: "", num_targets: 0 }],
    template: sms ? undefined : template ? templateConfig(template) : c.template, page: page ? pageConfig(page) : c.page, smtp: sms ? undefined : profile ? profileConfig(profile) : c.smtp,
  };
  const findings = receivers.length ? preflight(next, receivers, new Date(), !!boot.readCode).filter((f) => f.level !== "info") : [];
  const now = Date.now();
  const start = Math.max(now, queued && d.launch ? Date.parse(d.launch) : 0);
  const end = d.end ? Date.parse(d.end) : 0;
  const speed = end > start ? `Spread until ${fmtDate(new Date(end).toISOString())}. ${pace(start, end, receivers.length)}` : "As fast as possible";

  const send = () => api.campaigns.update(id, {
    ...(changed("name") && { name: d.name.trim() }), ...(changed("url") && { url: d.url.trim() }),
    ...(changed("template") && { template: { name: d.template } }), ...(changed("page") && { page: { name: d.page } }), ...(changed("profile") && { smtp: { name: d.profile } }),
    ...(queued && changed("launch") && { launch_date: iso(d.launch) }),
    ...(!completed && !sms && (changed("end") || d.respread) && { send_by_date: iso(d.end) }),
    ...(!completed && { ...(d.groups.length && { add_groups: d.groups.map((name) => ({ name })) }), ...(d.retry && { retry_failed: true }), ...(d.unsent && { send_unsent: true }) }),
  });
  const action = sends ? `Save and send to ${plural(receivers.length, "person", "people")}` : "Save changes";
  const save = async () => {
    const reached = sms ? people.length : q.reached;
    const newPage = changed("page") && reached > 0;
    if (receivers.length || newPage) {
      const ok = await confirm({
        title: sends ? `Send to ${plural(receivers.length, "more person", "more people")}?` : receivers.length ? `Add ${plural(receivers.length, "person", "people")}?` : "Change the page for everyone?",
        action, run: send,
        body: (
          <>
            {receivers.length > 0 && (
              <dl class="facts">
                {added.length > 0 && <><dt>New people</dt><dd>{added.length.toLocaleString("en-GB")}, from {d.groups.join(", ")}</dd></>}
                {d.unsent && left.length > 0 && <><dt>Left out before</dt><dd>{left.length.toLocaleString("en-GB")}</dd></>}
                {d.retry && failed.length > 0 && <><dt>Failed before</dt><dd>{failed.length.toLocaleString("en-GB")}</dd></>}
                {sends && <><dt>Recipients see</dt><dd class="mono break">{next.template?.envelope_sender || next.smtp?.from_address}</dd><dt>Subject</dt><dd>{next.template?.subject || "–"}</dd></>}
                <dt>Link</dt><dd class="mono break">{next.url}</dd>
                {sends && <><dt>Start</dt><dd>{start > now ? fmtDate(new Date(start).toISOString()) : "Within a minute"}</dd><dt>Pace</dt><dd>{speed}</dd></>}
              </dl>
            )}
            {sms && receivers.length > 0 && <p>They get tracked links. No messages are sent: export the list again and send them yourself.</p>}
            {findings.map((f) => <Notice key={f.text} level={f.level}>{f.text}</Notice>)}
            {newPage && <p>Links that {plural(reached, "person", "people")} already got will open “{d.page}” from now on.</p>}
          </>
        ),
      });
      if (!ok) return;
    } else await send();
    toast("Changes saved");
    await onSaved();
  };
  const forWaiting = q.waiting ? `Applies to the ${plural(q.waiting, "email")} still waiting. Messages already sent stay as they are.` : "No emails are waiting, so this only matters for people you add or send to later.";
  return (
    <>
      {completed && <Notice level="info">This campaign is completed. Changes are saved now and take effect when you <button type="button" class="link" onClick={onResume}>resume it</button>. To change its schedule or add people, resume it first.</Notice>}
      {!sms && !completed && (
        <div class="numbers">
          <div><b>{q.reached}</b><span>Already sent</span></div><div><b>{q.in_flight}</b><span>Being sent right now</span></div>
          <div><b>{q.waiting}</b><span>Waiting, can be changed</span></div>
          {q.unsent > 0 && <div><b>{q.unsent}</b><span>Not sent, not queued</span></div>}
          <div><b>{q.failed}</b><span>Failed</span></div>
        </div>
      )}
      <div class="columns">
        <section class="panel form">
          <h2>Takes effect for everyone</h2>
          <Text label="Campaign name" value={d.name} onValue={(name) => set({ name })} />
          <Pick label="Landing page" value={d.page} onValue={(v) => set({ page: v })} options={withCurrent(m.pages, d.page)} hint="Links that were already sent open the new page too." />
        </section>
        <section class="panel form">
          <h2>{sms ? "Link" : "Takes effect for emails not sent yet"}</h2>
          {!sms && <Pick label="Email template" value={d.template} onValue={(v) => set({ template: v })} options={withCurrent(m.templates, d.template)} hint={forWaiting} />}
          {!sms && <Pick label="Sending profile" value={d.profile} onValue={(v) => set({ profile: v })} options={withCurrent(m.profiles, d.profile)} />}
          <Text label="Link address (URL)" type="url" mono value={d.url} onValue={(url) => set({ url })} hint={sms ? "Used in the next SMS export. Links you already sent keep the old address." : "Links that were already sent keep the old address, so keep it working."} />
        </section>
        {!completed && !sms && (
          <section class="panel form">
            <h2>Sending</h2>
            {queued && <Text label="Start of sending" type="datetime-local" value={d.launch} onValue={(launch) => set({ launch })} />}
            <Text label="End of sending" type="datetime-local" value={d.end} onValue={(v) => set({ end: v })} hint={end && end <= start ? "This time has passed, so new emails go out as fast as possible." : "Spreads the waiting emails evenly until then. Empty means as fast as possible."} />
            {q.waiting > 0 && !changed("end") && <Check label="Spread the waiting emails again from now" checked={d.respread} onChange={(respread) => set({ respread })} />}
            {q.unsent > 0 && <Check label={`Send to the ${plural(q.unsent, "person", "people")} left out`} hint="The campaign was completed before their turn, and resumed without sending to them." checked={d.unsent} onChange={(unsent) => set({ unsent })} />}
            {q.failed > 0 && <Check label={`Try the ${plural(q.failed, "failed email")} again`} hint="Useful after fixing the sending profile or an address on the server." checked={d.retry} onChange={(retry) => set({ retry })} />}
          </section>
        )}
        {!completed && (
          <section class="panel stack">
            <h2>Add recipients</h2>
            {m.groups.length ? <Field label="Groups to add" hint="People who are already in this campaign are not added twice.">{(fid) => <div id={fid} class="group-list" style={{ maxHeight: "240px" }}>{options(m.groups).map(({ value: n, label }) => <label key={n}><input type="checkbox" checked={d.groups.includes(n)} onChange={() => set({ groups: d.groups.includes(n) ? d.groups.filter((x) => x !== n) : [...d.groups, n] })} /><span>{label}</span><span class="soft">{plural(byName(m.groups, n)!.num_targets, "person", "people")}</span></label>)}</div>}</Field> : <p class="soft">There are no groups yet.</p>}
            {picked.error && <Notice level="error">{picked.error}</Notice>}
            {!picked.ready && !picked.error && <Loading />}
            {d.groups.length > 0 && picked.ready && !added.length && <p>Everyone in {d.groups.length === 1 ? "this group" : "these groups"} is already in the campaign.</p>}
          </section>
        )}
      </div>
      {receivers.length > 0 && (
        <section class="panel stack">
          <h2>{sends ? `Saving sends the email to ${plural(receivers.length, "person", "people")}` : `Saving adds ${plural(receivers.length, "person", "people")}`}</h2>
          {findings.map((f) => <Notice key={f.text} level={f.level}>{f.text}</Notice>)}
          <div><Button icon="users" onClick={() => setShowing(true)}>Show everyone</Button></div>
        </section>
      )}
      <p class="soft">The type of campaign and whether the attachment is hosted can't be changed after launch. Copy the campaign to change them.</p>
      <div class="savebar"><span>{dirty ? "Unsaved changes" : ""}</span><Button disabled={!dirty} onClick={() => setD(initial)}>Undo changes</Button><Button kind="primary" disabled={!dirty || !picked.ready} onClick={save}>{action}</Button></div>
      {showing && <PeopleDialog people={receivers} onClose={() => setShowing(false)} />}
    </>
  );
}

/** Keeps the campaign's own value selectable when the object was deleted. */
function withCurrent(list: { name: string }[], current: string) {
  const all = options(list);
  return all.some((o) => o.value === current) ? all : [{ value: current, label: current || "–" }, ...all];
}

export function ResumeDialog({ id, history, unsaved, onClose, onDone }: { id: number; history: ConfigHistory; unsaved: boolean; onClose: () => void; onDone: () => Promise<void> }) {
  const { unsent, failed } = history.queue;
  const c = history.current;
  const sms = c.campaign_type === "sms";
  const [remaining, setRemaining] = useState(false);
  const [retry, setRetry] = useState(false);
  const planned = Date.parse(c.launch_date) > Date.now() ? c.launch_date : "";
  const start = planned ? Date.parse(planned) : Date.now();
  const spreadBefore = hasDate(c.send_by_date);
  const stillAhead = spreadBefore && Date.parse(c.send_by_date) > start;
  // The pace of before is kept. When its end has passed, someone has to choose.
  const [speed, setSpeed] = useState<"" | "fast" | "spread">(stillAhead ? "spread" : spreadBefore ? "" : "fast");
  const [end, setEnd] = useState(stillAhead ? inputDate(c.send_by_date) : "");
  const n = (remaining ? unsent : 0) + (retry ? failed : 0);
  const resume = async () => {
    if (n && speed === "spread" && !(Date.parse(end) > start)) throw new Error("Choose an end of sending in the future.");
    const r = await api.campaigns.resume(id, { send_remaining: remaining, retry_failed: retry, ...(n && speed === "spread" ? { send_by_date: new Date(end).toISOString() } : {}) });
    toast(r.data.queued ? `Campaign resumed, ${plural(r.data.queued, "email")} queued` : "Campaign resumed");
    await onDone();
  };
  return (
    <Dialog title="Resume the campaign" onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button kind="primary" icon="play" disabled={n > 0 && (!speed || (speed === "spread" && !end))} onClick={resume}>{n ? `Resume and send ${plural(n, "email")}` : "Resume"}</Button></>}>
      <p>The links work again, and new clicks and submitted data are added to the results.</p>
      {unsaved && <Notice level="warn">The changes on the Edit tab aren't saved. Resuming discards them, so save them first if you need them.</Notice>}
      {!sms && unsent > 0 && <Check label={`Send to the ${plural(unsent, "person", "people")} who didn't get the email`} hint="The campaign was completed before their turn." checked={remaining} onChange={setRemaining} />}
      {!sms && failed > 0 && <Check label={`Try the ${plural(failed, "failed email")} again`} checked={retry} onChange={setRetry} />}
      {n > 0 && planned && <Notice level="info">This campaign is scheduled, so sending starts on {fmtDate(planned)}. To start sooner, change the start on the Edit tab after resuming.</Notice>}
      {n > 0 && (
        <>
          {spreadBefore && !stillAhead && <p>These emails were to be spread until {fmtDate(c.send_by_date)}, which has passed. Choose how to send them now.</p>}
          <div class="choices" role="radiogroup" aria-label="Pace">
            <label class="choice"><input type="radio" name="resume-pace" checked={speed === "fast"} onChange={() => setSpeed("fast")} /><span><b>As fast as possible</b>Limited only by your mail server.</span></label>
            <label class="choice"><input type="radio" name="resume-pace" checked={speed === "spread"} onChange={() => { setSpeed("spread"); if (!end) setEnd(toLocalInput(new Date(start + 2 * 3_600_000))); }} /><span><b>Spread over time</b>Evenly until the time you choose.</span></label>
          </div>
          {speed === "spread" && <Text label="End of sending" type="datetime-local" value={end} onValue={setEnd} hint={end && pace(start, Date.parse(end), n)} />}
        </>
      )}
      {!sms && !unsent && !failed && <p class="soft">Everyone already got the email, so nothing will be sent.</p>}
    </Dialog>
  );
}
