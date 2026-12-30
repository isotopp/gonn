/**
 * Puts a text on the clipboard, and says what became of it. Browsers have the interface for
 * that only over HTTPS, and may refuse it. Then the text is selected in `place`, which shows
 * it, and the old command tried.
 */
export async function copyText(text: string, place: HTMLElement): Promise<string> {
  try {
    await navigator.clipboard.writeText(text);
    return "Copied.";
  } catch {
    if (place instanceof HTMLTextAreaElement) {
      place.focus();
      place.select();
    } else {
      getSelection()?.selectAllChildren(place);
    }
    let copied = false;
    try {
      copied = document.execCommand("copy");
    } catch {
      // It is not there either.
    }
    return copied ? "Copied." : "The browser did not allow it. The text is selected: copy it with Ctrl+C or Cmd+C.";
  }
}
