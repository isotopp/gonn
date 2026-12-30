// Passwords that the page makes up. gonn gets one once, and the page shows it once
// (views/password.tsx). It must not come into the address, nor into Edit.type, whose text
// outlives the session.

/** Without those that look alike in some fonts: 0 and O, 1, l and I. */
export const letters = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789";
const parts = 4;
const partLength = 5;

/**
 * The letter for a random byte. There is none for the bytes of the last, incomplete round,
 * since the first letters would otherwise come more often.
 */
export function letterOf(byte: number): string | undefined {
  return byte < Math.floor(256 / letters.length) * letters.length ? letters[byte % letters.length] : undefined;
}

/** A password with 116 random bits, in parts that can be read out: `k7Fq2-9mTbx-…`. */
export function makePassword(): string {
  const drawn: string[] = [];
  while (drawn.length < parts * partLength) {
    for (const byte of crypto.getRandomValues(new Uint8Array(32))) {
      const letter = letterOf(byte);
      if (letter) {
        drawn.push(letter);
      }
    }
  }
  return Array.from({ length: parts }, (_, part) => drawn.slice(part * partLength, (part + 1) * partLength).join("")).join("-");
}

/** What is wrong with a password that somebody typed, by the rules of internal/password, or "". */
export function passwordProblem(password: string): string {
  return password === "" ? "Type a password, or let this page make one up."
    : new TextEncoder().encode(password).length > 1024 ? "At most 1,024 bytes."
    : "";
}
