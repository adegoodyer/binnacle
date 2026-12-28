// Bullets while typing in a pad: each new line starts with one, and so does the first line of an empty pad. Pasted
// text goes in as it was copied.
//
//   Enter              the next line, with the same marker and indent as this one, or "- "
//   Enter on an empty bullet, or Backspace after its marker      takes the marker away
//   Shift+Enter        a new line with no bullet

// a line's indent and marker: "- ", "* ", "+ ", "- [ ] " or "1. "
const MARKER = /^(\s*)(?:([-*+]) (\[[ xX]\] )?|(\d{1,9})([.)]) )/;
const BULLET = "- ";

// next is the marker for the line after this one. A heading, a quote or plain text is followed by a "- ".
function next(line: string): string {
  const m = MARKER.exec(line);
  if (!m) {
    return (/^\s*/.exec(line)?.[0] ?? "") + BULLET;
  }
  return m[1] + (m[4] ? `${Number(m[4]) + 1}${m[5]} ` : `${m[2]} ${m[3] ? "[ ] " : ""}`);
}

// inCode says whether text ends inside a ``` block, where a bullet would become part of the code.
function inCode(before: string): boolean {
  return (before.match(/^\s*(```|~~~)/gm)?.length ?? 0) % 2 === 1;
}

export function bullets(text: HTMLTextAreaElement): void {
  let shift = false;
  let wasEmpty = false; // the pad was empty when a phone's keyboard began a word

  // replace puts s in place of a part of the text the way typing does, so that Ctrl+Z takes it back
  const replace = (from: number, to: number, s: string): void => {
    text.setSelectionRange(from, to);
    const done = s === "" ? document.execCommand("delete") : document.execCommand("insertText", false, s);
    if (!done) {
      text.setRangeText(s, from, to, "end");
      text.dispatchEvent(new Event("input", { bubbles: true }));
    }
  };

  text.addEventListener("keydown", (e) => {
    shift = e.shiftKey;
  });

  text.addEventListener("beforeinput", (e) => {
    if (e.isComposing || !e.cancelable) {
      return;
    }
    const { value, selectionStart: from, selectionEnd: to } = text;
    const start = value.lastIndexOf("\n", from - 1) + 1;
    const end = value.indexOf("\n", from);
    const line = value.slice(start, end === -1 ? value.length : end);
    const marker = MARKER.exec(line)?.[0] ?? "";
    const atMarker = marker !== "" && from === to && from === start + marker.length; // the caret is just after it
    const bare = atMarker && line === marker;

    if (e.inputType === "insertLineBreak" || e.inputType === "insertParagraph") {
      if (shift || inCode(value.slice(0, start)) || /^\s*(```|~~~)/.test(line)) {
        return;
      }
      if (bare) {
        e.preventDefault();
        replace(start, from, "");
      } else if (from >= start + marker.length && !(from === start && line !== "")) {
        e.preventDefault();
        replace(from, to, "\n" + next(line));
      }
    } else if (e.inputType === "deleteContentBackward" && atMarker) {
      e.preventDefault();
      replace(start, from, "");
    } else if (e.inputType === "insertText" && value === "" && /^[^\s\-*+#>`~|]/.test(e.data ?? "")) {
      e.preventDefault();
      replace(0, 0, BULLET + (e.data ?? ""));
    } else if (e.inputType === "insertFromPaste" && bare && (e.data ?? "").trimEnd().includes("\n")) {
      // several lines pasted on an empty bullet take its place, so they stay as they were copied
      text.setSelectionRange(start, from);
    }
  });

  // a phone's keyboard composes words, which can't be changed until each is done
  text.addEventListener("compositionstart", () => {
    wasEmpty = text.value === "";
  });
  text.addEventListener("compositionend", () => {
    if (wasEmpty && /^[^\s\-*+#>`~|]/.test(text.value) && !text.value.includes("\n")) {
      const at = text.selectionStart + BULLET.length;
      text.setRangeText(BULLET, 0, 0);
      text.setSelectionRange(at, at);
      text.dispatchEvent(new Event("input", { bubbles: true }));
    }
    wasEmpty = false;
  });
}
