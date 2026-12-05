// The DOM-free core of the editor: config, schema, GFM codec, storage
// serializer, and paste cleanup. The browser entry (index.ts) and the Node
// tests (test_gfm.mjs) both use it.
import type { Node as PMNode, Schema } from "prosemirror-model";
import { type ClientConfig, normalizeConfig } from "./config";
import { buildParser, buildSerializer, parseMarkdown, serializeMarkdown, type ParseResult } from "./markdown";
import { buildSchema } from "./schema";
import { toStorageHTML } from "./storage";

export interface Codec {
  config: ClientConfig;
  schema: Schema;
  parseMarkdown(src: string): ParseResult;
  toMarkdown(doc: PMNode): string;
  toStorageHTML(doc: PMNode): string;
}

export function createCodec(raw: Partial<ClientConfig>): Codec {
  const config = normalizeConfig(raw);
  const schema = buildSchema(config);
  const parser = buildParser(schema, config);
  const serializer = buildSerializer(schema);
  return {
    config,
    schema,
    parseMarkdown: (src) => parseMarkdown(parser, src),
    toMarkdown: (doc) => serializeMarkdown(serializer, doc),
    toStorageHTML,
  };
}

export { normalizeConfig } from "./config";
export type { ClientConfig, Feature, Mode, ElementKey } from "./config";
export { cleanPastedHTML } from "./paste";
export { toStorageHTML } from "./storage";
