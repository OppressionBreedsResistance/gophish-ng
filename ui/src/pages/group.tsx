import { useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { api } from "../api.ts";
import { loadForForm } from "../components/list-page.tsx";
import { toCsv } from "../csv.ts";
import { download, matches, plural, toastLater, useLoad, useUnsaved } from "../lib.ts";
import { checkPeople, cleanEmail, decodeFile, emptyPerson, type Import, type Issue, parsePeople } from "../recipients.ts";
import type { Group, Person } from "../types.ts";
import { Button, Check, Dialog, Field, Head, Notice, Pager, Ready, Text, toast } from "../ui.tsx";

const PAGE = 100;
type Row = Person & { key: number };
let nextKey = 1;
const withKey = (p: Person): Row => ({ first_name: p.first_name, last_name: p.last_name, email: p.email, position: p.position, phone: p.phone ?? "", key: nextKey++ });
const blank: Group = { id: 0, name: "", modified_date: "", targets: [] };
const worst = (issues: Issue[]) => (issues.some((i) => i.level === "error") ? "error" : issues.some((i) => i.level === "warn") ? "warn" : issues.length ? "info" : "");

export default function GroupPage({ id }: { id: number }) {
  const group = useLoad(() => loadForForm(id, api.groups.get, blank));
  return <Ready load={group}>{(g) => <GroupForm group={g} />}</Ready>;
}

function GroupForm({ group }: { group: Group }) {
  const [name, setName] = useState(group.name);
  const [rows, setRows] = useState<Row[]>(() => (group.targets ?? []).map(withKey));
  const [dirty, setDirty] = useState(false);
  const [page, setPage] = useState(0);
  const [q, setQ] = useState("");
  const [onlyIssues, setOnlyIssues] = useState(false);
  const [importing, setImporting] = useState(false);
  const [tried, setTried] = useState(false);
  useUnsaved(dirty);

  const issues = useMemo(() => checkPeople(rows), [rows]);
  const counts = useMemo(() => ({ error: issues.filter((i) => worst(i) === "error").length, warn: issues.filter((i) => worst(i) === "warn").length, info: issues.filter((i) => worst(i) === "info").length }), [issues]);
  const visible = rows.map((r, i) => ({ r, i })).filter(({ r, i }) => {
    if (onlyIssues && !worst(issues[i]!)) return false;
    return matches(`${r.email} ${r.first_name} ${r.last_name} ${r.position} ${r.phone}`, q);
  });
  const pages = Math.max(1, Math.ceil(visible.length / PAGE));
  const at = Math.min(page, pages - 1);
  // As wide as the longest value, so that nothing is ever cut off.
  const widest = (k: keyof Person, least: number) => rows.reduce((n, r) => Math.max(n, r[k].length), least) + 4;
  const widths = { email: widest("email", 28), first_name: widest("first_name", 11), last_name: widest("last_name", 11), position: widest("position", 11), phone: widest("phone", 11) };
  const table = useRef<HTMLDivElement>(null);
  // What to put the cursor in after the next render: a new row, or the first one with an error.
  const [target, setTarget] = useState<{ selector: string }>();
  useLayoutEffect(() => {
    if (!target) return;
    table.current!.scrollLeft = 0;
    table.current!.querySelector<HTMLInputElement>(target.selector)?.focus();
  }, [target]);

  const change = (next: Row[]) => { setRows(next); setDirty(true); };
  const edit = (i: number, patch: Partial<Person>) => change(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  const add = () => {
    const row = withKey(emptyPerson());
    setQ("");
    setOnlyIssues(false);
    change([...rows, row]);
    setPage(Math.floor(rows.length / PAGE));
    setTarget({ selector: `[data-key="${row.key}"] input` });
  };
  const remove = (i: number) => {
    const row = rows[i]!;
    change(rows.filter((_, j) => j !== i));
    toast(`Removed ${row.email || "an empty row"}`, "ok", { label: "Undo", run: () => { setRows((now) => [...now.slice(0, i), row, ...now.slice(i)]); setDirty(true); } });
  };
  const removeDuplicates = () => {
    const next = rows.filter((_, i) => !issues[i]!.some((x) => x.text.startsWith("Duplicate")));
    change(next);
    toast(`Removed ${plural(rows.length - next.length, "duplicate")}`);
  };
  const duplicates = issues.filter((i) => i.some((x) => x.text.startsWith("Duplicate"))).length;

  const save = async () => {
    setTried(true);
    if (!name.trim()) throw new Error("Give the group a name.");
    const filled = rows.filter((r) => r.email || r.first_name || r.last_name || r.position || r.phone);
    if (!filled.length) throw new Error("Add at least one person.");
    if (checkPeople(filled).some((i) => worst(i) === "error")) { setQ(""); setOnlyIssues(true); setPage(0); setTarget({ selector: ".has-error input" }); throw new Error("Fix the rows marked in red first."); }
    await api.groups.save({ id: group.id, modified_date: group.modified_date, name: name.trim(), targets: filled.map(({ key: _, ...p }) => p) });
    setDirty(false);
    toastLater(`Saved “${name.trim()}”, ${plural(filled.length, "person", "people")}`);
    setTimeout(() => location.assign("/groups"));
  };
  const exportCsv = () => download(toCsv(rows.map((r) => ({ "First Name": r.first_name, "Last Name": r.last_name, Email: r.email, Position: r.position, Phone: r.phone }))), `${name || "group"}.csv`);

  return (
    <>
      <Head title={group.id ? group.name : "New group"} back={{ href: "/groups", label: "Recipients" }} actions={<>
        <Button icon="upload" onClick={() => setImporting(true)}>Import or paste</Button>
        <Button icon="download" disabled={!rows.length} onClick={exportCsv}>Export CSV</Button>
      </>} />
      <div class="form"><Text label="Group name" value={name} onValue={(v) => { setName(v); setDirty(true); }} error={tried && !name.trim() ? "Give the group a name." : undefined} autofocus={!group.id} /></div>

      {(counts.error > 0 || counts.warn > 0) && (
        <Notice level={counts.error ? "error" : "warn"}>
          {counts.error > 0 && <>{plural(counts.error, "row")} can't be saved as {counts.error === 1 ? "it is" : "they are"}. </>}
          {counts.warn > 0 && <>{plural(counts.warn, "address looks", "addresses look")} like a typo. </>}
          <button type="button" class="link" onClick={() => { setOnlyIssues(!onlyIssues); setPage(0); }}>{onlyIssues ? "Show everyone" : "Show only these"}</button>
          {duplicates > 0 && <> or <button type="button" class="link" onClick={removeDuplicates}>remove {plural(duplicates, "duplicate")}</button></>}
        </Notice>
      )}

      <div class="table-box">
        <div class="table-tools">
          <input type="search" placeholder="Search people" aria-label="Search people" value={q} onInput={(e) => { setQ(e.currentTarget.value); setPage(0); }} />
          <Button icon="plus" onClick={add}>Add a person</Button>
          <span class="soft">{plural(rows.length, "person", "people")}</span>
          {(onlyIssues || counts.info > 0) && <Check label="Only rows worth checking" checked={onlyIssues} onChange={(v) => { setOnlyIssues(v); setPage(0); }} />}
        </div>
        <div class="scroll" ref={table}>
          <table class={`people${widths.email <= 64 ? " pinned" : ""}`}>
            <thead><tr><th class="row-no"><span class="sr">Row</span></th><th class="w-email">Email address</th><th>First name</th><th>Last name</th><th>Position</th><th>Phone</th><th class="shrink pin-end"><span class="sr">Delete</span></th></tr></thead>
            <tbody>
              {visible.slice(at * PAGE, (at + 1) * PAGE).map(({ r, i }) => {
                const level = worst(issues[i]!);
                const isNew = !r.email && !tried;
                const isBlank = !r.email && !r.first_name && !r.last_name;
                const cell = (k: "first_name" | "last_name" | "position" | "phone", label: string) => <td><input type="text" autocomplete="off" style={{ width: `${widths[k]}ch` }} aria-label={`${label}, row ${i + 1}`} value={r[k]} onInput={(e) => edit(i, { [k]: e.currentTarget.value })} /></td>;
                return (
                  <tr key={r.key} data-key={r.key} class={`${level && !isNew ? `has-${level}` : ""}${isBlank ? " blank" : ""}`}>
                    <td class="row-no">{i + 1}</td>
                    <td class="w-email">
                      <input type="email" class="mono" autocomplete="off" spellcheck={false} style={{ width: `${widths.email}ch` }} aria-label={`Email address, row ${i + 1}`} value={r.email} onInput={(e) => edit(i, { email: e.currentTarget.value })} onBlur={(e) => { const c = cleanEmail(e.currentTarget.value); if (c !== r.email) edit(i, { email: c }); }} />
                      {!isNew && issues[i]!.map((x) => <div key={x.text} class={`issue ${x.level}`}><span>{x.text}</span>{x.fix && <button type="button" class="link" onClick={() => edit(i, { email: x.fix! })}>Use {x.fix}</button>}</div>)}
                    </td>
                    {cell("first_name", "First name")}{cell("last_name", "Last name")}{cell("position", "Position")}{cell("phone", "Phone")}
                    <td class="shrink pin-end"><Button kind="quiet" icon="trash" label={`Delete row ${i + 1}`} onClick={() => remove(i)} /></td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {!visible.length && <p class="none">{rows.length ? "No one matches." : "Nobody here yet. Add people one by one, or import a list."}</p>}
        </div>
        <Pager page={at} pages={pages} total={visible.length} onPage={setPage} />
      </div>
      <div class="savebar">
        <span>{dirty ? "Unsaved changes" : ""}</span>
        <Button href="/groups">Cancel</Button>
        <Button kind="primary" onClick={save}>Save group</Button>
      </div>
      {importing && <ImportDialog existing={rows} onClose={() => setImporting(false)} onImport={(people, replace) => { change([...(replace ? [] : rows.filter((r) => r.email || r.first_name)), ...people.map(withKey)]); setImporting(false); setPage(0); toast(`Added ${plural(people.length, "person", "people")}. Save the group to keep them.`); }} />}
    </>
  );
}

function ImportDialog({ existing, onClose, onImport }: { existing: Person[]; onClose: () => void; onImport: (p: Person[], replace: boolean) => void }) {
  const [data, setData] = useState<Import>();
  const [text, setText] = useState("");
  const [replace, setReplace] = useState(false);
  const [skip, setSkip] = useState(true);
  const file = useRef<HTMLInputElement>(null);
  const read = (s: string) => {
    const r = parsePeople(s);
    if (!r.people.length) throw new Error("No recipients found. The list needs a column with email addresses.");
    setData(r);
  };
  const base = replace ? [] : existing;
  const issues = data ? checkPeople([...base, ...data.people]).slice(base.length) : [];
  const isDuplicate = (i: Issue[]) => i.some((x) => x.text.startsWith("Duplicate"));
  const bad = issues.filter((i) => worst(i) === "error");
  const listed = data?.people.map((p, i) => ({ p, i, issues: issues[i]! })).filter((x) => ["error", "warn"].includes(worst(x.issues))) ?? [];
  const chosen = data?.people.filter((_, i) => !skip || worst(issues[i]!) !== "error") ?? [];

  if (!data) {
    return (
      <Dialog title="Import recipients" onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button kind="primary" disabled={!text.trim()} onClick={async () => read(text)}>Check the list</Button></>}>
        <p>Use a CSV file or paste cells copied from Excel. The first row should name the columns: First Name, Last Name, Email, Position, Phone.</p>
        <div class="actions">
          <Button icon="upload" onClick={() => file.current!.click()}>Choose a CSV file</Button>
          <Button icon="download" onClick={() => download("First Name,Last Name,Email,Position,Phone\r\nAnna,Kowalska,anna.kowalska@example.com,Accountant,+48500000000\r\n", "recipients.csv")}>Download an example</Button>
        </div>
        <input ref={file} type="file" accept=".csv,.txt,text/csv,text/plain" hidden onChange={async (e) => { const f = e.currentTarget.files?.[0]; e.currentTarget.value = ""; if (!f) return; try { read(decodeFile(await f.arrayBuffer())); } catch (err) { toast((err as Error).message, "bad"); } }} />
        <Field label="Or paste the list">{(id) => <textarea id={id} class="mono" rows={7} value={text} onInput={(e) => setText(e.currentTarget.value)} />}</Field>
      </Dialog>
    );
  }
  return (
    <Dialog title="Check the list before adding it" size="large" onClose={onClose} footer={<><Button onClick={() => setData(undefined)}>Back</Button><Button kind="primary" disabled={!chosen.length} onClick={() => onImport(chosen, replace)}>Add {plural(chosen.length, "person", "people")}</Button></>}>
      <p>Found <b>{plural(data.people.length, "row")}</b>{bad.length > 0 && <>, of which {plural(bad.filter(isDuplicate).length, "duplicate")} and {bad.filter((i) => !isDuplicate(i)).length} with an invalid address</>}.</p>
      {data.problem && <Notice level="error">{data.problem}</Notice>}
      {!data.hasHeader && <Notice level="warn">The first row doesn't name the columns, so only the email addresses were read.</Notice>}
      {data.ignored.length > 0 && <Notice level="info">Not used: {data.ignored.join(", ")}.</Notice>}
      {bad.length > 0 && <Check label="Leave out duplicates and invalid addresses" checked={skip} onChange={setSkip} />}
      {existing.some((p) => p.email) && <Check label="Replace the people already in this group" checked={replace} onChange={setReplace} />}
      {listed.length > 0 && (
        <div class="scroll"><table class="changes"><thead><tr><th>Row</th><th>Address</th><th>Problem</th></tr></thead><tbody>
          {listed.slice(0, 200).map(({ p, i, issues: x }) => <tr key={i}><td>{i + (data.hasHeader ? 2 : 1)}</td><td class="mono">{p.email || "(empty)"}</td><td>{x.map((y) => <div key={y.text} class={`issue ${y.level}`}>{y.text.startsWith("Duplicate") ? "Duplicate" : y.text}</div>)}</td></tr>)}
        </tbody></table></div>
      )}
      <h3>First rows</h3>
      <div class="scroll"><table><thead><tr><th>Email</th><th>First name</th><th>Last name</th><th>Position</th><th>Phone</th></tr></thead><tbody>
        {chosen.slice(0, 5).map((p, i) => <tr key={i}><td class="mono">{p.email}</td><td>{p.first_name}</td><td>{p.last_name}</td><td>{p.position}</td><td>{p.phone}</td></tr>)}
      </tbody></table></div>
    </Dialog>
  );
}
