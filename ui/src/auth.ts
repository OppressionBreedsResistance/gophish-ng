// The set-a-new-password page is rendered by the server; this adds the
// strength meter to it.
const input = document.querySelector<HTMLInputElement>("input[data-strength]");
const meter = document.getElementById("strength");

input?.addEventListener("input", async () => {
  const { strength } = await import("./strength.ts");
  const { score, label } = strength(input.value);
  meter!.hidden = !input.value;
  meter!.dataset.score = String(score);
  meter!.querySelector("span")!.textContent = label;
});
