// The Sight widget: an Alpine component on the server-rendered shell (see
// richtext/editor/input.go). It mounts the editor and wires the toolbar,
// popovers, table bar, Source view, and image uploads. The page runs the
// @alpinejs/csp build, so nothing here is an Alpine expression, and every
// style write goes through the CSSOM.
import type { Mark, MarkType } from "prosemirror-model";
import { type EditorState, TextSelection } from "prosemirror-state";
import type { MountOptions, RichTextEditor } from "./index";

type Mount = (root: HTMLElement, opts: MountOptions) => RichTextEditor;

interface Fletch {
  call(name: string, payload: unknown): Promise<unknown>;
  on(name: string, fn: (d: any) => void): void;
}

interface EditorCfg {
  source?: boolean;
  uploads?: boolean;
  urls?: boolean;
  accept?: string[];
  maxBytes?: number;
}

const mac = /Mac|iP(hone|ad|od)/.test(navigator.platform);
const instances = new WeakMap<HTMLElement, () => void>();

// markRange is the extent of the run of one link mark around pos in its
// textblock.
type Run = { from: number; to: number; mark: Mark };

function markRange(state: EditorState, type: MarkType, pos: number): Run | null {
  const $pos = state.doc.resolve(pos);
  const start = $pos.start();
  let cur: Run | null = null;
  let hit: Run | null = null;
  let off = 0;
  $pos.parent.forEach((child) => {
    const from = start + off;
    off += child.nodeSize;
    const mark = type.isInSet(child.marks);
    if (mark && cur && cur.mark.eq(mark) && cur.to === from) cur.to = start + off;
    else cur = mark ? { from, to: start + off, mark } : null;
    if (cur && !hit && cur.from <= pos && pos <= cur.to) hit = cur;
  });
  return hit;
}

function setup(root: HTMLElement, mount: Mount, fletch: Fletch): () => void {
  const q = <T extends Element = HTMLElement>(s: string) => root.querySelector(s) as T | null;
  const raw = JSON.parse(root.dataset.config || "{}");
  const ed: EditorCfg = raw.editor || {};
  const field = root.dataset.field || "";
  const readOnly = root.hasAttribute("data-readonly");
  const value = root.dataset.value || "";
  const store = q<HTMLTextAreaElement>(".rte-value");
  if (store) store.defaultValue = store.value = value;
  const bar = q(".rte-bar");
  const over = q(".rte-overflow");
  const more = q<HTMLButtonElement>(".rte-more");
  const src = q<HTMLTextAreaElement>(".rte-src");
  const notice = q(".rte-notice");
  const count = q(".rte-n");
  const max = Number(root.dataset.max || 0);
  const cleanups: (() => void)[] = [];
  const listen = (el: EventTarget, type: string, fn: (e: any) => void, capture = false) => {
    el.addEventListener(type, fn, capture);
    cleanups.push(() => el.removeEventListener(type, fn, capture));
  };

  let source = false;
  const editor = mount(q(".rte-body") as HTMLElement, {
    config: raw,
    value,
    input: store,
    placeholder: root.dataset.placeholder,
    readOnly,
    attributes: {
      id: root.id + "-body",
      "aria-labelledby": root.dataset.labelledby || "",
      "aria-describedby": root.dataset.describedby || "",
      ...(readOnly ? { "aria-readonly": "true" } : {}),
      ...(root.hasAttribute("data-invalid") ? { "aria-invalid": "true" } : {}),
    },
    onUpdate: () => refresh(),
    onFiles: (files) => (ed.uploads ? (openImage(), upload(files[0]), true) : false),
  });
  const view = editor.view;
  const schema = editor.codec.schema;
  const linkType = schema.marks.link;

  const counter = () => {
    if (!count) return;
    const n = Array.from(view.state.doc.textContent).length;
    count.textContent = n.toLocaleString();
    count.parentElement?.classList.toggle("is-over", n > max);
  };
  const showNotice = () => {
    if (notice) notice.hidden = !editor.lossy || source;
  };

  // Toolbar state: pressed, disabled, the block select, the table bar.
  const tbar = q(".rte-tbar");
  function refresh() {
    counter();
    if (!bar || readOnly) return;
    root.querySelectorAll<HTMLButtonElement>(".rte-bar [data-cmd], .rte-overflow [data-cmd]").forEach((b) => {
      const cmd = b.dataset.cmd!;
      if (b.hasAttribute("aria-pressed")) b.setAttribute("aria-pressed", String(editor.isActive(cmd)));
      if (cmd === "undo" || cmd === "redo") b.disabled = source || !editor.can(cmd);
    });
    const sel = q<HTMLSelectElement>(".rte-block");
    if (sel) {
      const { $from } = view.state.selection;
      const level = $from.parent.type.name === "heading" ? String($from.parent.attrs.level) : "p";
      sel.value = level;
    }
    if (tbar) placeTableBar();
  }

  const cellAt = (): HTMLElement | null => {
    const { $from } = view.state.selection;
    for (let d = $from.depth; d > 0; d--) {
      const n = $from.node(d);
      if (n.type.spec.tableRole === "cell" || n.type.spec.tableRole === "header_cell") {
        const dom = view.nodeDOM($from.before(d));
        return dom instanceof HTMLElement ? dom : null;
      }
    }
    return null;
  };
  const place = (el: HTMLElement, x: number, y: number) => {
    const de = document.documentElement;
    el.style.setProperty("left", Math.max(8, Math.min(x, de.clientWidth - el.offsetWidth - 8)) + "px");
    el.style.setProperty("top", Math.max(8, Math.min(y, de.clientHeight - el.offsetHeight - 8)) + "px");
  };
  function placeTableBar() {
    const cell = source ? null : cellAt();
    const table = cell?.closest("table");
    const on = !!table && view.hasFocus();
    if (!tbar || (tbar.hidden && !on) || (!on && tbar.contains(document.activeElement))) return;
    const r = table?.getBoundingClientRect();
    // Below the sticky topbar, and only while the table is on screen.
    const top = parseFloat(getComputedStyle(root).getPropertyValue("--admin-topbar")) || 0;
    tbar.hidden = !on || !r || r.bottom < top + tbar.offsetHeight || r.top > window.innerHeight;
    if (tbar.hidden || !r || !cell || !table) return;
    place(tbar, r.left, Math.max(r.top - tbar.offsetHeight - 6, top + 6));
    const align = cell.getAttribute("data-align") || readAlignOf();
    for (const a of ["left", "center", "right"]) {
      tbar.querySelector(`[data-cmd=align${a[0].toUpperCase()}${a.slice(1)}]`)?.setAttribute("aria-pressed", String(align === a));
    }
    tbar.querySelector("[data-cmd=toggleHeaderRow]")?.setAttribute("aria-pressed", String(!!table.querySelector("tr:first-child > th")));
  }
  const readAlignOf = (): string => {
    const { $from } = view.state.selection;
    for (let d = $from.depth; d > 0; d--) if ($from.node(d).attrs.align !== undefined) return $from.node(d).attrs.align || "";
    return "";
  };

  // Popovers. One is open at a time; Escape, an outside click, or focus
  // leaving it closes it and returns to the text.
  let open: HTMLElement | null = null;
  let openAt: HTMLElement | null = null;
  let anchor = { from: 0, to: 0 };
  const close = (refocus = true) => {
    if (!open) return;
    open.hidden = true;
    open = null;
    if (refocus) view.focus();
  };
  const reposition = () => {
    if (!open) return;
    const r = openAt ? openAt.getBoundingClientRect() : view.coordsAtPos(Math.min(anchor.from, view.state.doc.content.size));
    const below = r.bottom + 6;
    place(open, r.left, below + open.offsetHeight > window.innerHeight - 8 ? r.top - open.offsetHeight - 6 : below);
  };
  const show = (pop: HTMLElement | null, at: HTMLElement | null, first: HTMLElement | null) => {
    if (!pop) return;
    close(false);
    anchor = { from: view.state.selection.from, to: view.state.selection.to };
    pop.hidden = false;
    open = pop;
    openAt = at && at.getClientRects().length ? at : null;
    reposition();
    first?.focus({ preventScroll: true });
  };

  const linkPop = q(".rte-link-pop");
  const href = q<HTMLInputElement>(".rte-href");
  const ltext = q<HTMLInputElement>(".rte-ltext");
  const linkErr = linkPop?.querySelector<HTMLElement>(".rte-pop-err");
  function openLink() {
    if (!linkPop || !linkType || !href || !ltext) return;
    const st = view.state;
    const range = markRange(st, linkType, st.selection.from);
    if (range && st.selection.empty) view.dispatch(st.tr.setSelection(TextSelection.create(st.doc, range.from, range.to)));
    const s = view.state.selection;
    href.value = range ? range.mark.attrs.href : "";
    ltext.value = view.state.doc.textBetween(s.from, s.to, " ");
    if (linkErr) linkErr.hidden = true;
    href.removeAttribute("aria-invalid");
    show(linkPop, null, href);
  }
  const linkOK = (u: string): boolean => {
    if (!u || /\s/.test(u)) return false;
    const m = /^([a-z][a-z0-9+.-]*):/i.exec(u);
    return m ? raw.links.schemes.includes(m[1].toLowerCase()) : !u.startsWith("//");
  };
  function applyLink() {
    if (!href || !ltext || !linkType) return;
    const u = href.value.trim();
    if (!linkOK(u)) {
      if (linkErr) {
        linkErr.textContent = "Use a relative path or a " + raw.links.schemes.join(", ") + " link.";
        linkErr.hidden = false;
      }
      href.setAttribute("aria-invalid", "true");
      href.focus();
      return;
    }
    const { from, to } = anchor;
    const text = ltext.value || view.state.doc.textBetween(from, to, " ") || u;
    const tr = view.state.tr;
    if (text !== view.state.doc.textBetween(from, to, " ")) tr.insertText(text, from, to);
    tr.removeMark(from, from + text.length, linkType).addMark(from, from + text.length, linkType.create({ href: u }));
    view.dispatch(tr.scrollIntoView());
    close();
  }
  function unlink() {
    if (!linkType) return;
    const st = view.state;
    const range = markRange(st, linkType, anchor.from);
    const { from, to } = range ?? anchor;
    view.dispatch(st.tr.removeMark(from, to, linkType));
    close();
  }

  // Images: upload through widget.call, or a URL on an allowed host.
  const imgPop = q(".rte-img-pop");
  const alt = q<HTMLInputElement>(".rte-alt");
  const isrc = q<HTMLInputElement>(".rte-isrc");
  const insert = imgPop?.querySelector<HTMLButtonElement>("[data-act=image]");
  const prog = q(".rte-prog");
  const upErr = q(".rte-up-err");
  let imgSrc = "";
  let tab = ed.uploads ? "upload" : "url";
  let seq = 0;
  const waits = new Map<number, (d: any) => void>();
  fletch.on("admin:widget", (d) => {
    const w = d && d.field === field ? waits.get(d.seq) : undefined;
    if (w) {
      waits.delete(d.seq);
      w(d);
    }
  });
  const call = (op: string, data: unknown): Promise<any> => {
    const s = ++seq;
    return new Promise((ok, fail) => {
      waits.set(s, (d) => (d.error ? fail(new Error(d.error)) : ok(d.result)));
      fletch.call("widget.call", { field, op, seq: s, data }).then(
        () => waits.delete(s) && fail(new Error("The upload could not start.")),
        () => waits.delete(s) && fail(new Error("The upload could not start.")),
      );
    });
  };
  const status = (name: string, text: string, pct = 0) => {
    if (!prog) return;
    prog.hidden = !name;
    (prog.querySelector(".rte-prog-name") as HTMLElement).textContent = name;
    (prog.querySelector(".rte-prog-pct") as HTMLElement).textContent = text;
    (prog.querySelector("progress") as HTMLProgressElement).value = pct;
  };
  const uploadFail = (msg: string) => {
    status("", "");
    if (upErr) {
      upErr.textContent = /^must /.test(msg) ? "The image " + msg + "." : msg;
      upErr.hidden = false;
    }
  };
  const ready = () => {
    const src = tab === "url" ? (isrc?.value.trim() ?? "") : imgSrc;
    if (insert) insert.disabled = !src;
    return src;
  };
  function openImage() {
    imgSrc = "";
    if (alt) alt.value = "";
    if (isrc) isrc.value = "";
    if (upErr) upErr.hidden = true;
    status("", "");
    imgPop?.querySelector<HTMLElement>("[id$=-alt-err]")?.setAttribute("hidden", "");
    ready();
    show(imgPop, q("[data-cmd=image]"), imgPop?.querySelector(tab === "url" ? ".rte-isrc" : ".rte-dz") ?? alt);
  }
  async function upload(file: File | undefined) {
    if (!file) return;
    if (upErr) upErr.hidden = true;
    if (!(ed.accept ?? []).includes(file.type)) return uploadFail("Upload a JPEG, PNG, WebP, or GIF image.");
    if (ed.maxBytes && file.size > ed.maxBytes) return uploadFail("The image is too large.");
    status(file.name, "Preparing…");
    try {
      const t = await call("image.begin", { type: file.type, size: file.size });
      await new Promise<void>((ok, fail) => {
        const xhr = new XMLHttpRequest();
        const url = new URL(t.url, location.href);
        xhr.open(t.method || "PUT", url.href);
        const headers: Record<string, string> = t.headers || {};
        for (const k in headers) xhr.setRequestHeader(k, headers[k]);
        if (url.origin === location.origin) {
          const csrf = root.closest("[data-f-live]")?.getAttribute("data-f-csrf");
          if (csrf) xhr.setRequestHeader("X-CSRF-Token", csrf);
          if (!headers["Content-Type"]) xhr.setRequestHeader("Content-Type", file.type);
        }
        xhr.upload.onprogress = (e) => e.lengthComputable && status(file.name, Math.round((e.loaded / e.total) * 100) + "%", (e.loaded / e.total) * 100);
        xhr.onload = () =>
          xhr.status < 300
            ? ok()
            : fail(new Error(xhr.status === 415 ? "The file's contents do not match its type." : xhr.status === 413 ? "The image is too large." : "The upload failed."));
        xhr.onerror = () => fail(new Error("The upload failed."));
        xhr.send(file);
      });
      status(file.name, "Checking…", 100);
      imgSrc = (await call("image.done", { token: t.token })).src;
      status(file.name, "Uploaded", 100);
      ready();
      alt?.focus();
    } catch (e) {
      uploadFail((e as Error).message);
    }
  }
  function insertImage() {
    const s = ready();
    const err = imgPop?.querySelector<HTMLElement>("[id$=-alt-err]");
    if (!s || !alt) return;
    if (tab === "url" && !/^(https?:\/\/|\/(?!\/))/i.test(s)) {
      if (upErr) upErr.hidden = true;
      isrc?.setAttribute("aria-invalid", "true");
      isrc?.focus();
      return;
    }
    if (!alt.value.trim()) {
      if (err) err.hidden = false;
      alt.setAttribute("aria-invalid", "true");
      alt.focus();
      return;
    }
    alt.removeAttribute("aria-invalid");
    const { from, to } = anchor;
    const node = schema.nodes.image.create({ src: s, alt: alt.value.trim() });
    view.dispatch(view.state.tr.replaceWith(from, to, node).scrollIntoView());
    close();
  }

  // Source view: the text is stored as typed; going back re-reads it.
  function setView(to: "rich" | "source") {
    if (!src || (to === "source") === source) return;
    source = to === "source";
    root.classList.toggle("is-source", source);
    root.querySelectorAll("[data-view]").forEach((b) => b.setAttribute("aria-pressed", String(b.getAttribute("data-view") === to)));
    (q(".rte-body") as HTMLElement).hidden = source;
    src.hidden = !source;
    if (source) {
      src.value = editor.value();
      src.focus();
    } else {
      if (src.value !== editor.value()) editor.setSource(src.value);
      view.focus();
    }
    showNotice();
    refresh();
  }

  // Overflow: trailing groups move into the … panel when the bar is full.
  let width = -1;
  function fit() {
    if (!bar || !over || !more || bar.clientWidth === width) return;
    width = bar.clientWidth;
    const stop = bar.querySelector(".rte-fill") || more;
    Array.from(over.children).forEach((g) => bar.insertBefore(g, stop));
    more.hidden = over.hidden = true;
    more.setAttribute("aria-expanded", "false");
    const movable = bar.querySelectorAll(".rte-grp:not([data-pin])");
    for (let i = movable.length - 1; i > 0 && bar.scrollWidth > bar.clientWidth + 1; i--) {
      more.hidden = false;
      over.prepend(movable[i]);
    }
    rove(0);
  }

  // Roving tabindex across the bar's visible controls.
  const items = () =>
    Array.from(root.querySelectorAll<HTMLElement>(".rte-bar button, .rte-bar select, .rte-overflow:not([hidden]) button, .rte-overflow:not([hidden]) select")).filter(
      (el) => !el.hidden && !el.closest("[hidden]"),
    );
  function rove(i: number, focus = false) {
    const all = items();
    i = (i + all.length) % all.length;
    all.forEach((el, j) => (el.tabIndex = j === i ? 0 : -1));
    if (focus) all[i]?.focus();
  }

  function run(cmd: string, el: HTMLElement) {
    const active = editor.isActive(cmd);
    switch (cmd) {
      case "link":
        return openLink();
      case "image":
        return openImage();
      case "more": {
        if (!over) return;
        over.hidden = !over.hidden;
        el.setAttribute("aria-expanded", String(!over.hidden));
        return;
      }
      case "table":
        return editor.run("table", 3, 3);
      case "blockquote":
        return editor.run(active ? "lift" : cmd);
      case "codeBlock":
        return editor.run(active ? "paragraph" : cmd);
      case "bulletList":
      case "orderedList":
      case "taskList":
        return editor.run(active && cmd !== "taskList" ? "liftListItem" : cmd);
      case "alignLeft":
      case "alignCenter":
      case "alignRight": {
        const a = cmd.slice(5).toLowerCase();
        return editor.run("alignCell", readAlignOf() === a ? null : a);
      }
    }
    editor.run(cmd);
  }

  if (!readOnly) {
    if (mac) {
      root.querySelectorAll("[aria-keyshortcuts]").forEach((b) => {
        b.setAttribute("aria-keyshortcuts", b.getAttribute("aria-keyshortcuts")!.replace("Control", "Meta"));
        b.setAttribute("title", b.getAttribute("title")!.replace("Ctrl+", "⌘"));
      });
    }
    listen(root, "mousedown", (e: MouseEvent) => {
      // Keep the text selection when a toolbar button is pressed.
      if ((e.target as Element).closest(".rte-bar button, .rte-overflow button, .rte-tbar button")) e.preventDefault();
    });
    listen(root, "click", (e: MouseEvent) => {
      const t = (e.target as Element).closest<HTMLElement>("[data-cmd], [data-act], [data-view], [data-tab]");
      if (!t || (t as HTMLButtonElement).disabled || t.tagName === "SELECT") return;
      if (t.dataset.view) return setView(t.dataset.view as "rich" | "source");
      if (t.dataset.tab) {
        tab = t.dataset.tab;
        root.querySelectorAll(".rte-tab").forEach((b) => b.setAttribute("aria-selected", String(b === t)));
        root.querySelectorAll<HTMLElement>(".rte-pane").forEach((p) => (p.hidden = p.dataset.pane !== tab));
        ready();
        return;
      }
      const act = t.dataset.act;
      if (act === "close") return close();
      if (act === "link") return applyLink();
      if (act === "unlink") return unlink();
      if (act === "image") return insertImage();
      if (!source || t.dataset.cmd === "more") run(t.dataset.cmd!, t);
      if (t.closest(".rte-overflow") && over) {
        over.hidden = true;
        more?.setAttribute("aria-expanded", "false");
      }
    });
    listen(root, "change", (e: Event) => {
      const t = e.target as HTMLElement;
      if (t.classList.contains("rte-block")) {
        const v = (t as HTMLSelectElement).value;
        editor.run(v === "p" ? "paragraph" : "heading", Number(v));
      }
      if (t.classList.contains("rte-file")) {
        upload((t as HTMLInputElement).files?.[0]);
        (t as HTMLInputElement).value = "";
      }
      e.stopPropagation();
    });
    listen(root, "input", (e: Event) => {
      const t = e.target as HTMLElement;
      if (t === src && store) {
        store.value = src.value;
        store.dispatchEvent(new Event("input", { bubbles: true }));
      }
      if (t === isrc || t === alt) {
        ready();
        t.removeAttribute("aria-invalid");
      }
      if (t !== store) e.stopPropagation();
    });
    const dz = q(".rte-dz");
    if (dz) {
      listen(dz, "dragover", (e: DragEvent) => {
        e.preventDefault();
        dz.classList.add("is-over");
      });
      listen(dz, "dragleave", () => dz.classList.remove("is-over"));
      listen(dz, "drop", (e: DragEvent) => {
        e.preventDefault();
        dz.classList.remove("is-over");
        upload(e.dataTransfer?.files[0]);
      });
    }
    listen(root, "keydown", (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      const mod = mac ? e.metaKey : e.ctrlKey;
      if (e.key === "F10" && e.altKey) {
        e.preventDefault();
        return rove(items().findIndex((el) => el.tabIndex === 0), true);
      }
      if (open && open.contains(t)) {
        if (e.key === "Escape") {
          e.preventDefault();
          close();
        } else if (e.key === "Enter" && t.tagName === "INPUT" && (t as HTMLInputElement).type !== "file") {
          e.preventDefault();
          open === linkPop ? applyLink() : insertImage();
        }
        return;
      }
      if (t.closest(".rte-bar, .rte-overflow, .rte-tbar")) {
        const all = items();
        const i = all.indexOf(t);
        const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
        if (step && i >= 0) {
          e.preventDefault();
          rove(i + step, true);
        } else if (e.key === "Home" || e.key === "End") {
          e.preventDefault();
          rove(e.key === "Home" ? 0 : -1, true);
        } else if (e.key === "Escape") {
          view.focus();
        }
        return;
      }
      if (mod && e.key.toLowerCase() === "k" && view.dom.contains(t) && linkType) {
        // Mod+K also opens the admin's command palette, on window.
        e.preventDefault();
        e.stopPropagation();
        openLink();
      }
    });
    listen(document, "mousedown", (e: MouseEvent) => {
      const t = e.target as Node;
      if (open && !open.contains(t) && !(t instanceof Element && t.closest("[data-cmd=link], [data-cmd=image]"))) close(false);
      if (over && !over.hidden && !over.contains(t) && !more?.contains(t)) over.hidden = true;
    });
    listen(root, "focusout", (e: FocusEvent) => {
      const to = e.relatedTarget as Node | null;
      if (open && to && !open.contains(to) && !root.contains(to)) close(false);
      if (!to || !root.contains(to)) setTimeout(() => tbar && !tbar.contains(document.activeElement) && placeTableBar());
    });
    listen(view.dom, "focus", () => placeTableBar());
    listen(window, "scroll", () => (reposition(), placeTableBar()), true);
    listen(window, "resize", () => (reposition(), placeTableBar()));
    if (bar && "ResizeObserver" in window) {
      const ro = new ResizeObserver(() => requestAnimationFrame(fit));
      ro.observe(bar);
      cleanups.push(() => ro.disconnect());
    }
    fit();

    // The form disables its submit button while saving, and Live marks the
    // field on a validation error: mirror both.
    const scope = root.closest(".form-scope");
    const submit = scope?.querySelector("button[type=submit]");
    const fieldEl = root.closest(".field");
    const mo = new MutationObserver(() => {
      const saving = !!submit?.hasAttribute("disabled");
      root.classList.toggle("is-saving", saving);
      editor.setReadOnly(saving);
      const bad = !!fieldEl?.classList.contains("has-error");
      root.classList.toggle("is-invalid", bad);
      const ids = (root.dataset.describedby || "").split(" ").filter((id) => id && id !== root.id + "-err");
      if (document.getElementById(root.id + "-err")) ids.push(root.id + "-err");
      for (const el of [view.dom, src]) {
        if (!el) continue;
        bad ? el.setAttribute("aria-invalid", "true") : el.removeAttribute("aria-invalid");
        el.setAttribute("aria-describedby", ids.join(" "));
      }
    });
    if (submit) mo.observe(submit, { attributes: true, attributeFilter: ["disabled"] });
    if (fieldEl) mo.observe(fieldEl, { attributes: true, attributeFilter: ["class"], childList: true });
    cleanups.push(() => mo.disconnect());
  }
  showNotice();
  refresh();
  return () => {
    cleanups.forEach((fn) => fn());
    waits.clear();
    editor.destroy();
  };
}

export function registerWidget(mount: Mount): void {
  document.addEventListener("alpine:init", () => {
    (window as any).Alpine.data("sightRichText", function (this: any) {
      return {
        init(this: any) {
          instances.set(this.$root, setup(this.$root, mount, this.$fletch));
        },
        destroy(this: any) {
          instances.get(this.$root)?.();
          instances.delete(this.$root);
        },
      };
    });
  });
}
