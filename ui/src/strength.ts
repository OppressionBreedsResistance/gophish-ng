// Password strength, loaded only where a password is chosen.
import { ZxcvbnFactory } from "@zxcvbn-ts/core";
import * as common from "@zxcvbn-ts/language-common";
import * as en from "@zxcvbn-ts/language-en";

const zxcvbn = new ZxcvbnFactory({
  dictionary: { ...common.dictionary, ...en.dictionary },
  graphs: common.adjacencyGraphs,
  translations: en.translations,
});
const LABELS = ["Very weak", "Weak", "Fair", "Good", "Strong"] as const;

export function strength(password: string): { score: number; label: string } {
  const score = zxcvbn.check(password.slice(0, 100)).score;
  return { score, label: LABELS[score] };
}
