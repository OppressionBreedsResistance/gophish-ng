import assert from "node:assert/strict";
import { test } from "node:test";
import { preflight, uniquePeople } from "../src/preflight.ts";
import { emptyPerson } from "../src/recipients.ts";
import type { CampaignConfig } from "../src/types.ts";

const now = new Date("2026-12-28T12:00:00Z");
const person = { ...emptyPerson(), email: "a@firma.pl", first_name: "Ala", phone: "+48500" };
const good = (): CampaignConfig => ({
  name: "Test", campaign_type: "email", url: "https://portal.example.com/", host_attachment: false, launch_date: "", send_by_date: "",
  groups: [{ name: "G", num_targets: 1 }], recipients: 1,
  template: { name: "T", envelope_sender: "HR <hr@example.com>", subject: "S", text: "", html: "{{.FirstName}} {{.URL}} {{.Tracker}}", attachments: [] },
  page: { name: "P", html: "<form>", capture_credentials: true, capture_passwords: false, redirect_url: "" },
  smtp: { name: "M", host: "smtp:587", username: "", from_address: "noreply@example.com", ignore_cert_errors: false, headers: [] },
});
const texts = (c: CampaignConfig, people = [person], readCode = true) => preflight(c, people, now, readCode).map((x) => `${x.level}: ${x.text}`).join("\n");

test("a complete campaign has nothing to report", () => assert.equal(texts(good()), ""));

test("reports what is missing", () => {
  const out = texts({ ...good(), name: " ", url: "", groups: [], template: undefined, page: undefined, smtp: undefined }, []);
  for (const t of ["name", "landing page", "email template", "sending profile", "URL", "group"]) assert.match(out, new RegExp(`error:.*${t}`));
});

test("checks the link", () => {
  assert.match(texts({ ...good(), url: "portal.example.com" }), /error: The link is not a complete/);
  assert.match(texts({ ...good(), url: "http://192.168.1.5" }), /can't reach/);
  assert.match(texts({ ...good(), url: "https://a.pl/?keyname=x" }), /error: Remove “keyname”/);
});

test("compares the visible sender with the real one", () => {
  const c = good();
  c.template!.envelope_sender = "HR <hr@firma.pl>";
  assert.match(texts(c), /visible sender uses firma.pl, but the email is sent from example.com/);
});

test("warns when a used field is empty", () => {
  assert.match(texts(good(), [person, { ...person, email: "b@firma.pl", first_name: "" }]), /first name, but 1 recipient has none/);
});

test("checks the schedule", () => {
  assert.match(texts({ ...good(), send_by_date: "2026-12-28T11:00:00Z" }), /error: The end of sending/);
  assert.equal(texts({ ...good(), send_by_date: "2026-12-28T13:00:00Z" }), "");
});

test("an SMS campaign needs no template or profile", () => {
  assert.equal(texts({ ...good(), campaign_type: "sms", template: undefined, smtp: undefined }), "");
  assert.match(texts({ ...good(), campaign_type: "sms" }, [{ ...person, phone: "" }]), /no phone number/);
});

test("hosting needs an attachment", () => assert.match(texts({ ...good(), host_attachment: true }), /error: “Host the attachment”/));

test("removes repeated addresses like the server", () => assert.equal(uniquePeople([person, person, { ...person, email: "A@Firma.pl" }]).length, 1));

test("a Google account has to be connected, and shows its own address", () => {
  const c = good();
  Object.assign(c.smtp!, { auth_type: "google", username: "jan@gmail.com", from_address: "jan@gmail.com", not_connected: true });
  const out = texts(c);
  assert.match(out, /error: The sending profile isn't connected/);
  assert.match(out, /warn: Gmail will show jan@gmail.com as the sender, unless hr@example.com is an alias/);
  assert.doesNotMatch(out, /SPF/);
  c.template!.envelope_sender = "Jan <Jan@gmail.com>";
  c.smtp!.not_connected = false;
  assert.equal(texts(c), "");
});

test("saving passwords takes a read code", () => {
  const c = { ...good(), page: { ...good().page!, capture_passwords: true } };
  assert.match(texts(c), /^info: .*encrypted/);
  assert.match(texts(c, [person], false), /^error: .*read code/);
});
