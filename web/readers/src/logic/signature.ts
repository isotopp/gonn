// The signature: a few lines below each text. The app puts it into the form,
// where the reader can change it. gonn gets it as a part of the text.

import type { Settings } from "./api";
import { texts } from "./texts";

/** The line before a signature. Its blank belongs to it (RFC 3676 section 4.3). */
const separator = "-- \n";
export const mostLines = 4;
export const mostCharacters = 80;

/**
 * A signature as it is kept: without empty lines around it, blanks at the end
 * of a line, and a separator that the reader entered himself. So no line in it
 * can be another separator.
 */
export function tidySignature(text: string): string {
  const lines = text.replace(/\r\n?/g, "\n").split("\n").map((line) => line.trimEnd());
  return lines.join("\n").replace(/^\n+/, "").replace(/^--(?:\n+|$)/, "").trimEnd();
}

/** Why a tidy signature cannot be kept. */
export function signatureLack(signature: string): string | undefined {
  const lines = signature.split("\n");
  const long = lines.findIndex((line) => [...line].length > mostCharacters);
  return lines.length > mostLines ? texts.signatureLines(lines.length, mostLines)
    : long >= 0 ? texts.signatureLong(long + 1, [...lines[long]!].length, mostCharacters) : undefined;
}

export function signatureOf(settings: Settings): string {
  const { signature } = settings;
  return typeof signature === "string" ? signature : "";
}

/** The text with the signature below it, after an empty line to write in. */
export const signed = (text: string, signature: string) => signature === "" ? text : `${text}\n${separator}${signature}`;

/** Where the text ends and the signature begins, or the end of a text without one. */
export function endOfText(text: string): number {
  const at = text.lastIndexOf(`\n${separator}`);
  return at >= 0 ? at : text.startsWith(separator) ? 0 : text.length;
}
