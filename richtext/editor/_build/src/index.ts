import {
  baseKeymap,
  chainCommands,
  exitCode,
  lift,
  setBlockType,
  toggleMark,
  wrapIn,
} from "prosemirror-commands";
import { dropCursor } from "prosemirror-dropcursor";
import { gapCursor } from "prosemirror-gapcursor";
import { history, redo, undo } from "prosemirror-history";
import { InputRule, inputRules, textblockTypeInputRule, wrappingInputRule } from "prosemirror-inputrules";
import { keymap } from "prosemirror-keymap";
import { DOMParser as PMDOMParser, type MarkType, type Node as PMNode, type NodeType, type Schema } from "prosemirror-model";
import { liftListItem, sinkListItem, splitListItem, wrapInList } from "prosemirror-schema-list";
import { type Command, EditorState, Plugin } from "prosemirror-state";
import {
  addColumnAfter,
  addColumnBefore,
  addRowAfter,
  addRowBefore,
  deleteColumn,
  deleteRow,
  deleteTable,
  goToNextCell,
  setCellAttr,
  tableEditing,
  toggleHeaderRow,
} from "prosemirror-tables";
import { Decoration, DecorationSet, EditorView } from "prosemirror-view";
import { type ClientConfig, clampHeading } from "./config";
import { type Codec, cleanPastedHTML, createCodec } from "./core";
import "./editor.css";
import { registerWidget } from "./widget";

export interface MountOptions {
  // config is the ClientConfig object, or its JSON (the data-config value).
  config: Partial<ClientConfig> | string;
  value?: string;
  // input receives the serialized value after every edit, with a bubbling
  // input event, so form dirty tracking keeps working.
  input?: HTMLInputElement | HTMLTextAreaElement | null;
  placeholder?: string;
  readOnly?: boolean;
  attributes?: Record<string, string>;
  onChange?: (value: string) => void;
  // onUpdate runs after every transaction, edits and selection moves alike.
  onUpdate?: () => void;
  // onFiles receives image files pasted or dropped into the content; it
  // returns true when it takes them.
  onFiles?: (files: File[]) => boolean;
}

export interface RichTextEditor {
  view: EditorView;
  codec: Codec;
  // lossy is true when the stored value holds content the rich view cannot
  // show (raw HTML in Markdown). The editor never rewrites it unless edited.
  lossy: boolean;
  value(): string;
  dirty(): boolean;
  // setSource replaces the document with text edited in Source mode. That
  // text is stored as typed, not re-serialized.
  setSource(value: string): void;
  setReadOnly(value: boolean): void;
  run(command: string, ...args: unknown[]): boolean;
  can(command: string, ...args: unknown[]): boolean;
  isActive(command: string, ...args: unknown[]): boolean;
  destroy(): void;
}

function parseHTML(schema: Schema, html: string): PMNode {
  const dom = new window.DOMParser().parseFromString(html, "text/html");
  return PMDOMParser.fromSchema(schema).parse(dom.body);
}

function listItemDepth(state: EditorState): number {
  const $from = state.selection.$from;
  for (let d = $from.depth; d > 0; d--) {
    if ($from.node(d).type.name === "list_item") return d;
  }
  return -1;
}

function markActive(state: EditorState, type: MarkType): boolean {
  const { from, $from, to, empty } = state.selection;
  if (empty) return !!type.isInSet(state.storedMarks || $from.marks());
  return state.doc.rangeHasMark(from, to, type);
}

function blockActive(state: EditorState, type: NodeType, attrs: Record<string, unknown> = {}): boolean {
  const { $from } = state.selection;
  for (let d = $from.depth; d > 0; d--) {
    const n = $from.node(d);
    if (n.type === type && Object.entries(attrs).every(([k, v]) => n.attrs[k] === v)) return true;
  }
  return false;
}

function insertTable(schema: Schema, rows: number, cols: number): Command {
  return (state, dispatch) => {
    const { table, table_row: row, table_header: th, table_cell: td } = schema.nodes;
    if (!table) return false;
    const mk = (type: NodeType) =>
      row.create(null, Array.from({ length: cols }, () => type.createAndFill() as PMNode));
    const node = table.create(null, [mk(th), ...Array.from({ length: Math.max(rows - 1, 1) }, () => mk(td))]);
    if (dispatch) {
      const tr = state.tr.replaceSelectionWith(node);
      dispatch(tr.scrollIntoView());
    }
    return true;
  };
}

function setLink(schema: Schema, href: string, title?: string): Command {
  return (state, dispatch) => {
    const type = schema.marks.link;
    if (!type) return false;
    const { from, to, empty } = state.selection;
    if (dispatch) {
      const tr = state.tr;
      if (empty) {
        const text = schema.text(href, [type.create({ href, title: title || null })]);
        tr.replaceSelectionWith(text, false);
      } else {
        tr.removeMark(from, to, type).addMark(from, to, type.create({ href, title: title || null }));
      }
      dispatch(tr.scrollIntoView());
    }
    return true;
  };
}

function toggleTaskList(schema: Schema): Command {
  return (state, dispatch) => {
    const depth = listItemDepth(state);
    if (depth < 0) return wrapInList(schema.nodes.bullet_list ?? schema.nodes.ordered_list)(state, dispatch);
    const $from = state.selection.$from;
    const list = $from.node(depth - 1);
    const start = $from.before(depth - 1);
    const task = list.firstChild?.attrs.checked == null;
    if (dispatch) {
      const tr = state.tr;
      list.forEach((item, offset) => {
        tr.setNodeMarkup(start + 1 + offset, null, { ...item.attrs, checked: task ? false : null });
      });
      dispatch(tr);
    }
    return true;
  };
}

function buildCommands(schema: Schema, cfg: ClientConfig): Record<string, (...args: unknown[]) => Command | null> {
  const n = schema.nodes;
  const m = schema.marks;
  const mark = (t: MarkType | undefined) => () => (t ? toggleMark(t) : null);
  const align = (a: unknown): Command | null =>
    n.table ? setCellAttr("align", a === "left" || a === "center" || a === "right" ? a : null) : null;
  return {
    bold: mark(m.strong),
    italic: mark(m.em),
    underline: mark(m.underline),
    strike: mark(m.strike),
    code: mark(m.code),
    paragraph: () => setBlockType(n.paragraph),
    heading: (level) => (n.heading ? setBlockType(n.heading, { level: clampHeading(cfg, Number(level)) }) : null),
    blockquote: () => (n.blockquote ? wrapIn(n.blockquote) : null),
    lift: () => lift,
    codeBlock: () => (n.code_block ? setBlockType(n.code_block) : null),
    bulletList: () => (n.bullet_list ? wrapInList(n.bullet_list) : null),
    orderedList: () => (n.ordered_list ? wrapInList(n.ordered_list) : null),
    taskList: () => (cfg.features.includes("taskList") && n.list_item ? toggleTaskList(schema) : null),
    sinkListItem: () => (n.list_item ? sinkListItem(n.list_item) : null),
    liftListItem: () => (n.list_item ? liftListItem(n.list_item) : null),
    hr: () =>
      n.horizontal_rule
        ? (state, dispatch) => {
            if (dispatch) dispatch(state.tr.replaceSelectionWith(n.horizontal_rule.create()).scrollIntoView());
            return true;
          }
        : null,
    hardBreak: () =>
      n.hard_break
        ? chainCommands(exitCode, (state, dispatch) => {
            if (dispatch) dispatch(state.tr.replaceSelectionWith(n.hard_break.create()).scrollIntoView());
            return true;
          })
        : null,
    link: (href, title) => (m.link && typeof href === "string" ? setLink(schema, href, title as string) : null),
    unlink: () =>
      m.link
        ? (state, dispatch) => {
            const { from, to } = state.selection;
            if (dispatch) dispatch(state.tr.removeMark(from, to, m.link));
            return true;
          }
        : null,
    image: (src, alt, title) =>
      n.image && typeof src === "string"
        ? (state, dispatch) => {
            const node = n.image.create({ src, alt: String(alt ?? ""), title: title ? String(title) : null });
            if (dispatch) dispatch(state.tr.replaceSelectionWith(node).scrollIntoView());
            return true;
          }
        : null,
    table: (rows, cols) => insertTable(schema, Number(rows) || 3, Number(cols) || 3),
    addRowBefore: () => (n.table ? addRowBefore : null),
    addRowAfter: () => (n.table ? addRowAfter : null),
    addColumnBefore: () => (n.table ? addColumnBefore : null),
    addColumnAfter: () => (n.table ? addColumnAfter : null),
    deleteRow: () => (n.table ? deleteRow : null),
    deleteColumn: () => (n.table ? deleteColumn : null),
    deleteTable: () => (n.table ? deleteTable : null),
    toggleHeaderRow: () => (n.table ? toggleHeaderRow : null),
    alignCell: align,
    undo: () => undo,
    redo: () => redo,
  };
}

function buildInputRules(schema: Schema, cfg: ClientConfig): Plugin {
  const n = schema.nodes;
  const rules: InputRule[] = [];
  if (n.heading) {
    rules.push(
      textblockTypeInputRule(/^(#{1,6})\s$/, n.heading, (m) => ({ level: clampHeading(cfg, m[1].length) })),
    );
  }
  if (n.blockquote) rules.push(wrappingInputRule(/^\s*>\s$/, n.blockquote));
  if (n.bullet_list) rules.push(wrappingInputRule(/^\s*([-+*])\s$/, n.bullet_list));
  if (n.ordered_list) {
    rules.push(
      wrappingInputRule(
        /^(\d+)\.\s$/,
        n.ordered_list,
        (m) => ({ start: +m[1] }),
        (m, node) => node.childCount + node.attrs.start === +m[1],
      ),
    );
  }
  if (n.code_block) {
    rules.push(textblockTypeInputRule(/^```([A-Za-z0-9_+#.-]{0,32})\s$/, n.code_block, (m) => ({ language: m[1] })));
  }
  if (n.list_item && cfg.features.includes("taskList")) {
    rules.push(
      new InputRule(/^\[([ xX])\]\s$/, (state, match, start, end) => {
        const $start = state.doc.resolve(start);
        const d = $start.depth - 1;
        if (d < 1 || $start.node(d).type !== n.list_item || $start.index(d) !== 0) return null;
        return state.tr
          .delete(start, end)
          .setNodeMarkup($start.before(d), null, { ...$start.node(d).attrs, checked: match[1] !== " " });
      }),
    );
  }
  return inputRules({ rules });
}

function buildKeymap(schema: Schema, cmd: ReturnType<typeof buildCommands>): Plugin {
  const keys: Record<string, Command> = {};
  const bind = (key: string, c: Command | null) => {
    if (c) keys[key] = c;
  };
  bind("Mod-z", undo);
  bind("Shift-Mod-z", redo);
  bind("Mod-y", redo);
  bind("Mod-b", cmd.bold());
  bind("Mod-i", cmd.italic());
  bind("Mod-u", cmd.underline());
  bind("Mod-Shift-s", cmd.strike());
  bind("Mod-e", cmd.code());
  bind("Mod-Alt-0", cmd.paragraph());
  for (let l = 1; l <= 6; l++) bind(`Mod-Alt-${l}`, cmd.heading(l));
  bind("Shift-Ctrl-8", cmd.bulletList());
  bind("Shift-Ctrl-9", cmd.orderedList());
  bind("Mod-Shift-b", cmd.blockquote());
  bind("Shift-Enter", cmd.hardBreak());
  bind("Mod-Enter", cmd.hardBreak());
  const item = schema.nodes.list_item;
  if (item) {
    keys.Enter = (state, dispatch) => {
      const d = listItemDepth(state);
      const attrs = d > 0 && state.selection.$from.node(d).attrs.checked != null ? { checked: false } : undefined;
      return splitListItem(item, attrs)(state, dispatch);
    };
    keys["Mod-["] = liftListItem(item);
    keys["Mod-]"] = sinkListItem(item);
  }
  const tabs: Command[] = [];
  const back: Command[] = [];
  if (schema.nodes.table) {
    tabs.push(goToNextCell(1));
    back.push(goToNextCell(-1));
  }
  if (item) {
    tabs.push(sinkListItem(item));
    back.push(liftListItem(item));
  }
  if (tabs.length) keys.Tab = chainCommands(...tabs);
  if (back.length) keys["Shift-Tab"] = chainCommands(...back);
  return keymap(keys);
}

function placeholderPlugin(text: string): Plugin {
  return new Plugin({
    props: {
      decorations(state) {
        const doc = state.doc;
        const first = doc.firstChild;
        if (doc.childCount !== 1 || !first?.isTextblock || first.content.size > 0) return null;
        return DecorationSet.create(doc, [
          Decoration.node(0, first.nodeSize, { class: "rte-placeholder", "data-placeholder": text }),
        ]);
      },
    },
  });
}

function taskTogglePlugin(readOnly: () => boolean): Plugin {
  return new Plugin({
    props: {
      handleClickOn(view, _pos, node, nodePos, event) {
        const target = event.target as HTMLElement | null;
        if (readOnly() || node.type.name !== "list_item" || node.attrs.checked == null) return false;
        if (!target || target.tagName !== "INPUT") return false;
        view.dispatch(view.state.tr.setNodeMarkup(nodePos, null, { ...node.attrs, checked: !node.attrs.checked }));
        event.preventDefault();
        return true;
      },
    },
  });
}

export function mount(root: HTMLElement, opts: MountOptions): RichTextEditor {
  const raw = typeof opts.config === "string" ? (JSON.parse(opts.config) as Partial<ClientConfig>) : opts.config;
  const codec = createCodec(raw);
  const { schema, config } = codec;
  let original = opts.value ?? "";
  let current = original;
  let dirty = false;
  let readOnly = !!opts.readOnly;
  let lossy = false;

  const load = (value: string): PMNode => {
    if (config.mode === "html") {
      lossy = false;
      return parseHTML(schema, value);
    }
    const res = codec.parseMarkdown(value);
    lossy = res.lossy;
    return res.doc;
  };
  const serialize = (doc: PMNode) => (config.mode === "html" ? codec.toStorageHTML(doc) : codec.toMarkdown(doc));

  const commands = buildCommands(schema, config);
  const plugins = [
    buildInputRules(schema, config),
    buildKeymap(schema, commands),
    keymap(baseKeymap),
    history(),
    dropCursor({ class: "rte-dropcursor" }),
    gapCursor(),
    taskTogglePlugin(() => readOnly),
  ];
  if (schema.nodes.table) plugins.push(tableEditing());
  if (opts.placeholder) plugins.push(placeholderPlugin(opts.placeholder));

  const makeState = (doc: PMNode) => EditorState.create({ doc, plugins });
  const takeFiles = (dt: DataTransfer | null): boolean => {
    const files = Array.from(dt?.files ?? []).filter((f) => f.type.startsWith("image/"));
    return files.length > 0 && !readOnly && !!opts.onFiles?.(files);
  };

  const view: EditorView = new EditorView(root, {
    state: makeState(load(original)),
    editable: () => !readOnly,
    attributes: {
      class: "rte-content",
      role: "textbox",
      "aria-multiline": "true",
      ...(opts.attributes ?? {}),
    },
    transformPastedHTML: cleanPastedHTML,
    handlePaste: (_v, e) => takeFiles(e.clipboardData),
    handleDrop: (_v, e) => takeFiles((e as DragEvent).dataTransfer),
    dispatchTransaction(tr) {
      view.updateState(view.state.apply(tr));
      opts.onUpdate?.();
      if (!tr.docChanged) return;
      dirty = true;
      current = serialize(view.state.doc);
      if (opts.input) {
        opts.input.value = current;
        opts.input.dispatchEvent(new Event("input", { bubbles: true }));
      }
      opts.onChange?.(current);
    },
  });

  const resolve = (name: string, args: unknown[]): Command | null => {
    const make = commands[name];
    return make ? make(...args) : null;
  };

  const editor: RichTextEditor = {
    view,
    codec,
    get lossy() {
      return lossy;
    },
    value: () => (dirty ? current : original),
    dirty: () => dirty,
    setSource(value: string) {
      original = value;
      current = value;
      dirty = false;
      view.updateState(makeState(load(value)));
      opts.onUpdate?.();
    },
    setReadOnly(value: boolean) {
      readOnly = value;
      view.setProps({});
    },
    run(name, ...args) {
      const c = resolve(name, args);
      if (!c || readOnly) return false;
      const ok = c(view.state, view.dispatch, view);
      view.focus();
      return ok;
    },
    can(name, ...args) {
      const c = resolve(name, args);
      return !!c && !readOnly && c(view.state);
    },
    isActive(name, ...args) {
      const s = view.state;
      switch (name) {
        case "bold":
          return !!schema.marks.strong && markActive(s, schema.marks.strong);
        case "italic":
          return !!schema.marks.em && markActive(s, schema.marks.em);
        case "underline":
          return !!schema.marks.underline && markActive(s, schema.marks.underline);
        case "strike":
          return !!schema.marks.strike && markActive(s, schema.marks.strike);
        case "code":
          return !!schema.marks.code && markActive(s, schema.marks.code);
        case "link":
          return !!schema.marks.link && markActive(s, schema.marks.link);
        case "heading":
          return !!schema.nodes.heading && blockActive(s, schema.nodes.heading, { level: Number(args[0]) });
        case "blockquote":
          return !!schema.nodes.blockquote && blockActive(s, schema.nodes.blockquote);
        case "codeBlock":
          return !!schema.nodes.code_block && blockActive(s, schema.nodes.code_block);
        case "bulletList":
          return !!schema.nodes.bullet_list && blockActive(s, schema.nodes.bullet_list);
        case "orderedList":
          return !!schema.nodes.ordered_list && blockActive(s, schema.nodes.ordered_list);
        case "taskList": {
          const d = listItemDepth(s);
          return d > 0 && s.selection.$from.node(d).attrs.checked != null;
        }
        default:
          return false;
      }
    },
    destroy() {
      view.destroy();
    },
  };
  return editor;
}

declare global {
  interface Window {
    SightRichText: { mount: typeof mount; version: string };
  }
}

window.SightRichText = { mount, version: "0.1.0" };
registerWidget(mount);
