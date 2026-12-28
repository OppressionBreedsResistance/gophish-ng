import { useEffect, useState } from "preact/hooks";
import { Text } from "../ui.tsx";

/** A field for choosing a new password, with a strength meter. */
export function NewPassword({ label, hint, value, onValue }: { label: string; hint?: string; value: string; onValue: (v: string) => void }) {
  const [s, setS] = useState<{ score: number; label: string }>();
  useEffect(() => {
    let current = true;
    if (value) void import("../strength.ts").then((m) => current && setS(m.strength(value)));
    return () => { current = false; };
  }, [value]);
  return (
    <div class="field">
      <Text label={label} hint={hint} type="password" autocomplete="new-password" value={value} onValue={onValue} />
      {value && s && <div class="strength" data-score={s.score}><i /><span>{s.label}</span></div>}
    </div>
  );
}
