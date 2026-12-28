import type { ComponentChildren, JSX } from "preact";
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { type IconName, icons } from "./icons.ts";
import { errorText, matches, STATUS } from "./lib.ts";

export type Kids = ComponentChildren;

export const Icon = ({ name, class: c = "" }: { name: IconName; class?: string }) => (
  <span class={`icon ${c}`} aria-hidden="true" dangerouslySetInnerHTML={{ __html: icons[name] }} />
);

type ButtonProps = {
  icon?: IconName;
  kind?: "primary" | "danger" | "quiet" | "plain";
  href?: string;
  disabled?: boolean;
  type?: "button" | "submit";
  /** The id of the form a submit button outside of it belongs to. */
  form?: string;
  title?: string;
  label?: string;
  children?: Kids;
  /** Returning a promise shows a spinner until it settles. Errors become a message. */
  onClick?: (e: MouseEvent) => unknown;
};

export function Button({ icon, kind = "plain", href, disabled, type = "button", form, title, label, children, onClick }: ButtonProps) {
  const [busy, setBusy] = useState(false);
  const running = useRef(false);
  const cls = `btn ${kind}${children ? "" : " only-icon"}`;
  const body = <>{busy ? <span class="spinner" /> : icon && <Icon name={icon} />}{children && <span>{children}</span>}</>;
  if (href) return <a class={cls} href={href} title={title} aria-label={label}>{body}</a>;
  const click = async (e: MouseEvent) => {
    if (running.current) return;
    const r = onClick?.(e);
    if (!(r instanceof Promise)) return;
    running.current = true;
    setBusy(true);
    try {
      await r;
    } catch (err) {
      toast(errorText(err), "bad");
    } finally {
      running.current = false;
      setBusy(false);
    }
  };
  // While busy the button isn't disabled, because that would drop the focus.
  return <button class={cls} type={type} form={form} title={title ?? label} aria-label={label} disabled={disabled} aria-disabled={busy || undefined} onClick={click}>{body}</button>;
}

export function Badge({ status }: { status: string }) {
  const s = STATUS[status] ?? { label: status, tone: "wait" };
  return <span class={`badge ${s.tone}`}>{s.label}</span>;
}

export function Notice({ level, children }: { level: "error" | "warn" | "info" | "ok"; children: Kids }) {
  const icon: IconName = level === "ok" ? "circleCheck" : level;
  return <div class={`notice ${level}`} role={level === "error" ? "alert" : undefined}><Icon name={icon} /><div>{children}</div></div>;
}

/** The heading of a section inside a page, with its own actions. */
export function SubHead({ title, actions }: { title: Kids; actions?: Kids }) {
  return <header class="sub-head"><h2>{title}</h2><div class="actions">{actions}</div></header>;
}

export function Head({ title, back, actions, meta }: { title: Kids; back?: { href: string; label: string }; actions?: Kids; meta?: Kids }) {
  return (
    <header class="head">
      <div>
        {back && <a class="back" href={back.href}><Icon name="chevron" />{back.label}</a>}
        <h1>{title}</h1>
        {meta && <div class="meta">{meta}</div>}
      </div>
      {actions && <div class="actions">{actions}</div>}
    </header>
  );
}

export function Empty({ title, children, action }: { title: string; children?: Kids; action?: Kids }) {
  return <div class="empty"><h2>{title}</h2>{children && <p>{children}</p>}{action}</div>;
}

export const Loading = () => <div class="loading"><span class="spinner" /> Loading…</div>;

/** Shows loading and error states, then the data. */
export function Ready<V>({ load, children }: { load: { data?: V; error?: string; reload: () => Promise<void> }; children: (v: V) => Kids }) {
  if (load.data === undefined) {
    if (!load.error) return <Loading />;
    return <Notice level="error">{load.error} <button class="link" onClick={() => void load.reload()}>Try again</button></Notice>;
  }
  return <>{load.error && <Notice level="error">Couldn't refresh: {load.error}</Notice>}{children(load.data)}</>;
}

type FieldProps = { label: Kids; hint?: Kids; error?: Kids; children: (id: string) => Kids; wide?: boolean };
export function Field({ label, hint, error, children, wide }: FieldProps) {
  const id = useId();
  return (
    <div class={`field${wide ? " wide" : ""}${error ? " invalid" : ""}`}>
      <label for={id}>{label}</label>
      {children(id)}
      {error ? <div class="field-error" role="alert">{error}</div> : hint && <div class="hint">{hint}</div>}
    </div>
  );
}

type InputProps = { type?: "text" | "email" | "url" | "password" | "number" | "datetime-local"; placeholder?: string; autocomplete?: string; autofocus?: boolean; disabled?: boolean; min?: number; label: Kids; hint?: Kids; error?: Kids; value: string; onValue: (v: string) => void; mono?: boolean; wide?: boolean };
export function Text({ label, hint, error, value, onValue, mono, wide, ...rest }: InputProps) {
  // Preact types inputs as a union per type, which a variable type can't satisfy.
  const attributes = { type: "text", autocomplete: "off", spellcheck: false, ...rest } as JSX.IntrinsicElements["input"];
  return (
    <Field label={label} hint={hint} error={error} wide={wide}>
      {(id) => <input {...attributes} id={id} class={mono ? "mono" : ""} value={value} onInput={(e) => onValue(e.currentTarget.value)} />}
    </Field>
  );
}

export function Check({ label, hint, checked, onChange, disabled }: { label: Kids; hint?: Kids; checked: boolean; onChange: (v: boolean) => void; disabled?: boolean }) {
  return (
    <label class="check">
      <input type="checkbox" checked={checked} disabled={disabled} onChange={(e) => onChange(e.currentTarget.checked)} />
      <span>{label}{hint && <span class="hint">{hint}</span>}</span>
    </label>
  );
}

export function Pick({ label, hint, error, value, onValue, options, placeholder, disabled }: { label: Kids; hint?: Kids; error?: Kids; value: string; onValue: (v: string) => void; options: { value: string; label: string }[]; placeholder?: string; disabled?: boolean }) {
  return (
    <Field label={label} hint={hint} error={error}>
      {(id) => (
        <select id={id} value={value} disabled={disabled} onChange={(e) => onValue(e.currentTarget.value)}>
          {placeholder !== undefined && <option value="">{placeholder}</option>}
          {options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
        </select>
      )}
    </Field>
  );
}

export function Tabs<K extends string>({ tabs, value, onValue }: { tabs: { key: K; label: Kids }[]; value: K; onValue: (k: K) => void }) {
  const move = (e: KeyboardEvent) => {
    const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
    if (!step) return;
    const i = (tabs.findIndex((t) => t.key === value) + step + tabs.length) % tabs.length;
    onValue(tabs[i]!.key);
    ((e.currentTarget as HTMLElement).children[i] as HTMLElement).focus();
  };
  return (
    <div class="tabs" role="tablist" onKeyDown={move}>
      {tabs.map((t) => (
        <button key={t.key} type="button" role="tab" aria-selected={t.key === value} tabIndex={t.key === value ? 0 : -1} onClick={() => onValue(t.key)}>{t.label}</button>
      ))}
    </div>
  );
}

export interface Column<R> {
  key: string;
  title: Kids;
  /** Sort value; without it the column can't be sorted. */
  sort?: (r: R) => string | number;
  cell: (r: R) => Kids;
  class?: string;
}

const PAGE = 50;
type TableProps<R> = {
  rows: R[];
  columns: Column<R>[];
  id: (r: R) => string | number;
  /** Text searched by the search box; without it there is no search. */
  search?: (r: R) => string;
  /** The search text, for a page that needs to know it. */
  query?: [string, (q: string) => void];
  placeholder?: string;
  sort?: [string, 1 | -1];
  filters?: Kids;
  detail?: (r: R) => Kids;
};

export function Table<R>({ rows, columns, id, search, query, placeholder, sort: initial, filters, detail }: TableProps<R>) {
  const own = useState("");
  const [q, setQ] = query ?? own;
  const box = useRef<HTMLDivElement>(null);
  const [sort, setSort] = useState(initial);
  const [page, setPage] = useState(0);
  const [open, setOpen] = useState<Set<string | number>>(new Set());
  const shown = useMemo(() => {
    const list = rows.filter((r) => !search || matches(search(r), q));
    const by = columns.find((c) => c.key === sort?.[0])?.sort;
    if (by && sort) list.sort((a, b) => { const x = by(a), y = by(b); return (typeof x === "string" ? x.localeCompare(String(y), undefined, { numeric: true, sensitivity: "base" }) : x - Number(y)) * sort[1]; });
    return list;
  }, [rows, q, sort]);
  useEffect(() => {
    // The header can only stick to the window when the table doesn't scroll sideways.
    const el = box.current!, table = el.firstElementChild as HTMLElement;
    const o = new ResizeObserver(() => el.classList.toggle("fits", table.offsetWidth <= el.clientWidth));
    o.observe(el);
    o.observe(table);
    return () => o.disconnect();
  }, []);
  const pages = Math.max(1, Math.ceil(shown.length / PAGE));
  const at = Math.min(page, pages - 1);
  const toggle = (k: string | number) => setOpen((o) => { const n = new Set(o); if (!n.delete(k)) n.add(k); return n; });
  return (
    <div class="table-box">
      {(search || filters) && (
        <div class="table-tools">
          {search && <input type="search" value={q} placeholder={placeholder ?? "Search"} aria-label={placeholder ?? "Search"} onInput={(e) => { setQ(e.currentTarget.value); setPage(0); }} />}
          {filters}
        </div>
      )}
      <div class="scroll" ref={box}>
        <table class="list">
          <thead>
            <tr>
              {detail && <th class="shrink"><span class="sr">Details</span></th>}
              {columns.map((c) => {
                const active = sort?.[0] === c.key;
                return (
                  <th key={c.key} class={c.class} aria-sort={active ? (sort![1] === 1 ? "ascending" : "descending") : undefined}>
                    {c.sort ? <button type="button" class="sort" onClick={() => setSort([c.key, active && sort![1] === 1 ? -1 : 1])}>{c.title}<span aria-hidden="true">{active ? (sort![1] === 1 ? "↑" : "↓") : ""}</span></button> : c.title}
                  </th>
                );
              })}
            </tr>
          </thead>
          <tbody>
            {shown.slice(at * PAGE, (at + 1) * PAGE).map((r) => {
              const k = id(r);
              const isOpen = open.has(k);
              return (
                <>
                  <tr key={k} class={isOpen ? "open" : ""}>
                    {detail && <td class="shrink"><button type="button" class={`btn quiet only-icon turn${isOpen ? " on" : ""}`} aria-expanded={isOpen} aria-label="Show details" onClick={() => toggle(k)}><Icon name="chevron" /></button></td>}
                    {columns.map((c) => <td key={c.key} class={c.class}>{c.cell(r)}</td>)}
                  </tr>
                  {isOpen && detail && <tr key={`${k}-d`} class="detail"><td colSpan={columns.length + 1}>{detail(r)}</td></tr>}
                </>
              );
            })}
          </tbody>
        </table>
        {!shown.length && <p class="none">{rows.length ? "Nothing matches your search." : "Nothing here yet."}</p>}
      </div>
      <Pager page={at} pages={pages} total={shown.length} onPage={setPage} />
    </div>
  );
}

export function Pager({ page, pages, total, onPage }: { page: number; pages: number; total: number; onPage: (p: number) => void }) {
  if (pages < 2) return null;
  return (
    <div class="pager">
      <span>{total.toLocaleString("en-GB")} rows, page {page + 1} of {pages}</span>
      <Button disabled={page === 0} onClick={() => onPage(page - 1)}>Previous</Button>
      <Button disabled={page >= pages - 1} onClick={() => onPage(page + 1)}>Next</Button>
    </div>
  );
}

export function Dialog({ title, onClose, children, footer, size = "" }: { title: string; onClose: () => void; children: Kids; footer?: Kids; size?: "" | "large" }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useLayoutEffect(() => {
    const el = ref.current!;
    const before = document.activeElement as HTMLElement | null;
    el.showModal();
    return () => { el.close(); if (before?.isConnected) before.focus(); };
  }, []);
  return (
    <dialog ref={ref} class={size} aria-labelledby={id} onCancel={(e) => { e.preventDefault(); onClose(); }}>
      <header><h2 id={id}>{title}</h2><Button icon="x" kind="quiet" label="Close" onClick={onClose} /></header>
      <div class="dialog-body">{children}</div>
      {footer && <footer>{footer}</footer>}
    </dialog>
  );
}

// Messages and confirmations can be raised from anywhere; <Overlays/> shows them.
type ToastAction = { label: string; run: () => void };
interface Toast { id: number; text: string; tone: "ok" | "bad"; action?: ToastAction }
interface Ask { title: string; body?: Kids; action: string; danger?: boolean; run?: () => Promise<unknown>; done: (ok: boolean) => void }
let toasts: Toast[] = [];
let ask: Ask | undefined;
let refresh: () => void = () => {};
let nextId = 1;

export function toast(text: string, tone: Toast["tone"] = "ok", action?: ToastAction): void {
  const t: Toast = { id: nextId++, text, tone, action };
  toasts = [...toasts.slice(-3), t];
  refresh();
  if (tone === "ok") setTimeout(() => dismiss(t.id), action ? 12_000 : 5000);
}
const dismiss = (id: number) => { toasts = toasts.filter((t) => t.id !== id); refresh(); };

/** Asks for confirmation. With run, the dialog stays open until it succeeds. */
export function confirm(q: Omit<Ask, "done">): Promise<boolean> {
  return new Promise((resolve) => {
    ask = { ...q, done: (ok) => { ask = undefined; refresh(); resolve(ok); } };
    refresh();
  });
}

export function Overlays() {
  const [, set] = useState(0);
  const [error, setError] = useState("");
  refresh = () => { set((n) => n + 1); setError(""); };
  const q = ask;
  const box = useRef<HTMLDivElement>(null);
  const newest = toasts.at(-1)?.id;
  useEffect(() => {
    // Shown again to get above a dialog that was opened in the meantime.
    const el = box.current!;
    if (el.matches(":popover-open")) {
      if (!document.querySelector("dialog[open]")) return;
      el.hidePopover();
    }
    el.showPopover();
  }, [newest]);
  return (
    <>
      {q && (
        <Dialog title={q.title} onClose={() => q.done(false)} footer={<>
          <Button onClick={() => q.done(false)}>Cancel</Button>
          <Button kind={q.danger ? "danger" : "primary"} onClick={async () => { try { await q.run?.(); q.done(true); } catch (e) { setError(errorText(e)); } }}>{q.action}</Button>
        </>}>
          {q.body}
          {error && <Notice level="error">{error}</Notice>}
        </Dialog>
      )}
      <div class="toasts" role="status" popover="manual" ref={box}>
        {toasts.map((t) => (
          <div key={t.id} class={`toast ${t.tone}`}><Icon name={t.tone === "ok" ? "circleCheck" : "error"} /><span>{t.text}</span>{t.action && <Button onClick={() => { t.action!.run(); dismiss(t.id); }}>{t.action.label}</Button>}<Button icon="x" kind="quiet" label="Dismiss" onClick={() => dismiss(t.id)} /></div>
        ))}
      </div>
    </>
  );
}

/** An address that is always shown whole. It wraps after the @ and nowhere else, so a hyphen is always part of it. */
export function Email({ address }: { address: string }) {
  const at = address.lastIndexOf("@") + 1;
  return <span class="email" style={{ minWidth: `min(${address.length}ch, 46ch)` }}><span>{address.slice(0, at)}</span><wbr /><span>{address.slice(at)}</span></span>;
}

/** Text that is copied when clicked. */
export function Copyable({ text }: { text: string }) {
  return <button type="button" class="copyable mono" title="Copy" onClick={async () => { await navigator.clipboard.writeText(text); toast("Copied"); }}>{text}<Icon name="copy" /></button>;
}
