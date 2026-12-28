import assert from "node:assert/strict";
import { test } from "node:test";
import { checkPeople, cleanEmail, decodeFile, emptyPerson, isValidEmail, parsePeople } from "../src/recipients.ts";

const people = (...emails: string[]) => emails.map((email) => ({ ...emptyPerson(), email }));

test("validates addresses", () => {
  for (const ok of ["a@b.pl", "jan.nowak+x@sub.firma.com.pl", "user@localhost"]) assert.ok(isValidEmail(ok), ok);
  for (const bad of ["", "jan", "jan@", "@b.pl", "jan.@b.pl", "ja n@b.pl", "a@@b.pl", "a@b..pl", "a@b.pl,"]) assert.ok(!isValidEmail(bad), bad);
  assert.equal(cleanEmail(" Jan Nowak <jan@b.pl> "), "jan@b.pl");
  assert.equal(cleanEmail("\u200bjan@b.pl\u00a0"), "jan@b.pl");
});

test("finds duplicates regardless of letter case", () => {
  const r = checkPeople(people("a@b.pl", "c@b.pl", "A@B.pl"));
  assert.deepEqual(r[2], [{ level: "error", text: "Duplicate of row 1" }]);
  assert.deepEqual(r[0], []);
});

test("suggests the right domain", () => {
  assert.equal(checkPeople(people("jan@gmial.com"))[0]![0]!.fix, "jan@gmail.com");
  const list = people("a@example-firma.pl", "b@example-firma.pl", "c@example-firma.pl", "d@example-firma.pl", "e@exmaple-firma.pl");
  assert.equal(checkPeople(list)[4]![0]!.fix, "e@example-firma.pl");
  // Real, similar domains are left alone.
  assert.deepEqual(checkPeople(people("a@wp.pl", "a@op.pl", "a@vp.pl", "a@o2.pl")).flat(), []);
});

test("points out an address outside the usual domain", () => {
  const list = people("a@firma.pl", "b@firma.pl", "c@firma.pl", "d@firma.pl", "e@firma.pl", "x@inna-spolka.com");
  assert.deepEqual(checkPeople(list)[5], [{ level: "info", text: "Most addresses use firma.pl" }]);
});

test("reads a CSV exported by the old panel", () => {
  const r = parsePeople('First Name,Last Name,Email,Position,Phone\nJan,Nowak,jan@b.pl,"Kierownik, dział IT",+48500\n');
  assert.deepEqual(r.people, [{ first_name: "Jan", last_name: "Nowak", email: "jan@b.pl", position: "Kierownik, dział IT", phone: "+48500" }]);
});

test("reads a file saved by Polish Excel", () => {
  // "Imię;Nazwisko;E-mail;Dział\r\nŻaneta;Łoś;z@b.pl;HR" in windows-1250
  const bytes = Uint8Array.from([0x49, 0x6d, 0x69, 0xea, 0x3b, ...Buffer.from("Nazwisko;E-mail;Dzia"), 0xb3, 0x0d, 0x0a, 0xaf, ...Buffer.from("aneta;"), 0xa3, 0x6f, 0x9c, ...Buffer.from(";z@b.pl;HR")]);
  const r = parsePeople(decodeFile(bytes.buffer));
  assert.equal(r.people[0]!.first_name, "Żaneta");
  assert.equal(r.people[0]!.last_name, "Łoś");
  assert.equal(r.people[0]!.email, "z@b.pl");
  assert.deepEqual(r.ignored, ["Dział"]);
});

test("reads a bare list and keeps broken rows visible", () => {
  const r = parsePeople("a@b.pl\nnot-an-address\nc@b.pl");
  assert.equal(r.hasHeader, false);
  assert.deepEqual(r.people.map((p) => p.email), ["a@b.pl", "not-an-address", "c@b.pl"]);
  assert.deepEqual(parsePeople("nothing here").people, []);
});

test("copes with a large list", () => {
  const list = people(...Array.from({ length: 20000 }, (_, i) => `user${i}@firma${i % 500}.pl`));
  const start = performance.now();
  checkPeople(list);
  assert.ok(performance.now() - start < 3000);
});

test("prefers the column that is called Email", () => {
  const r = parsePeople("Email opt-in,Manager's email,Email,First Name\nyes,boss@b.pl,jan@b.pl,Jan");
  assert.equal(r.people[0]!.email, "jan@b.pl");
  assert.deepEqual(r.ignored, ["Email opt-in", "Manager's email"]);
});

test("reports a quotation mark that is never closed", () => {
  const r = parsePeople('Email,Position\na@b.pl,"Boss\nb@b.pl,Clerk\nc@b.pl,Clerk');
  assert.match(r.problem!, /row 2/);
  assert.equal(parsePeople('Email,Position\na@b.pl,"Boss, IT"').problem, undefined);
});
