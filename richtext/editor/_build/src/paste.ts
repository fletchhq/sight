// cleanPastedHTML strips the markup Word, Outlook, and Google Docs add to
// clipboard HTML before the schema's parse rules see it. The parse rules then
// drop anything else they do not know, and the server sanitizes again.
export function cleanPastedHTML(html: string): string {
  let out = html;
  // Google Docs wraps the whole paste in <b style="font-weight:normal" id="docs-internal-guid-…">.
  const guid = /<b\b[^>]*\bid="docs-internal-guid-[^"]*"[^>]*>/i;
  if (guid.test(out)) {
    out = out.replace(guid, "");
    const close = out.lastIndexOf("</b>");
    if (close >= 0) out = out.slice(0, close) + out.slice(close + 4);
  }
  return out
    .replace(/<!--\[if[\s\S]*?<!\[endif\]-->/gi, "")
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/<(style|script|xml|template)\b[\s\S]*?<\/\1\s*>/gi, "")
    .replace(/<\/?(meta|link|o:p|w:[a-z]+|m:[a-z]+|v:[a-z]+)\b[^>]*>/gi, "")
    .replace(/\s(class|style|lang|id)="([^"]*)"/gi, (attr, name: string, value: string) =>
      // Keep only the formatting styles the parse rules read; mso-* is Office noise.
      name.toLowerCase() === "style" && /font-weight|font-style|text-decoration|text-align/i.test(value) && !/mso-/i.test(value)
        ? attr
        : "",
    );
}
