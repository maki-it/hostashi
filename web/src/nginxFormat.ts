// SPDX-License-Identifier: AGPL-3.0-or-later

// formatNginx lays out an nginx snippet: one directive per line, blocks
// indented by four spaces, single spaces between arguments. It only moves
// whitespace: words, quotes and comments stay exactly as written, so the
// result means the same to nginx. The server still checks every snippet on
// save. It returns null when the text cannot be read (an open quote or
// braces that do not match), so the caller leaves the text alone.

type Token = { kind: "word" | ";" | "{" | "}" | "comment"; text: string; line: number };

function tokenize(src: string): Token[] | null {
  const out: Token[] = [];
  let line = 1;
  let i = 0;
  while (i < src.length) {
    const ch = src[i]!;
    if (ch === "\n") {
      line++;
      i++;
      continue;
    }
    if (ch === " " || ch === "\t" || ch === "\r") {
      i++;
      continue;
    }
    if (ch === "#") {
      const end = src.indexOf("\n", i);
      const stop = end === -1 ? src.length : end;
      out.push({ kind: "comment", text: src.slice(i, stop).trimEnd(), line });
      i = stop;
      continue;
    }
    if (ch === ";" || ch === "{" || ch === "}") {
      out.push({ kind: ch, text: ch, line });
      i++;
      continue;
    }
    // A word, which may hold quoted parts, escapes and ${var}.
    const start = i;
    const startLine = line;
    while (i < src.length) {
      const c = src[i]!;
      if (c === "\\") {
        if (src[i + 1] === "\n") line++;
        i += 2;
        continue;
      }
      if (c === '"' || c === "'") {
        let j = i + 1;
        while (j < src.length && src[j] !== c) {
          if (src[j] === "\\") j++;
          else if (src[j] === "\n") line++;
          j++;
        }
        if (j >= src.length) return null;
        i = j + 1;
        continue;
      }
      if (c === "{" && src[i - 1] === "$") {
        const close = src.indexOf("}", i);
        if (close === -1) return null;
        i = close + 1;
        continue;
      }
      if (c === " " || c === "\t" || c === "\r" || c === "\n" || c === ";" || c === "{" || c === "}" || c === "#") break;
      i++;
    }
    if (i > src.length) return null;
    out.push({ kind: "word", text: src.slice(start, i), line: startLine });
  }
  return out;
}

export function formatNginx(src: string): string | null {
  const tokens = tokenize(src);
  if (!tokens) return null;
  const lines: string[] = [];
  let depth = 0;
  let words: string[] = [];
  // lastLine is the source line of the token that ended the previous output
  // line, so that a comment on that line stays behind it and blank lines
  // between statements are kept (one at most).
  let lastLine = 0;
  const pad = () => "    ".repeat(depth);
  const blank = (line: number) => {
    if (lastLine > 0 && line > lastLine + 1 && lines.length > 0 && lines[lines.length - 1] !== "") lines.push("");
  };
  let first = 0;

  for (const tk of tokens) {
    switch (tk.kind) {
      case "word":
        if (words.length === 0) {
          blank(tk.line);
          first = tk.line;
        }
        words.push(tk.text);
        break;
      case ";":
        if (words.length === 0) {
          // An empty statement: nginx ignores it, so does the layout.
          break;
        }
        lines.push(pad() + words.join(" ") + ";");
        words = [];
        lastLine = tk.line;
        break;
      case "{":
        if (words.length === 0) return null;
        lines.push(pad() + words.join(" ") + " {");
        words = [];
        depth++;
        lastLine = tk.line;
        break;
      case "}":
        if (words.length > 0 || depth === 0) return null;
        depth--;
        lines.push(pad() + "}");
        lastLine = tk.line;
        break;
      case "comment":
        if (words.length > 0) {
          // A comment inside an unfinished directive: keep the words so far
          // on their own line, as nginx reads them the same.
          lines.push(pad() + words.join(" "));
          words = [];
          lastLine = first;
        }
        if (tk.line === lastLine && lines.length > 0) {
          lines[lines.length - 1] += " " + tk.text;
        } else {
          blank(tk.line);
          lines.push(pad() + tk.text);
        }
        lastLine = tk.line;
        break;
    }
  }
  if (depth !== 0 || words.length > 0) return null;
  return lines.length === 0 ? "" : lines.join("\n") + "\n";
}
