import { useEffect, useState } from "preact/hooks";
import { api } from "../api.ts";
import { errorText, useDebounced } from "../lib.ts";
import type { ConfigTemplate, Person } from "../types.ts";
import { Notice, Tabs } from "../ui.tsx";

export const SAMPLE: Person = { first_name: "Anna", last_name: "Kowalska", email: "anna.kowalska@example.com", position: "Accountant", phone: "+48 500 000 000" };

/**
 * Shows untrusted HTML. The empty sandbox turns off scripts, forms and
 * navigation, so a cloned page can't touch the panel or be used by accident.
 */
export function Sandbox({ html, title }: { html: string; title: string }) {
  return <iframe class="sandbox" title={title} sandbox="" referrerpolicy="no-referrer" srcdoc={`<base target="_blank">${html}`} />;
}

type Source = { subject?: string; text?: string; html?: string; envelope_sender?: string; from_address?: string; url?: string };

/** Fills in the template variables on the server, like for a real email. */
export function useRendered(source: Source, person: Person) {
  const key = useDebounced(JSON.stringify({ ...source, ...person }), 350);
  const [state, setState] = useState<{ data?: Awaited<ReturnType<typeof api.preview>>; error?: string }>({});
  useEffect(() => {
    let current = true;
    api.preview(JSON.parse(key) as object).then(
      (data) => current && setState({ data }),
      (e: unknown) => current && setState((s) => ({ ...s, error: errorText(e) })),
    );
    return () => { current = false; };
  }, [key]);
  return state;
}

export function MailPreview({ template, from, url, person = SAMPLE }: { template: Pick<ConfigTemplate, "subject" | "text" | "html" | "envelope_sender">; from?: string; url?: string; person?: Person }) {
  const { subject, text, html, envelope_sender } = template;
  const { data, error } = useRendered({ subject, text, html, envelope_sender, from_address: from, url }, person);
  const [view, setView] = useState<"html" | "text">(html ? "html" : "text");
  const shown = !html ? "text" : !text ? "html" : view;
  return (
    <div class="mail">
      {error && <Notice level="error">The template has a mistake: {error}</Notice>}
      {data && (
        <>
          <dl class="mail-head">
            <dt>From</dt><dd class="mono">{data.from || "–"}</dd>
            <dt>To</dt><dd class="mono">{data.to}</dd>
            <dt>Subject</dt><dd><b>{data.subject || "(no subject)"}</b></dd>
          </dl>
          {html && text && <Tabs value={view} onValue={setView} tabs={[{ key: "html", label: "HTML" }, { key: "text", label: "Plain text" }]} />}
          {shown === "html" ? <Sandbox title="Email preview" html={data.html} /> : <pre class="plain-text">{data.text}</pre>}
        </>
      )}
    </div>
  );
}

export function PagePreview({ html, url, person = SAMPLE }: { html: string; url?: string; person?: Person }) {
  const { data, error } = useRendered({ html, url }, person);
  return <div class="mail">{error && <Notice level="error">The page has a mistake: {error}</Notice>}{data && <Sandbox title="Landing page preview" html={data.html} />}</div>;
}
