// What an article shows: its parts as blocks, with links found and long
// quotations folded. Everything stays text; nothing here makes HTML.

import type { Article, Header, Part } from "./api";

export type Piece = string | Link;

export interface Link {
  readonly text: string;
  readonly href: string;
  /** The host, if the text does not show it as it is. */
  readonly host?: string;
}

export type Block =
  | { readonly kind: "text" | "signature"; readonly pieces: readonly Piece[] }
  | { readonly kind: "quote"; readonly quotes: readonly Quote[]; readonly lines: number; readonly long: boolean; readonly deep: boolean }
  | { readonly kind: "attachment"; readonly number: number; readonly name: string; readonly type: string; readonly size: number; readonly image: boolean }
  | { readonly kind: "article"; readonly subject: string; readonly from: string; readonly date: string; readonly blocks: readonly Block[] };

export interface Quote {
  readonly level: number;
  readonly pieces: readonly Piece[];
}

/** In a quotation with more lines than this, the levels below the first are folded. The first stays, since the answer makes no sense without it. */
const longQuote = 8;
/** The highest level of a quotation that gonn takes in a post. Deeper ones come from other sites. They are folded, and an answer leaves them out. */
export const deepestQuote = 8;
const images = ["image/png", "image/jpeg", "image/gif", "image/webp"];

export function blocksOf(parts: readonly Part[]): readonly Block[] {
  const blocks: Block[] = [];
  let quotes: Quote[] = [];
  let deep = false;
  const endQuote = () => {
    if (deep || linesOf(quotes) <= longQuote) {
      pushQuotes(quotes, deep);
    } else {
      let run: Quote[] = [];
      for (const quote of quotes) {
        if (run[0] && (run[0].level > 1) !== (quote.level > 1)) {
          pushQuotes(run, run[0].level > 1);
          run = [];
        }
        run.push(quote);
      }
      pushQuotes(run, run[0]!.level > 1);
    }
    quotes = [];
  };
  const pushQuotes = (quotes: readonly Quote[], long: boolean) => {
    if (quotes.length > 0) {
      blocks.push({ kind: "quote", quotes, lines: linesOf(quotes), long, deep });
    }
  };
  for (const part of parts) {
    const text = part.text ?? "";
    if (part.kind === "quote") {
      const level = part.level ?? 1;
      if (deep !== level > deepestQuote) {
        endQuote();
        deep = !deep;
      }
      // gonn counts up to 100 marks, and leaves the others in the text.
      quotes.push({ level, pieces: piecesOf(deep ? text.replace(/^>[> ]*/gm, "") : text) });
      continue;
    }
    endQuote();
    switch (part.kind) {
      case "text":
      case "signature":
        if (text.trim() !== "") {
          blocks.push({ kind: part.kind, pieces: piecesOf(trimmed(text)) });
        }
        break;
      case "attachment": {
        const type = part.type ?? "";
        blocks.push({ kind: "attachment", number: part.number ?? 0, name: part.name ?? "", type, size: part.size ?? 0, image: images.includes(type.toLowerCase()) });
        break;
      }
      case "article": {
        const headers = part.headers ?? [];
        blocks.push({
          kind: "article", subject: headerOf(headers, "Subject"), from: headerOf(headers, "From"), date: headerOf(headers, "Date"),
          blocks: blocksOf(part.parts ?? []),
        });
        break;
      }
    }
  }
  endQuote();
  return blocks;
}

const linesOf = (quotes: readonly Quote[]) =>
  quotes.reduce((sum, { pieces }) => sum + pieces.map((piece) => (typeof piece === "string" ? piece : piece.text)).join("").split("\n").length, 0);

/** Without the empty lines before it, and the blanks and empty lines after it. A pattern for the end would look at each blank in the text again and again. */
export const trimmed = (text: string) => text.replace(/^\n+/, "").trimEnd();

export function headerOf(headers: readonly Header[], name: string): string {
  return headers.find((header) => header.name.toLowerCase() === name.toLowerCase())?.value ?? "";
}

export interface Notes {
  readonly bidi: boolean;
  readonly signed: boolean;
  readonly unknownCharsets: readonly string[];
  readonly cut: boolean;
}

export function notesOf(article: Article): Notes {
  const all = (parts: readonly Part[]): Part[] => parts.flatMap((part) => [part, ...all(part.parts ?? [])]);
  const parts = all(article.parts);
  const headers = [article, ...parts].flatMap((part) => part.headers ?? []);
  return {
    // Only of what is shown.
    bidi: parts.some((part) => part.bidi) || headers.some(({ name, bidi }) => bidi && ["subject", "from"].includes(name.toLowerCase())),
    signed: parts.some((part) => part.signed),
    unknownCharsets: [...new Set(parts.flatMap((part) => part.unknownCharset ?? []))],
    cut: (article.cut?.length ?? 0) > 0,
  };
}

// An address ends before a character that changes the direction of writing.
const address = /https?:\/\/[^\s<>"\p{Cc}\p{Cf}]+/giu;

export function piecesOf(text: string): readonly Piece[] {
  const pieces: Piece[] = [];
  let end = 0;
  for (const match of text.matchAll(address)) {
    const link = linkOf(withoutTail(match[0]));
    if (link) {
      pieces.push(text.slice(end, match.index), link);
      end = match.index + link.text.length;
    }
  }
  pieces.push(text.slice(end));
  return pieces.filter((piece) => piece !== "");
}

const openings: Readonly<Record<string, string>> = { ")": "(", "]": "[", "}": "{" };

/** Without the signs of the sentence around it, but with a bracket that the address opened. It counts the brackets once, since there can be very many. */
function withoutTail(found: string): string {
  const counts: Record<string, number> = { "(": 0, ")": 0, "[": 0, "]": 0, "{": 0, "}": 0 };
  for (const sign of found) {
    if (sign in counts) {
      counts[sign]!++;
    }
  }
  let end = found.length;
  for (; end > 0; end--) {
    const last = found[end - 1]!;
    const open = openings[last];
    const balanced = open !== undefined && counts[open]! >= counts[last]!;
    if (!/[.,;:!?'*_)\]}]/.test(last) || balanced) {
      break;
    }
    if (open !== undefined) {
      counts[last]!--;
    }
  }
  return found.slice(0, end);
}

function linkOf(text: string): Link | undefined {
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    return undefined;
  }
  const plain = text.toLowerCase().startsWith(`${url.protocol}//${url.host}`);
  return { text, href: url.href, ...(plain ? {} : { host: url.host }) };
}

export function sizeText(bytes: number): string {
  if (bytes < 1024) {
    return `${bytes} bytes`;
  }
  const kib = bytes / 1024;
  return kib < 1024 ? `${kib < 10 ? kib.toFixed(1) : Math.round(kib)} KiB` : `${(kib / 1024).toFixed(1)} MiB`;
}
