import { useState } from "preact/hooks";
import { api, type TestEmail } from "../api.ts";
import { errorText } from "../lib.ts";
import { emptyPerson, isValidEmail } from "../recipients.ts";
import type { Person } from "../types.ts";
import { Button, Dialog, Notice, Text, toast } from "../ui.tsx";

const KEY = "gophish.testRecipient";

/** Sends one real email, to an address typed in by the user. */
export function TestEmailDialog({ request, onClose }: { request: Omit<TestEmail, keyof Person>; onClose: () => void }) {
  const [p, setP] = useState<Person>(() => ({ ...emptyPerson(), ...(JSON.parse(sessionStorage.getItem(KEY) ?? "{}") as Partial<Person>) }));
  const [error, setError] = useState("");
  const set = (k: keyof Person) => (v: string) => setP({ ...p, [k]: v });
  const send = async () => {
    setError("");
    sessionStorage.setItem(KEY, JSON.stringify(p));
    try {
      await api.sendTest({ ...request, ...p });
      toast(`Test email sent to ${p.email}`);
      onClose();
    } catch (e) {
      setError(errorText(e));
    }
  };
  return (
    <Dialog title="Send a test email" onClose={onClose} footer={<><Button onClick={onClose}>Cancel</Button><Button kind="primary" icon="send" disabled={!isValidEmail(p.email)} onClick={send}>Send test</Button></>}>
      <div class="form two">
        <Text label="Email address" type="email" mono wide value={p.email} onValue={set("email")} autofocus />
        <Text label="First name" value={p.first_name} onValue={set("first_name")} />
        <Text label="Last name" value={p.last_name} onValue={set("last_name")} />
        <Text label="Position" wide value={p.position} onValue={set("position")} />
      </div>
      {error && <Notice level="error">{error}</Notice>}
    </Dialog>
  );
}
