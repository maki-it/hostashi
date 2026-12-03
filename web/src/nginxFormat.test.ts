// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from "vitest";
import { formatNginx } from "./nginxFormat";

describe("formatNginx", () => {
  it("indents blocks and puts one directive on each line", () => {
    expect(formatNginx("location /ws/ {proxy_pass http://10.0.0.5:8080;   proxy_read_timeout    1h;}expires 1h;")).toBe(
      "location /ws/ {\n    proxy_pass http://10.0.0.5:8080;\n    proxy_read_timeout 1h;\n}\nexpires 1h;\n",
    );
  });

  it("nests blocks", () => {
    expect(formatNginx("location /a/ {\nlocation /a/b/ {\nreturn 403;\n}\n}")).toBe("location /a/ {\n    location /a/b/ {\n        return 403;\n    }\n}\n");
  });

  it("keeps quotes, escapes and variables as written", () => {
    expect(formatNginx(`add_header   X-A "a  b; {c}"  always;\nreturn 302 'https://$host$request_uri';\nset $x \\;;\nadd_header X-B \${host}y;`)).toBe(
      `add_header X-A "a  b; {c}" always;\nreturn 302 'https://$host$request_uri';\nset $x \\;;\nadd_header X-B \${host}y;\n`,
    );
  });

  it("keeps comments where they are", () => {
    expect(formatNginx("# headers\nadd_header X-A b;   # trailing\nlocation / {\n# inside\nexpires 1h;\n}")).toBe(
      "# headers\nadd_header X-A b; # trailing\nlocation / {\n    # inside\n    expires 1h;\n}\n",
    );
  });

  it("keeps one blank line between groups", () => {
    expect(formatNginx("expires 1h;\n\n\n\nadd_header X-A b;\n")).toBe("expires 1h;\n\nadd_header X-A b;\n");
  });

  it("leaves empty text empty", () => {
    expect(formatNginx("  \n\n")).toBe("");
  });

  it.each([
    ["an open quote", 'add_header X-A "b;'],
    ["a missing brace", "location / {\nexpires 1h;"],
    ["an extra brace", "expires 1h;\n}"],
    ["a missing semicolon", "expires 1h"],
    ["a block without a name", "{ expires 1h; }"],
  ])("gives up on %s", (_, src) => {
    expect(formatNginx(src)).toBeNull();
  });

  it("is stable", () => {
    const once = formatNginx("location /x { # a\nproxy_pass http://127.0.0.1:3000;\n\n\nadd_header X \"y\";}")!;
    expect(formatNginx(once)).toBe(once);
  });
});
