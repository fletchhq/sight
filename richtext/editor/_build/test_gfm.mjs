// GFM round-trip, storage IR, and class-map tests for the editor core.
//
//   npm test                 run the tests
//   UPDATE=1 npm test        also rewrite ../../testdata/editor_parity.json
//
// editor_parity.json holds the storage HTML the editor produces for each
// Markdown fixture. The Go renderer test checks that rendering the Markdown
// and rendering that HTML give the same output.
import assert from "node:assert/strict";
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import * as esbuild from "esbuild";
import { alias } from "./aliases.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const built = await esbuild.build({
  absWorkingDir: here,
  entryPoints: ["src/core.ts"],
  bundle: true,
  format: "esm",
  platform: "node",
  target: "es2020",
  write: false,
  alias,
});
const core = await import("data:text/javascript;base64," + Buffer.from(built.outputFiles[0].text).toString("base64"));

const md = core.createCodec({ mode: "markdown" });
const roundTrip = (src, codec = md) => codec.toMarkdown(codec.parseMarkdown(src).doc);

// Canonical documents serialize back byte for byte.
const canonical = {
  "heading levels": "# H1\n\n## H2\n\n### H3\n\n#### H4\n\n##### H5\n\n###### H6",
  "inline marks": "**bold** _italic_ ~~strike~~ `code` and **_both_**",
  "link with title": '[Sight](https://example.com/docs "The docs") and [plain](/relative)',
  autolink: "<https://example.com>",
  "image with title": '![A cat](/media/cat.png "Cat") and ![](/x.png)',
  "bullet list": "- one\n- two\n- three",
  "ordered list": "1. one\n2. two\n3. three",
  "ordered list start": "3. three\n4. four",
  "nested lists": "- a\n  - a.1\n  - a.2\n    1. deep\n- b",
  "loose list": "- first\n\n- second",
  "task list": "- [ ] todo\n- [x] done\n- [ ] more",
  "mixed task list": "- [x] done\n- plain",
  "nested task list": "- [ ] parent\n  - [x] child",
  blockquote: "> quoted\n>\n> second paragraph",
  "nested blockquote": "> outer\n>\n> > inner",
  "fenced code with language": "```go\nfunc main() {\n\tprintln(\"hi\")\n}\n```",
  "fenced code without language": "```\nplain text\n```",
  "fence longer than content backticks": "````md\n```\ninner\n```\n````",
  "horizontal rule": "above\n\n---\n\nbelow",
  "table with alignment": "| Left | Center | Right | Default |\n| :-- | :-: | --: | --- |\n| 1 | 2 | 3 | 4 |\n| **b** | `c` | [l](/x) | _i_ |",
  "table with escaped pipe": "| a \\| b | c |\n| --- | --- |\n| 1 | 2 |",
  "hard break": "line one\\\nline two",
  "escaped markdown": "1\\. not a list\n\n\\*not emphasis\\*\n\n\\# not a heading",
  "inline code with backtick": "`` a`b ``",
  "image inside link": "[![logo](/logo.png)](https://example.com)",
};

for (const [name, src] of Object.entries(canonical)) {
  test(`round trip: ${name}`, () => {
    assert.equal(roundTrip(src), src);
  });
}

// Non-canonical input converges on the canonical form, then stays there.
const normalized = [
  ["setext heading", "Title\n=====\n\nSub\n---", "# Title\n\n## Sub"],
  ["star emphasis", "*a* and __b__", "_a_ and **b**"],
  ["star and plus bullets", "* a\n* b\n\n+ c", "- a\n- b\n\n\n* c"],
  ["adjacent ordered lists", "1. a\n\n1) b", "1. a\n\n\n1) b"],
  ["paren ordered list", "1) a\n2) b", "1. a\n2. b"],
  ["tilde fence", "~~~js\nx\n~~~", "```js\nx\n```"],
  ["indented code", "    code", "```\ncode\n```"],
  ["two-space hard break", "a  \nb", "a\\\nb"],
  ["reference link", "[a][r]\n\n[r]: https://example.com", "[a](https://example.com)"],
  ["star hr", "***", "---"],
  ["uppercase task", "- [X] done", "- [x] done"],
  ["padded table", "|a|b|\n|:---|---:|\n|1|2|", "| a | b |\n| :-- | --: |\n| 1 | 2 |"],
];
for (const [name, src, want] of normalized) {
  test(`normalize: ${name}`, () => {
    const once = roundTrip(src);
    assert.equal(once, want);
    assert.equal(roundTrip(once), once);
  });
}

test("parse: task items carry checked state", () => {
  const doc = md.parseMarkdown("- [ ] a\n- [x] b\n- c").doc;
  const list = doc.firstChild;
  assert.equal(list.type.name, "bullet_list");
  assert.deepEqual(
    [0, 1, 2].map((i) => list.child(i).attrs.checked),
    [false, true, null],
  );
});

test("parse: table cells carry alignment", () => {
  const doc = md.parseMarkdown("| a | b | c | d |\n| :-- | :-: | --: | --- |\n| 1 | 2 | 3 | 4 |").doc;
  const head = doc.firstChild.firstChild;
  assert.deepEqual(
    [0, 1, 2, 3].map((i) => head.child(i).attrs.align),
    ["left", "center", "right", null],
  );
  assert.equal(head.child(0).type.name, "table_header");
  assert.equal(doc.firstChild.child(1).child(0).type.name, "table_cell");
});

test("parse: raw HTML marks the document lossy", () => {
  assert.equal(md.parseMarkdown("plain **text**").lossy, false);
  assert.equal(md.parseMarkdown("<div>block</div>").lossy, true);
  assert.equal(md.parseMarkdown("a <b>inline</b> b").lossy, true);
});

test("parse: numeric entities decode, bare URLs stay text", () => {
  const doc = md.parseMarkdown("&#169; www.example.com").doc;
  assert.equal(doc.textContent, "© www.example.com");
  assert.equal(doc.firstChild.firstChild.marks.length, 0);
});

test("config: headings outside the allowed levels clamp", () => {
  const codec = core.createCodec({ mode: "markdown", headings: [2, 3] });
  assert.equal(roundTrip("# a\n\n#### b", codec), "## a\n\n### b");
});

test("config: disabled features parse as plain text", () => {
  const codec = core.createCodec({ mode: "markdown", features: ["bold", "italic", "link"] });
  const src = "# h\n\n| a |\n| --- |\n| b |\n\n- x\n\n~~s~~ `c`";
  const doc = codec.parseMarkdown(src).doc;
  const types = new Set();
  doc.descendants((n) => {
    types.add(n.type.name);
    for (const m of n.marks) types.add(m.type.name);
  });
  assert.deepEqual([...types].sort(), ["paragraph", "text"]);
});

test("config: underline is HTML-only", () => {
  assert.equal(core.createCodec({ mode: "markdown" }).schema.marks.underline, undefined);
  assert.ok(core.createCodec({ mode: "html" }).schema.marks.underline);
});

// The parity fixtures double as the storage-serializer goldens.
const parityPath = join(here, "../../testdata/editor_parity.json");
const parity = Object.entries(canonical).map(([name, src]) => ({
  name,
  markdown: src,
  html: md.toStorageHTML(md.parseMarkdown(src).doc),
}));

test("storage: parity fixtures are current", () => {
  const body = JSON.stringify(parity, null, 2) + "\n";
  if (process.env.UPDATE) writeFileSync(parityPath, body);
  assert.ok(existsSync(parityPath), "run UPDATE=1 npm test to create testdata/editor_parity.json");
  assert.equal(readFileSync(parityPath, "utf8"), body);
});

test("storage: goldmark-shaped IR", () => {
  const html = (src) => md.toStorageHTML(md.parseMarkdown(src).doc);
  assert.equal(html("- [ ] a\n- [x] b"), '<ul>\n<li><input disabled="" type="checkbox"> a</li>\n<li><input checked="" disabled="" type="checkbox"> b</li>\n</ul>\n');
  assert.equal(html("```go\nx<y\n```"), '<pre><code class="language-go">x&lt;y\n</code></pre>\n');
  assert.equal(
    html("| a | b |\n| :-- | --: |\n| 1 | 2 |"),
    '<table>\n<thead>\n<tr>\n<th align="left">a</th>\n<th align="right">b</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td align="left">1</td>\n<td align="right">2</td>\n</tr>\n</tbody>\n</table>\n',
  );
  assert.equal(html("3. a\n4. b"), '<ol start="3">\n<li>a</li>\n<li>b</li>\n</ol>\n');
  assert.equal(html("a\\\nb"), "<p>a<br>\nb</p>\n");
  assert.equal(html(""), "");
});

// Class map: toDOM applies configured classes; storage stays classless.
const allClasses = {
  h1: "c-h1", h2: "c-h2", h3: "c-h3", h4: "c-h4", h5: "c-h5", h6: "c-h6",
  p: "c-p", ul: "c-ul", ol: "c-ol", li: "c-li", blockquote: "c-bq", hr: "c-hr",
  pre: "c-pre", "pre>code": "c-precode", code: "c-code", a: "c-a", img: "c-img",
  table: "c-table", thead: "c-thead", tbody: "c-tbody", tr: "c-tr", th: "c-th", td: "c-td",
  strong: "c-strong", em: "c-em", del: "c-del", u: "c-u",
  "ul.task": "c-tasks", "li.task": "c-task", "input.task": "c-box",
};
const styled = core.createCodec({
  mode: "html",
  classes: allClasses,
  align: { left: "ta-l", center: "ta-c", right: "ta-r" },
});

const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
const attrNames = new Set();
function renderSpec(spec, content) {
  if (typeof spec === "string") return esc(spec);
  const [tag, ...rest] = spec;
  let attrs = {};
  if (rest.length && rest[0] && typeof rest[0] === "object" && !Array.isArray(rest[0])) attrs = rest.shift();
  let out = `<${tag}`;
  for (const [k, v] of Object.entries(attrs)) {
    if (v == null) continue;
    attrNames.add(k);
    out += ` ${k}="${esc(String(v))}"`;
  }
  out += ">";
  for (const child of rest) out += child === 0 ? content() : renderSpec(child, content);
  return tag === "img" || tag === "hr" || tag === "br" || tag === "input" ? out : out + `</${tag}>`;
}
function renderDOM(node) {
  if (node.isText) {
    return node.marks.reduceRight((inner, m) => renderSpec(m.type.spec.toDOM(m, true), () => inner), esc(node.text));
  }
  const kids = () => {
    let s = "";
    node.forEach((c) => (s += renderDOM(c)));
    return s;
  };
  if (node.type.name === "doc") return kids();
  const html = renderSpec(node.type.spec.toDOM(node), kids);
  return node.isInline ? node.marks.reduceRight((inner, m) => renderSpec(m.type.spec.toDOM(m, true), () => inner), html) : html;
}

const everything = Object.values(canonical).join("\n\n");

test("class map: toDOM applies every configured class and alignment class", () => {
  const doc = styled.parseMarkdown(everything).doc;
  const dom = renderDOM(doc);
  for (const [el, cls] of Object.entries(allClasses)) {
    if (el === "thead" || el === "u") continue; // the editor table has no thead; Markdown has no underline
    assert.match(dom, new RegExp(`class="[^"]*\\b${cls}\\b`), `${el} -> ${cls}`);
  }
  for (const cls of ["ta-l", "ta-c", "ta-r"]) assert.match(dom, new RegExp(`class="[^"]*\\b${cls}\\b`));
  assert.match(dom, /<code class="language-go c-precode">/);
  assert.ok(!attrNames.has("style"), `toDOM emitted style: ${[...attrNames]}`);
  assert.doesNotMatch(dom, /\salign=/);
});

test("class map: storage serializer stays classless", () => {
  const doc = styled.parseMarkdown(everything).doc;
  const html = styled.toStorageHTML(doc);
  const classes = [...html.matchAll(/class="([^"]*)"/g)].map((m) => m[1]);
  assert.ok(classes.length > 0);
  for (const c of classes) assert.match(c, /^language-[A-Za-z0-9_+#.-]{1,32}$/);
  assert.doesNotMatch(html, /\sstyle=|\sid=|c-[a-z]/);
  assert.match(html, /<th align="center">/);
  assert.match(html, /<input checked="" disabled="" type="checkbox"> done/);
});

test("paste: Office and Docs markup is stripped", () => {
  const word =
    '<!--[if gte mso 9]><xml><o:OfficeDocumentSettings/></xml><![endif]--><p class="MsoNormal" style="mso-margin-top-alt:auto">Hi<o:p></o:p></p><style>p{color:red}</style>';
  assert.equal(core.cleanPastedHTML(word), "<p>Hi</p>");
  const docs = '<meta charset="utf-8"><b style="font-weight:normal;" id="docs-internal-guid-abc"><p dir="ltr"><span style="font-weight:700">Bold</span></p></b>';
  assert.equal(core.cleanPastedHTML(docs), '<p dir="ltr"><span style="font-weight:700">Bold</span></p>');
});

test("bundle: no eval or new Function", () => {
  const js = join(here, "../dist/sight-richtext.min.js");
  assert.ok(existsSync(js), "run npm run build first");
  const text = readFileSync(js, "utf8");
  assert.doesNotMatch(text, /\beval\s*\(/);
  assert.doesNotMatch(text, /\bnew\s+Function\b/);
  assert.doesNotMatch(text, /setAttribute\(\s*["']style["']/);
});
