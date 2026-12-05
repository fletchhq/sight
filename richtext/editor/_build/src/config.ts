// ClientConfig mirrors richtext.Renderer.ClientConfig on the Go side. The
// editor reads it from the data-config attribute of its mount element.

export type Mode = "markdown" | "html";

export type Feature =
  | "bold"
  | "italic"
  | "underline"
  | "strike"
  | "code"
  | "link"
  | "image"
  | "heading"
  | "bulletList"
  | "orderedList"
  | "taskList"
  | "blockquote"
  | "codeBlock"
  | "hr"
  | "table"
  | "hardBreak";

export type ElementKey =
  | "h1" | "h2" | "h3" | "h4" | "h5" | "h6"
  | "p" | "ul" | "ol" | "li" | "blockquote" | "hr"
  | "pre" | "pre>code" | "code" | "a" | "img"
  | "table" | "thead" | "tbody" | "tr" | "th" | "td"
  | "strong" | "em" | "del" | "u"
  | "ul.task" | "li.task" | "input.task";

export type Align = "left" | "center" | "right";

export interface ClientConfig {
  mode: Mode;
  features: Feature[];
  headings: number[];
  classes: Partial<Record<ElementKey, string>>;
  align: Partial<Record<Align, string>>;
  links: {
    schemes: string[];
    siteHosts: string[];
    target: "" | "_blank";
    rel: string;
  };
  images: {
    hosts: string[];
    lazy: boolean;
  };
  maxBytes: number;
}

export const allFeatures: Feature[] = [
  "bold", "italic", "underline", "strike", "code", "link", "image", "heading",
  "bulletList", "orderedList", "taskList", "blockquote", "codeBlock", "hr",
  "table", "hardBreak",
];

// normalizeConfig fills the fields a partial or hand-written config leaves
// out, using the same defaults as the Go renderer.
export function normalizeConfig(raw: Partial<ClientConfig>): ClientConfig {
  const mode: Mode = raw.mode === "html" ? "html" : "markdown";
  const features = (raw.features ?? allFeatures).filter(
    (f) => allFeatures.includes(f) && !(mode === "markdown" && f === "underline"),
  );
  const headings = (raw.headings ?? [1, 2, 3, 4, 5, 6])
    .filter((n) => Number.isInteger(n) && n >= 1 && n <= 6)
    .sort((a, b) => a - b);
  return {
    mode,
    features,
    headings: headings.length ? headings : [1, 2, 3, 4, 5, 6],
    classes: raw.classes ?? {},
    align: raw.align ?? {},
    links: {
      schemes: raw.links?.schemes ?? ["http", "https", "mailto", "tel"],
      siteHosts: raw.links?.siteHosts ?? [],
      target: raw.links?.target === "_blank" ? "_blank" : "",
      rel: raw.links?.rel ?? "noopener noreferrer nofollow",
    },
    images: {
      hosts: raw.images?.hosts ?? [],
      lazy: raw.images?.lazy ?? true,
    },
    maxBytes: raw.maxBytes ?? 1 << 20,
  };
}

export function has(cfg: ClientConfig, f: Feature): boolean {
  return cfg.features.includes(f);
}

// clampHeading maps a level the config does not allow to the nearest deeper
// allowed level, or the deepest allowed one. The Go renderer uses the same rule.
export function clampHeading(cfg: ClientConfig, level: number): number {
  for (const l of cfg.headings) {
    if (l >= level) return l;
  }
  return cfg.headings[cfg.headings.length - 1];
}
