import type { Mark, Node as PMNode } from "prosemirror-model";

// The storage serializer writes the classless semantic HTML IR that HTML
// mode stores and that goldmark produces for Markdown mode. It never writes
// a configured class, a style, or an id: classes are a display concern and
// the server adds them at render time. The layout follows goldmark's output
// so the two sources compare equal after the server normalizes them.

function escText(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

function escAttr(s: string): string {
  return escText(s).replace(/"/g, "&quot;");
}

function attrs(list: [string, string | null | undefined][]): string {
  return list
    .filter(([, v]) => v != null)
    .map(([k, v]) => (v === "" ? ` ${k}=""` : ` ${k}="${escAttr(v as string)}"`))
    .join("");
}

function markOpen(mark: Mark): string {
  switch (mark.type.name) {
    case "strong":
      return "<strong>";
    case "em":
      return "<em>";
    case "underline":
      return "<u>";
    case "strike":
      return "<del>";
    case "code":
      return "<code>";
    case "link":
      return `<a${attrs([["href", mark.attrs.href], ["title", mark.attrs.title || null]])}>`;
    default:
      return "";
  }
}

const markTag: Record<string, string> = {
  strong: "strong",
  em: "em",
  underline: "u",
  strike: "del",
  code: "code",
  link: "a",
};

function inline(node: PMNode): string {
  let out = "";
  let open: readonly Mark[] = [];
  const closeTo = (keep: number) => {
    for (let i = open.length - 1; i >= keep; i--) {
      const tag = markTag[open[i].type.name];
      if (tag) out += `</${tag}>`;
    }
    open = open.slice(0, keep);
  };
  node.forEach((child) => {
    let keep = 0;
    while (keep < open.length && keep < child.marks.length && open[keep].eq(child.marks[keep])) keep++;
    closeTo(keep);
    for (const m of child.marks.slice(keep)) out += markOpen(m);
    open = child.marks;
    if (child.isText) {
      out += escText(child.text ?? "");
    } else if (child.type.name === "hard_break") {
      out += "<br>\n";
    } else if (child.type.name === "image") {
      out += `<img${attrs([
        ["src", child.attrs.src],
        ["alt", child.attrs.alt ?? ""],
        ["title", child.attrs.title || null],
      ])}>`;
    }
  });
  closeTo(0);
  return out;
}

function checkbox(checked: boolean): string {
  return checked ? '<input checked="" disabled="" type="checkbox"> ' : '<input disabled="" type="checkbox"> ';
}

function listItem(node: PMNode, tight: boolean): string {
  const task = node.attrs.checked != null ? checkbox(!!node.attrs.checked) : "";
  if (tight) {
    let out = "<li>";
    node.forEach((child, _o, i) => {
      if (child.type.name === "paragraph") {
        out += (i > 0 ? "\n" : "") + (i === 0 ? task : "") + inline(child);
      } else {
        out += (i === 0 ? task : "") + "\n" + block(child).replace(/\n$/, "");
      }
    });
    return out + (node.childCount > 1 && node.lastChild?.type.name !== "paragraph" ? "\n" : "") + "</li>\n";
  }
  let out = "<li>\n";
  node.forEach((child, _o, i) => {
    if (i === 0 && task && child.type.name === "paragraph") {
      out += `<p>${task}${inline(child)}</p>\n`;
    } else {
      out += block(child);
    }
  });
  return out + "</li>\n";
}

function table(node: PMNode): string {
  const rows: PMNode[] = [];
  node.forEach((r) => rows.push(r));
  const head =
    rows.length > 0 && rows[0].childCount > 0 && rows[0].content.content.every((c) => c.type.name === "table_header");
  const row = (r: PMNode, tag: "th" | "td") => {
    let out = "<tr>\n";
    r.forEach((c) => {
      const a = c.attrs.align;
      out += `<${tag}${attrs([["align", a === "left" || a === "center" || a === "right" ? a : null]])}>${inline(c)}</${tag}>\n`;
    });
    return out + "</tr>\n";
  };
  let out = "<table>\n";
  const body = head ? rows.slice(1) : rows;
  if (head) out += "<thead>\n" + row(rows[0], "th") + "</thead>\n";
  if (body.length) out += "<tbody>\n" + body.map((r) => row(r, "td")).join("") + "</tbody>\n";
  return out + "</table>\n";
}

function block(node: PMNode): string {
  switch (node.type.name) {
    case "paragraph":
      return `<p>${inline(node)}</p>\n`;
    case "heading":
      return `<h${node.attrs.level}>${inline(node)}</h${node.attrs.level}>\n`;
    case "blockquote":
      return `<blockquote>\n${children(node)}</blockquote>\n`;
    case "horizontal_rule":
      return "<hr>\n";
    case "code_block": {
      const lang = node.attrs.language ? attrs([["class", `language-${node.attrs.language}`]]) : "";
      let text = node.textContent;
      if (text && !text.endsWith("\n")) text += "\n";
      return `<pre><code${lang}>${escText(text)}</code></pre>\n`;
    }
    case "bullet_list":
    case "ordered_list": {
      const tag = node.type.name === "bullet_list" ? "ul" : "ol";
      const start = tag === "ol" && node.attrs.start !== 1 ? attrs([["start", String(node.attrs.start)]]) : "";
      let out = `<${tag}${start}>\n`;
      node.forEach((item) => (out += listItem(item, node.attrs.tight !== false)));
      return out + `</${tag}>\n`;
    }
    case "table":
      return table(node);
    default:
      return children(node);
  }
}

function children(node: PMNode): string {
  let out = "";
  node.forEach((child) => (out += block(child)));
  return out;
}

// toStorageHTML serializes a document to the classless HTML IR.
export function toStorageHTML(doc: PMNode): string {
  if (doc.childCount === 1 && doc.firstChild?.type.name === "paragraph" && doc.firstChild.childCount === 0) {
    return "";
  }
  return children(doc);
}
