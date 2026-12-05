// Stands in for linkify-it. The editor's tokenizer runs with linkify off:
// bare URLs stay text in the rich view and in the stored Markdown, and the
// server's GFM renderer turns them into links.
export class LinkifyIt {
  test(): boolean {
    return false;
  }
  pretest(): boolean {
    return false;
  }
  match(): null {
    return null;
  }
  matchAtStart(): null {
    return null;
  }
  set(): this {
    return this;
  }
  add(): this {
    return this;
  }
  tlds(): this {
    return this;
  }
}
