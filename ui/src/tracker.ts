const TRACKER = "{{.Tracker}}";

export const hasTracker = (html: string): boolean => /\{\{\s*\.(Tracker|TrackingURL)\s*\}\}/.test(html);

/** Adds the tracking image at the end of the message, or removes it. */
export function setTracker(html: string, on: boolean): string {
  if (!on) return html.replaceAll(TRACKER, "");
  if (hasTracker(html)) return html;
  const end = html.toLowerCase().lastIndexOf("</body>");
  return end === -1 ? html + TRACKER : html.slice(0, end) + TRACKER + html.slice(end);
}
