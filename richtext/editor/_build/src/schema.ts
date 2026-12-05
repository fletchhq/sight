import {
  Schema,
  type DOMOutputSpec,
  type MarkSpec,
  type Node as PMNode,
  type NodeSpec,
  type TagParseRule,
} from "prosemirror-model";
import { type Align, type ClientConfig, type ElementKey, clampHeading, has } from "./config";

// The editor schema renders the configured classes in toDOM. No node or mark
// has a style attribute, and none writes one: the editor runs under a
// style-src 'self' CSP. Alignment is a class, and column widths do not exist.

type ClassAttrs = { class?: string };

function classes(cfg: ClientConfig, ...keys: (ElementKey | null)[]): ClassAttrs {
  const out = keys
    .map((k) => (k ? cfg.classes[k] : undefined))
    .filter((c): c is string => !!c && c.trim() !== "")
    .join(" ");
  return out ? { class: out } : {};
}

function alignClass(cfg: ClientConfig, align: unknown): string | undefined {
  if (align === "left" || align === "center" || align === "right") {
    const c = cfg.align[align as Align];
    return c || undefined;
  }
  return undefined;
}

function cellAttrs(cfg: ClientConfig, key: ElementKey, node: PMNode): ClassAttrs {
  const base = classes(cfg, key).class;
  const a = alignClass(cfg, node.attrs.align);
  const c = [base, a].filter(Boolean).join(" ");
  return c ? { class: c } : {};
}

export function readAlign(dom: HTMLElement): Align | null {
  const attr = (dom.getAttribute("align") || "").toLowerCase();
  if (attr === "left" || attr === "center" || attr === "right") return attr;
  const ta = dom.style?.textAlign;
  if (ta === "left" || ta === "center" || ta === "right") return ta;
  return null;
}

export function isTaskList(node: PMNode): boolean {
  let task = false;
  node.forEach((child) => {
    if (child.attrs.checked != null) task = true;
  });
  return task;
}

function taskCheckbox(dom: HTMLElement): HTMLInputElement | null {
  return dom.querySelector(
    ":scope > input[type=checkbox], :scope > p:first-child > input[type=checkbox], :scope > span > input[type=checkbox]",
  );
}

export function buildSchema(cfg: ClientConfig): Schema {
  const nodes: Record<string, NodeSpec> = {
    doc: { content: "block+" },
    paragraph: {
      content: "inline*",
      group: "block",
      parseDOM: [{ tag: "p" }],
      toDOM: () => ["p", classes(cfg, "p"), 0],
    },
  };

  if (has(cfg, "heading")) {
    nodes.heading = {
      attrs: { level: { default: cfg.headings[0] } },
      content: "inline*",
      group: "block",
      defining: true,
      parseDOM: [1, 2, 3, 4, 5, 6].map((level) => ({
        tag: `h${level}`,
        attrs: { level: clampHeading(cfg, level) },
      })),
      toDOM: (node) => {
        const tag = `h${node.attrs.level}` as ElementKey;
        return [tag, classes(cfg, tag), 0];
      },
    };
  }

  if (has(cfg, "blockquote")) {
    nodes.blockquote = {
      content: "block+",
      group: "block",
      defining: true,
      parseDOM: [{ tag: "blockquote" }],
      toDOM: () => ["blockquote", classes(cfg, "blockquote"), 0],
    };
  }

  if (has(cfg, "hr")) {
    nodes.horizontal_rule = {
      group: "block",
      parseDOM: [{ tag: "hr" }],
      toDOM: () => ["hr", classes(cfg, "hr")],
    };
  }

  if (has(cfg, "codeBlock")) {
    nodes.code_block = {
      attrs: { language: { default: "" } },
      content: "text*",
      marks: "",
      group: "block",
      code: true,
      defining: true,
      parseDOM: [
        {
          tag: "pre",
          preserveWhitespace: "full",
          getAttrs: (dom: HTMLElement) => {
            const code = dom.querySelector("code");
            const m = /(?:^|\s)language-([A-Za-z0-9_+#.-]{1,32})(?:\s|$)/.exec(code?.className ?? "");
            return { language: m ? m[1] : "" };
          },
        },
      ],
      toDOM: (node) => {
        const codeAttrs: Record<string, string> = classes(cfg, "pre>code");
        if (node.attrs.language) {
          codeAttrs.class = [`language-${node.attrs.language}`, codeAttrs.class].filter(Boolean).join(" ");
        }
        return ["pre", classes(cfg, "pre"), ["code", codeAttrs, 0]];
      },
    };
  }

  const lists = has(cfg, "bulletList") || has(cfg, "orderedList") || has(cfg, "taskList");
  if (lists) {
    nodes.list_item = {
      attrs: { checked: { default: null } },
      content: "paragraph block*",
      defining: true,
      parseDOM: [
        {
          tag: "li",
          getAttrs: (dom: HTMLElement) => {
            if (!has(cfg, "taskList")) return { checked: null };
            const box = taskCheckbox(dom);
            return { checked: box ? box.hasAttribute("checked") || box.checked : null };
          },
        },
        { tag: "input", ignore: true } as TagParseRule,
      ],
      toDOM: (node): DOMOutputSpec => {
        if (node.attrs.checked == null) return ["li", classes(cfg, "li"), 0];
        const box: Record<string, string> = { type: "checkbox", contenteditable: "false", ...classes(cfg, "input.task") };
        if (node.attrs.checked) box.checked = "";
        return [
          "li",
          { ...classes(cfg, "li", "li.task"), "data-checked": node.attrs.checked ? "true" : "false" },
          ["span", { class: "rte-task-box", contenteditable: "false" }, ["input", box]],
          ["div", { class: "rte-task-body" }, 0],
        ];
      },
    };
    const bullet = has(cfg, "bulletList") || has(cfg, "taskList");
    const ordered = has(cfg, "orderedList");
    if (bullet) {
      nodes.bullet_list = {
        attrs: { tight: { default: true } },
        content: "list_item+",
        group: "block",
        parseDOM: [{ tag: "ul" }, ...(ordered ? [] : [{ tag: "ol" }])],
        toDOM: (node) => ["ul", isTaskList(node) ? classes(cfg, "ul", "ul.task") : classes(cfg, "ul"), 0],
      };
    }
    if (ordered) {
      nodes.ordered_list = {
        attrs: { start: { default: 1 }, tight: { default: true } },
        content: "list_item+",
        group: "block",
        parseDOM: [
          {
            tag: "ol",
            getAttrs: (dom: HTMLElement) => {
              const n = parseInt(dom.getAttribute("start") || "1", 10);
              return { start: Number.isFinite(n) && n >= 0 ? n : 1 };
            },
          },
          ...(bullet ? [] : [{ tag: "ul" }]),
        ],
        toDOM: (node) => {
          const attrs: Record<string, string> = classes(cfg, "ol");
          if (node.attrs.start !== 1) attrs.start = String(node.attrs.start);
          return ["ol", attrs, 0];
        },
      };
    }
  }

  if (has(cfg, "table")) {
    const cell = (tag: "th" | "td", role: string): NodeSpec => ({
      attrs: {
        align: { default: null },
        colspan: { default: 1 },
        rowspan: { default: 1 },
        colwidth: { default: null },
      },
      content: "inline*",
      tableRole: role,
      isolating: true,
      parseDOM: [{ tag, getAttrs: (dom: HTMLElement) => ({ align: readAlign(dom) }) }],
      toDOM: (node) => [tag, cellAttrs(cfg, tag, node), 0],
    });
    nodes.table = {
      content: "table_row+",
      tableRole: "table",
      isolating: true,
      group: "block",
      parseDOM: [{ tag: "table" }],
      toDOM: () => ["table", classes(cfg, "table"), ["tbody", classes(cfg, "tbody"), 0]],
    };
    nodes.table_row = {
      content: "(table_cell | table_header)*",
      tableRole: "row",
      parseDOM: [{ tag: "tr" }],
      toDOM: () => ["tr", classes(cfg, "tr"), 0],
    };
    nodes.table_header = cell("th", "header_cell");
    nodes.table_cell = cell("td", "cell");
  }

  nodes.text = { group: "inline" };

  if (has(cfg, "image")) {
    nodes.image = {
      inline: true,
      group: "inline",
      draggable: true,
      attrs: { src: {}, alt: { default: "" }, title: { default: null } },
      parseDOM: [
        {
          tag: "img[src]",
          // Pasted data: and blob: images never reach the server; files go
          // through the upload flow instead.
          getAttrs: (dom: HTMLElement) =>
            /^\s*(data|blob):/i.test(dom.getAttribute("src") || "")
              ? false
              : { src: dom.getAttribute("src"), alt: dom.getAttribute("alt") || "", title: dom.getAttribute("title") },
        },
      ],
      toDOM: (node) => {
        const attrs: Record<string, string> = { src: node.attrs.src, alt: node.attrs.alt, ...classes(cfg, "img") };
        if (node.attrs.title) attrs.title = node.attrs.title;
        return ["img", attrs];
      },
    };
  }

  if (has(cfg, "hardBreak")) {
    nodes.hard_break = {
      inline: true,
      group: "inline",
      selectable: false,
      parseDOM: [{ tag: "br" }],
      toDOM: () => ["br"],
    };
  }

  const marks: Record<string, MarkSpec> = {};
  if (has(cfg, "link")) {
    marks.link = {
      attrs: { href: {}, title: { default: null } },
      inclusive: false,
      parseDOM: [
        {
          tag: "a[href]",
          getAttrs: (dom: HTMLElement) => ({ href: dom.getAttribute("href"), title: dom.getAttribute("title") }),
        },
      ],
      toDOM: (mark) => {
        const attrs: Record<string, string> = { href: mark.attrs.href, ...classes(cfg, "a") };
        if (mark.attrs.title) attrs.title = mark.attrs.title;
        return ["a", attrs, 0];
      },
    };
  }
  if (has(cfg, "bold")) {
    marks.strong = {
      parseDOM: [
        { tag: "strong" },
        // Google Docs wraps a whole paste in <b style="font-weight:normal">.
        { tag: "b", getAttrs: (dom: HTMLElement) => dom.style.fontWeight !== "normal" && null },
        { style: "font-weight=400", clearMark: (m) => m.type.name === "strong" },
        { style: "font-weight", getAttrs: (v: string) => /^(bold(er)?|[5-9]\d{2,})$/.test(v) && null },
      ],
      toDOM: () => ["strong", classes(cfg, "strong"), 0],
    };
  }
  if (has(cfg, "italic")) {
    marks.em = {
      parseDOM: [
        { tag: "em" },
        { tag: "i" },
        { style: "font-style=italic" },
        { style: "font-style=normal", clearMark: (m) => m.type.name === "em" },
      ],
      toDOM: () => ["em", classes(cfg, "em"), 0],
    };
  }
  if (has(cfg, "underline") && cfg.mode === "html") {
    marks.underline = {
      parseDOM: [{ tag: "u" }, { style: "text-decoration=underline" }],
      toDOM: () => ["u", classes(cfg, "u"), 0],
    };
  }
  if (has(cfg, "strike")) {
    marks.strike = {
      parseDOM: [{ tag: "del" }, { tag: "s" }, { tag: "strike" }, { style: "text-decoration=line-through" }],
      toDOM: () => ["del", classes(cfg, "del"), 0],
    };
  }
  if (has(cfg, "code")) {
    marks.code = {
      code: true,
      parseDOM: [{ tag: "code" }],
      toDOM: () => ["code", classes(cfg, "code"), 0],
    };
  }

  return new Schema({ nodes, marks });
}
