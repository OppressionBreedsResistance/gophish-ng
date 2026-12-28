import { useState } from "preact/hooks";
import { api } from "../api.ts";
import { RowActions } from "../components/list-page.tsx";
import { errorText, useLoad } from "../lib.ts";
import type { Webhook } from "../types.ts";
import { Button, Check, Dialog, Empty, Head, Notice, Ready, Table, Text, toast } from "../ui.tsx";

const blank: Webhook = { id: 0, name: "", url: "", secret: "", is_active: true };

export default function Webhooks() {
  const load = useLoad(api.webhooks.list);
  const [edit, setEdit] = useState<Webhook>();
  const add = <Button kind="primary" icon="plus" onClick={() => setEdit(blank)}>New webhook</Button>;
  return (
    <>
      <Head title="Webhooks" actions={add} />
      <Ready load={load}>{(rows) => rows.length === 0
        ? <Empty title="No webhooks yet" action={add}>A webhook tells another system about every campaign event as it happens.</Empty>
        : <Table rows={rows} id={(w) => w.id} columns={[
          { key: "name", title: "Webhook", sort: (w) => w.name, cell: (w) => w.name },
          { key: "url", title: "Address", cell: (w) => <span class="mono break">{w.url}</span> },
          { key: "active", title: "State", cell: (w) => (w.is_active ? "Active" : "Off") },
          { key: "ping", title: "", class: "shrink", cell: (w) => <Button onClick={async () => { await api.webhooks.ping(w.id); toast(`${w.name} answered`); }}>Test</Button> },
          { key: "actions", title: <span class="sr">Actions</span>, class: "shrink", cell: (w) => <RowActions name={w.name} what="webhook" onEdit={() => setEdit(w)} remove={() => api.webhooks.remove(w.id)} reload={load.reload} /> },
        ]} />}
      </Ready>
      {edit && <WebhookDialog webhook={edit} onClose={() => setEdit(undefined)} onSaved={async (name) => { setEdit(undefined); toast(`Saved “${name}”`); await load.reload(); }} />}
    </>
  );
}

function WebhookDialog({ webhook, onClose, onSaved }: { webhook: Webhook; onClose: () => void; onSaved: (name: string) => Promise<void> }) {
  const [w, setW] = useState(webhook);
  const [error, setError] = useState("");
  const save = async () => {
    setError("");
    try {
      await api.webhooks.save(w);
    } catch (e) {
      setError(errorText(e));
      return;
    }
    await onSaved(w.name);
  };
  return (
    <Dialog title={webhook.id ? "Edit webhook" : "New webhook"} onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button kind="primary" disabled={!w.name.trim() || !w.url.trim()} onClick={save}>Save webhook</Button></>}>
      <Text label="Name" value={w.name} onValue={(name) => setW({ ...w, name })} />
      <Text label="Address" type="url" mono placeholder="https://example.com/hook" value={w.url} onValue={(url) => setW({ ...w, url })} />
      <Text label="Secret" mono value={w.secret} onValue={(secret) => setW({ ...w, secret })} hint="Used to sign every request, so the receiver can check where it came from." />
      <Check label="Active" checked={w.is_active} onChange={(is_active) => setW({ ...w, is_active })} />
      {error && <Notice level="error">{error}</Notice>}
    </Dialog>
  );
}
