// Turning an edited document back into template source.

const VARS = /\{\{.*?\}\}/gs;

export const variables = (s: string): string[] => s.match(VARS) ?? [];

/**
 * Serializes a document the way the source was written: a full document stays
 * one, a fragment stays a fragment.
 */
export function serialize(doc: Document, source: string): string {
  if (/<html[\s>]/i.test(source) || /<body[\s>]/i.test(source)) {
    const doctype = source.match(/^\s*<!doctype[^>]*>\s*/i)?.[0] ?? "";
    return doctype + doc.documentElement.outerHTML;
  }
  return doc.head.innerHTML + doc.body.innerHTML;
}

/**
 * Whether the browser keeps the template variables where they are. It moves
 * text such as {{if}} out of tables, which would silently break the template.
 */
export function survives(doc: Document, source: string): boolean {
  const unescape = (s: string) => s.replaceAll("&amp;", "&").replaceAll("&lt;", "<").replaceAll("&gt;", ">").replaceAll("&quot;", '"').replaceAll("&nbsp;", "\u00a0");
  return variables(unescape(serialize(doc, source))).join() === variables(unescape(source)).join();
}
