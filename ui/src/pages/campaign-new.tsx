import { useMemo, useState } from "preact/hooks";
import { api, boot } from "../api.ts";
import { ConfigView, linkExample } from "../components/config-view.tsx";
import { PeopleDialog, usePeople } from "../components/people.tsx";
import { MailPreview, PagePreview } from "../components/preview.tsx";
import { TestEmailDialog } from "../components/test-email.tsx";
import { byName, options, pageConfig, profileConfig, templateConfig } from "../configs.ts";
import { type Draft, EMPTY, listDrafts, removeDraft, type SavedDraft, saveDraft } from "../drafts.ts";
import { fmtDate, pace, plural, toLocalInput, toastLater, useLoad } from "../lib.ts";
import { type Check as Finding, preflight, type Step } from "../preflight.ts";
import { checkPeople } from "../recipients.ts";
import type { CampaignConfig, GroupSummary, Page, Person, Profile, Template } from "../types.ts";
import { Button, Check, confirm, Field, Head, Icon, Loading, Notice, Pick, Ready, Tabs, Text, toast } from "../ui.tsx";

const STEPS: [Step | "review", string][] = [["basics", "Basics"], ["message", "Message"], ["recipients", "Recipients"], ["sending", "Sending"], ["review", "Check and launch"]];

interface Material { templates: Template[]; pages: Page[]; profiles: Profile[]; groups: GroupSummary[] }

async function loadAll() {
  const [templates, pages, profiles, groups] = await Promise.all([api.templates.list(), api.pages.list(), api.profiles.list(), api.groups.summary()]);
  const material: Material = { templates, pages, profiles, groups };
  const params = new URLSearchParams(location.search);
  const saved = listDrafts();
  const open = saved.find((s) => s.id === params.get("draft"));
  const copy = Number(params.get("copy"));
  let start: Omit<SavedDraft, "at"> = open ?? { id: Date.now().toString(36), draft: EMPTY };
  if (copy) {
    const { current: c } = await api.campaigns.config(copy);
    start = { ...start, copied: c.name, draft: { ...EMPTY, type: c.campaign_type === "sms" ? "sms" : "email", name: `Copy of ${c.name}`, url: c.url, template: c.template?.name ?? "", page: c.page?.name ?? "", profile: c.smtp?.name ?? "", host: c.host_attachment, groups: c.groups.map((g) => g.name) } };
  }
  // Things may have been deleted since.
  const has = (list: { name: string }[], name: string) => (byName(list, name) ? name : "");
  const d = start.draft;
  start = { ...start, draft: { ...d, template: has(templates, d.template), page: has(pages, d.page), profile: has(profiles, d.profile), groups: d.groups.filter((n) => byName(groups, n)) } };
  return { material, start, resumed: !!open, others: saved.filter((s) => s.id !== open?.id) };
}

export default function NewCampaign() {
  const load = useLoad(loadAll);
  return <Ready load={load}>{(d) => <Wizard {...d} />}</Ready>;
}

/** Offers the campaigns that were started but not launched. */
function Unfinished({ drafts }: { drafts: SavedDraft[] }) {
  const [list, setList] = useState(drafts);
  if (!list.length) return null;
  return (
    <section class="panel stack">
      <h2>Not launched yet</h2>
      <ul class="rows">
        {list.map((s) => (
          <li key={s.id}>
            <span><b>{s.draft.name || "Without a name"}</b><span class="soft">, last changed {fmtDate(new Date(s.at).toISOString())}{s.copied && `, copied from “${s.copied}”`}</span></span>
            <span class="actions"><Button href={`/campaigns/new?draft=${s.id}`}>Continue</Button><Button kind="quiet" icon="trash" label={`Discard ${s.draft.name || "the campaign without a name"}`} onClick={() => { removeDraft(s.id); setList(list.filter((x) => x !== s)); toast("Draft discarded", "ok", { label: "Undo", run: () => { saveDraft(s); setList((l) => [...l, s]); } }); }} /></span>
          </li>
        ))}
      </ul>
    </section>
  );
}

function Wizard({ material, start, resumed, others }: { material: Material; start: Omit<SavedDraft, "at">; resumed: boolean; others: SavedDraft[] }) {
  const { id: draftId, copied } = start;
  const [d, setD] = useState(start.draft);
  const [touched, setTouched] = useState(false);
  const [step, setStep] = useState<Step | "review">("basics");
  const [seen, setSeen] = useState<Set<string>>(new Set());
  const [dialog, setDialog] = useState<"test" | "people">();
  const set = (patch: Partial<Draft>) => {
    const n = { ...d, ...patch }; setD(n); setTouched(true);
    saveDraft({ id: draftId, copied, at: Date.now(), draft: n });
    // Reloading the page or coming back to it opens the same draft again.
    history.replaceState(null, "", `/campaigns/new?draft=${draftId}`);
  };
  // Set while something is changed from the check step, to offer the way back.
  const [checking, setChecking] = useState(false);
  const go = (s: Step | "review") => { setChecking(s !== "review" && (checking || step === "review")); setSeen(new Set([...seen, step])); setStep(s); scrollTo(0, 0); };
  const i = STEPS.findIndex(([s]) => s === step);
  const sms = d.type === "sms";
  const template = byName(material.templates, d.template);
  const page = byName(material.pages, d.page);
  const profile = byName(material.profiles, d.profile);
  const recipients = usePeople(material.groups, d.groups);
  const iso = (on: boolean, v: string) => (on && v ? new Date(v).toISOString() : "");

  const config: CampaignConfig = {
    name: d.name, campaign_type: d.type, url: d.url.trim(), host_attachment: !sms && d.host,
    launch_date: sms ? "" : iso(d.later, d.launch), send_by_date: sms ? "" : iso(d.spread, d.end),
    groups: d.groups.map((n) => ({ name: n, num_targets: byName(material.groups, n)?.num_targets ?? 0 })), recipients: recipients.people.length,
    template: !sms && template ? templateConfig(template) : undefined, page: page && pageConfig(page), smtp: !sms && profile ? profileConfig(profile) : undefined,
  };
  const findings = preflight(config, recipients.people, new Date(), !!boot.readCode);
  if (!recipients.ready) findings.splice(0, findings.length, ...findings.filter((f) => f.step !== "recipients"));
  if (d.later && !d.launch && !sms) findings.push({ level: "error", step: "sending", text: "Choose when sending starts." });
  if (d.spread && !d.end && !sms) findings.push({ level: "error", step: "sending", text: "Choose when sending ends." });
  const errors = findings.filter((f) => f.level === "error");
  const warnings = findings.filter((f) => f.level === "warn");

  const launch = async () => {
    const when = sms ? "The tracked links become active. No messages are sent: export the list and send it with your SMS tool."
      : config.launch_date ? `Sending starts on ${new Date(config.launch_date).toLocaleString("en-GB")}.` : "Sending starts right away.";
    let id = 0;
    const ok = await confirm({
      title: `Launch “${d.name}”?`, action: sms ? "Launch campaign" : `Launch to ${plural(recipients.people.length, "person", "people")}`, body: (
        <>
          <p>{when}</p>
          <dl class="facts">
            <dt>Groups</dt><dd>{d.groups.join(", ")}</dd>
            {!sms && <><dt>Recipients see</dt><dd class="mono break">{template?.envelope_sender || profile?.from_address}</dd><dt>Subject</dt><dd>{template?.subject || "–"}</dd></>}
            <dt>Link</dt><dd class="mono break">{config.url}</dd>
            {!sms && <><dt>Pace</dt><dd>{config.send_by_date ? `Spread until ${fmtDate(config.send_by_date)}` : "As fast as possible"}</dd></>}
          </dl>
          {warnings.length > 0 && <Notice level="warn">{plural(warnings.length, "warning")} from the check {warnings.length === 1 ? "is" : "are"} still open.</Notice>}
        </>
      ),
      run: async () => {
        // Time passes while the page is open, so the schedule is checked again.
        const late = preflight(config, recipients.people, new Date(), !!boot.readCode).find((f) => f.level === "error");
        if (late) throw new Error(late.text);
        id = (await api.campaigns.create({
          name: d.name.trim(), campaign_type: d.type, url: config.url, host_attachment: config.host_attachment, page: { name: d.page },
          template: { name: sms ? "" : d.template }, smtp: { name: sms ? "" : d.profile }, groups: d.groups.map((name) => ({ name })),
          ...(config.launch_date ? { launch_date: config.launch_date } : {}), ...(config.send_by_date ? { send_by_date: config.send_by_date } : {}),
        })).id;
      },
    });
    if (!ok) return;
    removeDraft(draftId);
    toastLater("Campaign launched");
    location.assign(`/campaigns/${id}`);
  };

  return (
    <>
      <Head title="New campaign" back={{ href: "/campaigns", label: "Campaigns" }} meta={copied && <span>Copied from “{copied}”</span>} actions={(d.name || d.url || d.template) && <Button href="/campaigns/new">Start a new one</Button>} />
      {!touched && !copied && !resumed && step === "basics" && <Unfinished drafts={others} />}
      <ol class="steps">
        {STEPS.map(([s, label], n) => {
          const problem = s !== "review" && seen.has(s) && errors.some((f) => f.step === s);
          const warned = s !== "review" && seen.has(s) && !problem && warnings.some((f) => f.step === s);
          const done = s !== "review" && seen.has(s) && !problem && !warned;
          return <li key={s} class={problem ? "problem" : warned ? "warned" : done ? "done" : ""}><button type="button" aria-current={s === step ? "step" : undefined} onClick={() => go(s)}><i>{done ? <Icon name="check" /> : problem || warned ? "!" : n + 1}</i>{label}{problem ? <span class="sr"> (needs fixing)</span> : warned && <span class="sr"> (has warnings)</span>}</button></li>;
        })}
      </ol>

      {step === "basics" && (
        <div class="panel form">
          <fieldset class="stack" style={{ border: 0, padding: 0, margin: 0 }}>
            <legend class="sr">Type of campaign</legend>
            <div class="choices">
              <label class="choice"><input type="radio" name="type" checked={!sms} onChange={() => set({ type: "email" })} /><span><b>Email</b>gophish sends the messages through your mail server.</span></label>
              <label class="choice"><input type="radio" name="type" checked={sms} onChange={() => set({ type: "sms" })} /><span><b>SMS</b>gophish creates the tracked links. You export them and send the messages yourself.</span></label>
            </div>
          </fieldset>
          <Text label="Campaign name" hint="Only you see it." value={d.name} onValue={(name) => set({ name })} autofocus />
        </div>
      )}

      {step === "message" && <MessageStep d={d} set={set} material={material} template={template} page={page} profile={profile} onTest={() => setDialog("test")} />}

      {step === "recipients" && <RecipientsStep d={d} set={set} groups={material.groups} loading={!recipients.ready} error={recipients.error} people={recipients.people} total={recipients.all.length} onShow={() => setDialog("people")} />}

      {step === "sending" && (
        <div class="panel form">
          {sms ? <Notice level="info">An SMS campaign has no schedule. Its links work from the moment you launch it, and you decide when to send the messages.</Notice> : (
            <>
              <div class="choices" role="radiogroup" aria-label="Start">
                <label class="choice"><input type="radio" name="start" checked={!d.later} onChange={() => set({ later: false })} /><span><b>Start right after launch</b>The first emails go out within a minute.</span></label>
                <label class="choice"><input type="radio" name="start" checked={d.later} onChange={() => set({ later: true, launch: d.launch || toLocalInput(new Date(Date.now() + 3_600_000)) })} /><span><b>Start later</b>Choose the date and time below.</span></label>
              </div>
              {d.later && <Text label="Start of sending" type="datetime-local" value={d.launch} onValue={(v) => set({ launch: v })} hint={`Your time zone: ${Intl.DateTimeFormat().resolvedOptions().timeZone}`} />}
              <div class="choices" role="radiogroup" aria-label="Pace">
                <label class="choice"><input type="radio" name="pace" checked={!d.spread} onChange={() => set({ spread: false })} /><span><b>Send as fast as possible</b>Limited only by your mail server.</span></label>
                <label class="choice"><input type="radio" name="pace" checked={d.spread} onChange={() => set({ spread: true, end: d.end || toLocalInput(new Date((d.later && d.launch ? Date.parse(d.launch) : Date.now()) + 2 * 3_600_000)) })} /><span><b>Spread over time</b>Emails go out evenly until the time you choose.</span></label>
              </div>
              {d.spread && <Text label="End of sending" type="datetime-local" value={d.end} onValue={(v) => set({ end: v })} hint={config.send_by_date && pace(config.launch_date ? Date.parse(config.launch_date) : Date.now(), Date.parse(config.send_by_date), recipients.people.length)} />}
            </>
          )}
        </div>
      )}

      {step === "review" && (
        <>
          <Findings list={findings} onGo={go} />
          <p class="soft">{sms ? "The campaign isn't launched yet." : "The recipients haven't been sent anything yet."}</p>
          {!recipients.ready && !recipients.error && <Loading />}
          <ConfigView draft config={config} onEdit={go} recipients={recipients.people.length > 0 && <><dt>List</dt><dd><button type="button" class="link" onClick={() => setDialog("people")}>Show everyone</button></dd></>} />
        </>
      )}

      {step !== "review" && seen.has(step) && <Findings list={findings.filter((f) => f.step === step && !f.addresses)} />}
      <div class="wizard-nav">
        <div>{i > 0 && <Button onClick={() => go(STEPS[i - 1]![0])}>Back</Button>}</div>
        <div>
          {!sms && template && profile && step === "review" && <Button icon="send" onClick={() => setDialog("test")}>Send a test email</Button>}
          {step !== "review" && checking && i < STEPS.length - 2 && <Button onClick={() => go(STEPS[i + 1]![0])}>Next: {STEPS[i + 1]![1]}</Button>}
          {step !== "review" ? <Button kind="primary" onClick={() => go(checking ? "review" : STEPS[i + 1]![0])}>{checking ? "Back to the check" : `Next: ${STEPS[i + 1]![1]}`}</Button>
            : <Button kind="primary" icon="play" disabled={errors.length > 0 || !recipients.ready} onClick={launch}>Launch campaign</Button>}
        </div>
      </div>

      {dialog === "test" && template && profile && <TestEmailDialog request={{ template: { name: template.name }, page: page && { name: page.name }, url: config.url, smtp: { name: profile.name } }} onClose={() => setDialog(undefined)} />}
      {dialog === "people" && <PeopleDialog people={recipients.people} onClose={() => setDialog(undefined)} />}
    </>
  );
}

export function Findings({ list, onGo }: { list: Finding[]; onGo?: (s: Step) => void }) {
  if (!list.length) return onGo ? <Notice level="ok">Everything is in place. Look through the settings below, then launch.</Notice> : null;
  const order = { error: 0, warn: 1, info: 2 };
  return (
    <div class="checks">
      {[...list].sort((a, b) => order[a.level] - order[b.level]).map((f) => <Notice key={f.text} level={f.level}>{f.text} {onGo && <button type="button" class="link" onClick={() => onGo(f.step)}>Change</button>}</Notice>)}
    </div>
  );
}

type StepProps = { d: Draft; set: (p: Partial<Draft>) => void };

function MessageStep({ d, set, material, template, page, profile, onTest }: StepProps & { material: Material; template?: Template; page?: Page; profile?: Profile; onTest: () => void }) {
  const sms = d.type === "sms";
  const [view, setView] = useState<"mail" | "page">("mail");
  const shown = sms ? "page" : view;
  const files = template?.attachments ?? [];
  return (
    <div class="wizard split">
      <div class="panel form">
        {!sms && (
          <>
            <Pick label="Email template" value={d.template} onValue={(v) => { set({ template: v }); setView("mail"); }} options={options(material.templates)} placeholder="Choose a template" hint={!material.templates.length ? <a href="/templates/new">Create the first template</a> : template && `Subject: ${template.subject || "(none)"}`} />
            <Pick label="Sending profile" value={d.profile} onValue={(v) => set({ profile: v })} options={options(material.profiles)} placeholder="Choose a profile" hint={!material.profiles.length ? <a href="/sending_profiles/new">Create the first profile</a> : profile && <>Sent from <span class="mono">{profile.from_address}</span> through <span class="mono">{profile.host}</span></>} />
          </>
        )}
        <Text label="Link address (URL)" type="url" mono placeholder="https://portal.example.com/login" value={d.url} onValue={(url) => set({ url })} hint={d.url ? <span class="mono break">{linkExample(d.url.trim())}</span> : "The public address of this gophish server, as recipients will see it."} />
        <Pick label="Landing page" value={d.page} onValue={(v) => { set({ page: v }); setView("page"); }} options={options(material.pages)} placeholder="Choose a page" hint={!material.pages.length ? <a href="/landing_pages/new">Create the first page</a> : page && (page.capture_credentials ? `Saves submitted data${page.capture_passwords ? ", including passwords" : ", without passwords"}` : "Doesn't save submitted data")} />
        {!sms && (files.length > 0 || d.host) && <Check label="Host the attachment" hint={files[0] ? `The link in the email downloads ${files[0].name} instead of opening the landing page.` : "This template has no attachment."} checked={d.host} onChange={(host) => set({ host })} />}
        {!sms && template && profile && <div><Button icon="send" onClick={onTest}>Send a test email</Button></div>}
      </div>
      <div class="preview-panel">
        {!sms && <Tabs value={view} onValue={setView} tabs={[{ key: "mail", label: "Email" }, { key: "page", label: "Landing page" }]} />}
        {shown === "mail" ? (template ? <MailPreview key={template.id} template={templateConfig(template)!} from={profile?.from_address} url={d.url.trim()} /> : <p class="none">Choose a template to see the email.</p>)
          : page ? <PagePreview key={page.id} html={page.html} url={d.url.trim()} /> : <p class="none">Choose a landing page to see it.</p>}
      </div>
    </div>
  );
}

function RecipientsStep({ d, set, groups, loading, error, people, total, onShow }: StepProps & { groups: GroupSummary[]; loading: boolean; error: string; people: Person[]; total: number; onShow: () => void }) {
  const [q, setQ] = useState("");
  const names = options(groups).map((o) => ({ ...byName(groups, o.value)!, label: o.label })).filter((g) => g.name.toLowerCase().includes(q.toLowerCase()));
  const toggle = (n: string) => set({ groups: d.groups.includes(n) ? d.groups.filter((x) => x !== n) : [...d.groups, n] });
  const issues = useMemo(() => checkPeople(people), [people]);
  const odd = issues.filter((i) => i.some((x) => x.level !== "info")).length;
  return (
    <div class="wizard split">
      <div class="panel stack">
        {groups.length === 0 ? <p>There are no groups yet. <a href="/groups/new">Create the first one</a>.</p> : (
          <>
            {groups.length > 8 && <input type="search" placeholder="Search groups" aria-label="Search groups" value={q} onInput={(e) => setQ(e.currentTarget.value)} />}
            <Field label="Groups">{(id) => <div id={id} class="group-list">{names.map((g) => <label key={g.id}><input type="checkbox" checked={d.groups.includes(g.name)} onChange={() => toggle(g.name)} /><span>{g.label}</span><span class="soft">{plural(g.num_targets, "person", "people")}</span></label>)}</div>}</Field>
          </>
        )}
      </div>
      <div class="panel stack">
        <h2>{plural(people.length, "recipient")}</h2>
        {error && <Notice level="error">{error}</Notice>}
        {loading && !error && <Loading />}
        {total > people.length && <p>{plural(total - people.length, "repeated address", "repeated addresses")} left out. Everyone gets the email once.</p>}
        {odd > 0 && <Notice level="warn">{plural(odd, "address needs", "addresses need")} a second look:</Notice>}
        {odd > 0 && <ul style={{ paddingLeft: "20px" }}>{people.flatMap((p, i) => { const x = issues[i]!.find((y) => y.level !== "info"); return x ? [<li key={p.email}><span class="mono break">{p.email}</span>: {x.text}</li>] : []; }).slice(0, 12)}</ul>}
        {people.length > 0 && <div><Button icon="users" onClick={onShow}>Show everyone</Button></div>}
        {!people.length && !loading && <p class="soft">Choose one or more groups. You will see here who gets the message.</p>}
      </div>
    </div>
  );
}
