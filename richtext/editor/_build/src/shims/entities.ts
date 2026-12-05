// Stands in for the "entities" package, whose full named-entity table would
// be a fifth of the bundle. markdown-it calls this only with a matched
// "&name;" reference; an inert DOMParser document decodes it. Outside a
// browser the reference is left as typed, which is also what the Markdown
// source keeps.
let parser: DOMParser | undefined;

export function decodeHTMLStrict(ref: string): string {
  if (typeof DOMParser === "undefined") return ref;
  parser ??= new DOMParser();
  return parser.parseFromString(ref, "text/html").documentElement.textContent || ref;
}
