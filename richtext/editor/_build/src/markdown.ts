import markdownit, { type MarkdownIt, type StateCore, type Token } from "markdown-it";
import {
  MarkdownParser,
  MarkdownSerializer,
  type MarkdownSerializerState,
  type ParseSpec,
  defaultMarkdownSerializer,
} from "prosemirror-markdown";
import type { Node as PMNode, Schema } from "prosemirror-model";
import { type ClientConfig, clampHeading, has } from "./config";

// GFM parsing and canonical GFM serialization for the editor schema.
//
// Canonical forms: ATX headings, "-" bullets, "1." ordered lists, ** for
// bold, _ for italic, ~~ for strike, backtick fences with the language,
// pipe tables with :-- :-: --: delimiters, and "- [ ]" / "- [x]" tasks.

export interface ParseResult {
  doc: PMNode;
  // lossy is true when the source holds constructs the rich view drops,
  // such as raw HTML. The editor then keeps the source untouched.
  lossy: boolean;
}

const taskPrefix = /^\[([ xX])\][ \t]+/;

// taskLists marks list items whose first paragraph starts with "[ ] " or
// "[x] " (the GFM task list item extension) and strips the marker.
function taskLists(state: StateCore): void {
  const tokens = state.tokens;
  for (let i = 0; i + 2 < tokens.length; i++) {
    if (tokens[i].type !== "list_item_open") continue;
    if (tokens[i + 1].type !== "paragraph_open" || tokens[i + 2].type !== "inline") continue;
    const inline = tokens[i + 2];
    const first = inline.children?.[0];
    const m = taskPrefix.exec(inline.content);
    if (!m || !first || first.type !== "text") continue;
    const fm = taskPrefix.exec(first.content);
    if (!fm) continue;
    first.content = first.content.slice(fm[0].length);
    inline.content = inline.content.slice(m[0].length);
    tokens[i].meta = { ...(tokens[i].meta ?? {}), checked: m[1] !== " " };
  }
}

function dropTokens(types: Set<string>) {
  const keep = (list: Token[]): Token[] =>
    list.filter((t) => {
      if (t.children) t.children = keep(t.children);
      return !types.has(t.type);
    });
  return (state: StateCore): void => {
    state.tokens = keep(state.tokens);
  };
}

function lossyMarker(state: StateCore): void {
  const walk = (list: Token[]): boolean =>
    list.some((t) => t.type === "html_block" || t.type === "html_inline" || (t.children ? walk(t.children) : false));
  if (walk(state.tokens)) (state.env as { lossy?: boolean }).lossy = true;
}

function cellAlign(tok: Token): string | null {
  const m = /text-align:\s*(left|center|right)/.exec(String(tok.attrGet("style") ?? ""));
  return m ? m[1] : null;
}

function listIsTight(tokens: Token[], i: number): boolean {
  while (++i < tokens.length) {
    if (tokens[i].type !== "list_item_open") return tokens[i].hidden;
  }
  return false;
}

export function buildTokenizer(cfg: ClientConfig): MarkdownIt {
  const md = markdownit("default", { html: true, linkify: false });
  const off: string[] = [];
  if (!has(cfg, "table")) off.push("table");
  if (!has(cfg, "strike")) off.push("strikethrough");
  if (!has(cfg, "image")) off.push("image");
  if (!has(cfg, "link")) off.push("link", "autolink");
  if (!has(cfg, "code")) off.push("backticks");
  if (!has(cfg, "codeBlock")) off.push("fence", "code");
  if (!has(cfg, "blockquote")) off.push("blockquote");
  if (!has(cfg, "hr")) off.push("hr");
  if (!has(cfg, "heading")) off.push("heading", "lheading");
  if (!has(cfg, "bulletList") && !has(cfg, "orderedList") && !has(cfg, "taskList")) off.push("list");
  if (!has(cfg, "bold") && !has(cfg, "italic")) off.push("emphasis");
  md.disable(off, true);

  if (has(cfg, "taskList")) md.core.ruler.push("sight_task_lists", taskLists);
  md.core.ruler.push("sight_lossy", lossyMarker);
  const drop = new Set(["thead_open", "thead_close", "tbody_open", "tbody_close", "html_block", "html_inline"]);
  if (!has(cfg, "bold")) drop.add("strong_open").add("strong_close");
  if (!has(cfg, "italic")) drop.add("em_open").add("em_close");
  md.core.ruler.push("sight_drop", dropTokens(drop));
  return md;
}

export function buildParser(schema: Schema, cfg: ClientConfig): MarkdownParser {
  const tokens: Record<string, ParseSpec> = { paragraph: { block: "paragraph" } };

  if (schema.nodes.heading) {
    tokens.heading = {
      block: "heading",
      getAttrs: (tok) => ({ level: clampHeading(cfg, Number(tok.tag.slice(1))) }),
    };
  }
  if (schema.nodes.blockquote) tokens.blockquote = { block: "blockquote" };
  if (schema.nodes.horizontal_rule) tokens.hr = { node: "horizontal_rule" };
  if (schema.nodes.code_block) {
    const lang = (tok: Token) => ({ language: (tok.info || "").trim().split(/\s+/)[0] || "" });
    tokens.code_block = { block: "code_block", noCloseToken: true };
    tokens.fence = { block: "code_block", getAttrs: lang, noCloseToken: true };
  }
  if (schema.nodes.list_item) {
    tokens.list_item = {
      block: "list_item",
      getAttrs: (tok) => ({ checked: typeof tok.meta?.checked === "boolean" ? tok.meta.checked : null }),
    };
    const bullet = schema.nodes.bullet_list ? "bullet_list" : "ordered_list";
    const ordered = schema.nodes.ordered_list ? "ordered_list" : "bullet_list";
    tokens.bullet_list = { block: bullet, getAttrs: (_t, ts, i) => ({ tight: listIsTight(ts, i) }) };
    tokens.ordered_list = {
      block: ordered,
      getAttrs: (tok, ts, i) =>
        ordered === "ordered_list"
          ? { start: Number(tok.attrGet("start") || 1), tight: listIsTight(ts, i) }
          : { tight: listIsTight(ts, i) },
    };
  }
  if (schema.nodes.table) {
    tokens.table = { block: "table" };
    tokens.tr = { block: "table_row" };
    tokens.th = { block: "table_header", getAttrs: (tok) => ({ align: cellAlign(tok) }) };
    tokens.td = { block: "table_cell", getAttrs: (tok) => ({ align: cellAlign(tok) }) };
  }
  if (schema.nodes.image) {
    tokens.image = {
      node: "image",
      getAttrs: (tok) => ({
        src: tok.attrGet("src"),
        title: tok.attrGet("title") || null,
        alt: (tok.children?.[0]?.content as string | undefined) || "",
      }),
    };
  }
  tokens.hardbreak = schema.nodes.hard_break ? { node: "hard_break" } : { ignore: true, noCloseToken: true };
  if (schema.marks.em) tokens.em = { mark: "em" };
  if (schema.marks.strong) tokens.strong = { mark: "strong" };
  if (schema.marks.strike) tokens.s = { mark: "strike" };
  if (schema.marks.link) {
    tokens.link = {
      mark: "link",
      getAttrs: (tok) => ({ href: tok.attrGet("href"), title: tok.attrGet("title") || null }),
    };
  }
  if (schema.marks.code) tokens.code_inline = { mark: "code", noCloseToken: true };

  return new MarkdownParser(schema, buildTokenizer(cfg), tokens);
}

export function parseMarkdown(parser: MarkdownParser, src: string): ParseResult {
  const env: { lossy?: boolean } = {};
  const doc = parser.parse(src, env);
  return { doc, lossy: !!env.lossy };
}

const d = defaultMarkdownSerializer;

function fenceFor(text: string): string {
  let longest = 2;
  for (const m of text.matchAll(/`+/g)) longest = Math.max(longest, m[0].length);
  return "`".repeat(longest + 1);
}

function inlineMarkdown(serializer: MarkdownSerializer, schema: Schema, cell: PMNode): string {
  const doc = schema.node("doc", null, [schema.node("paragraph", null, cell.content)]);
  return serializer
    .serialize(doc)
    .replace(/\\\n|\n+/g, " ")
    .replace(/\|/g, "\\|")
    .trim();
}

function delimiter(align: unknown): string {
  switch (align) {
    case "left":
      return ":--";
    case "center":
      return ":-:";
    case "right":
      return "--:";
    default:
      return "---";
  }
}

// adjacentLists counts the lists of the same type directly before this one.
// CommonMark merges adjacent lists that share a marker, so every other one
// uses the alternate marker ("*" or ")") to stay a separate list.
function adjacentLists(node: PMNode, parent: PMNode, index: number): number {
  let n = 0;
  while (index - n - 1 >= 0 && parent.child(index - n - 1).type === node.type) n++;
  return n;
}

export function buildSerializer(schema: Schema): MarkdownSerializer {
  const serializer: MarkdownSerializer = new MarkdownSerializer(
    {
      ...d.nodes,
      code_block(state, node) {
        const fence = fenceFor(node.textContent);
        state.write(fence + (node.attrs.language || "") + "\n");
        state.text(node.textContent, false);
        state.ensureNewLine();
        state.write(fence);
        state.closeBlock(node);
      },
      horizontal_rule(state, node) {
        state.write("---");
        state.closeBlock(node);
      },
      bullet_list(state, node, parent, index) {
        const bullet = adjacentLists(node, parent, index) % 2 ? "* " : "- ";
        state.renderList(node, "  ", () => bullet);
      },
      ordered_list(state, node, parent, index) {
        const start: number = node.attrs.start ?? 1;
        const delim = adjacentLists(node, parent, index) % 2 ? ") " : ". ";
        const maxW = String(start + node.childCount - 1).length;
        state.renderList(node, " ".repeat(maxW + 2), (i) => {
          const n = String(start + i);
          return " ".repeat(maxW - n.length) + n + delim;
        });
      },
      list_item(state, node) {
        if (node.attrs.checked != null) state.write(node.attrs.checked ? "[x] " : "[ ] ");
        state.renderContent(node);
      },
      table(state, node) {
        const rows: string[][] = [];
        const aligns: unknown[] = [];
        node.forEach((row, _o, r) => {
          const cells: string[] = [];
          row.forEach((cell, _co, c) => {
            if (r === 0) aligns[c] = cell.attrs.align;
            cells.push(inlineMarkdown(serializer, schema, cell));
          });
          rows.push(cells);
        });
        const width = Math.max(...rows.map((r) => r.length));
        const line = (cells: string[]) =>
          "| " + Array.from({ length: width }, (_, i) => cells[i] ?? "").join(" | ") + " |";
        const out = [line(rows[0] ?? []), line(Array.from({ length: width }, (_, i) => delimiter(aligns[i])))];
        for (const r of rows.slice(1)) out.push(line(r));
        state.write(out.join("\n"));
        state.closeBlock(node);
      },
      table_row() {},
      table_header() {},
      table_cell() {},
    },
    {
      ...d.marks,
      em: { open: "_", close: "_", mixable: true, expelEnclosingWhitespace: true },
      strong: { open: "**", close: "**", mixable: true, expelEnclosingWhitespace: true },
      strike: { open: "~~", close: "~~", mixable: true, expelEnclosingWhitespace: true },
      underline: { open: "", close: "" },
    },
  );
  return serializer;
}

export function serializeMarkdown(serializer: MarkdownSerializer, doc: PMNode): string {
  return serializer.serialize(doc, { tightLists: true });
}

export type { MarkdownSerializerState };
