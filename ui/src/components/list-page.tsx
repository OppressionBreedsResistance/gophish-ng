import { errorText } from "../lib.ts";
import { Button, confirm, toast } from "../ui.tsx";

type RowActionsProps = { name: string; what: string; href?: string; onEdit?: () => void; copyHref?: string; remove: () => Promise<unknown>; reload: () => Promise<void>; warning?: string };

/** The edit, copy and delete buttons at the end of a list row. */
export function RowActions({ name, what, href, onEdit, copyHref, remove, reload, warning }: RowActionsProps) {
  const del = async () => {
    const ok = await confirm({ title: `Delete “${name}”?`, body: <p>{warning ?? `This deletes the ${what} for good.`}</p>, action: "Delete", danger: true, run: remove });
    if (!ok) return;
    toast(`Deleted “${name}”`);
    await reload().catch((e: unknown) => toast(errorText(e), "bad"));
  };
  return (
    <div class="row-actions">
      <Button kind="quiet" icon="pencil" label={`Edit ${name}`} href={href} onClick={onEdit} />
      {copyHref && <Button kind="quiet" icon="copy" label={`Copy ${name}`} href={copyHref} />}
      <Button kind="quiet" icon="trash" label={`Delete ${name}`} onClick={() => void del()} />
    </div>
  );
}

/** Loads the object a form edits: an existing one, a copy (?copy=ID) or a new one. */
export async function loadForForm<V extends { id: number; name: string }>(id: number, get: (id: number) => Promise<V>, blank: V): Promise<V> {
  if (id) return get(id);
  const copy = Number(new URLSearchParams(location.search).get("copy"));
  if (!copy) return blank;
  const v = await get(copy);
  return { ...v, id: 0, name: `Copy of ${v.name}` };
}
