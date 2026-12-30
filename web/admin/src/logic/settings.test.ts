import { describe, expect, it } from "vitest";
import connected from "../../../../internal/adminapi/examples/connected.json";
import example from "../../../../internal/adminapi/examples/settings.json";
import { allOf, bySection, costsOf, movedPaths, partsOf, secondsOf, sectionOf, sections, textOf, valueOf, waitingForReload, type Setting, type Settings } from "./settings";

const all = allOf(example as Settings);
const one = (key: string) => all.find((setting) => setting.key === key)!;
const reference: Record<string, string> = import.meta.glob("../../../../docs/reference/site-yaml.md", { query: "?raw", import: "default", eager: true });
const table: Record<string, string> = import.meta.glob("../../../../internal/site/table.go", { query: "?raw", import: "default", eager: true });

describe("the sections", () => {
  it("have all settings of gonn, and headings that the reference has", () => {
    const keys = [...Object.values(table)[0]!.matchAll(/^\t\{Key: "([^"]+)"/gm)].map(([, key]) => key!);
    expect(keys.length).toBeGreaterThan(50);
    expect(keys.filter((key) => !sections.includes(sectionOf(key)))).toEqual([]);
    const headings = [...Object.values(reference)[0]!.matchAll(/^#+ (.*)$/gm)].map(([, text]) => text!.toLowerCase().replaceAll(" ", "-"));
    expect(headings).toEqual(expect.arrayContaining(sections.map(({ reference }) => reference)));
  });

  it("leave out none of the settings, also of a newer gonn", () => {
    const newer = { ...one("web.admin"), key: "novel.thing" };
    expect(bySection([...all, newer]).flatMap(({ settings }) => settings)).toHaveLength(all.length + 1);
    expect(bySection([newer])).toMatchObject([{ section: { title: "Others" } }]);
  });
});

describe("a value", () => {
  it("is shown as somebody reads it", () => {
    const shown = (kind: string, value: string, more: Partial<Setting> = {}) => textOf({ ...one("path-identity"), kind, ...more }, value);
    expect([shown("boolean", "true"), shown("boolean", "false"), shown("string", ""), shown("address", "")]).toEqual(["on", "off", "not set", "none"]);
    expect(["240h0m0s", "2160h", "1m30s", "20s", "500ms", "25h1m1s"].map((value) => shown("duration", value))).toEqual(
      ["10 days", "90 days", "1 minute 30 seconds", "20 seconds", "500ms", "25h1m1s"]);
    expect(["67108864", "1GiB", "100", "0", "1536"].map((value) => shown("size or 0", value))).toEqual(["64 MiB", "1 GiB", "100 bytes", "0", "1.5 KiB"]);
    expect(shown("integer", "131072", { key: "articles.max-bytes" })).toBe("128 KiB");
    expect(shown("integer", "131072")).toBe("131072");
    expect([shown("string", "set", { secret: true }), shown("string", "", { secret: true })]).toEqual(["set, not shown", "not set"]);
  });

  it("goes into its field and comes back the same", () => {
    expect(partsOf("duration", "240h0m0s")).toEqual({ number: "10", unit: "days" });
    expect(partsOf("duration", "1m30s")).toEqual({ number: "90", unit: "seconds" });
    expect(partsOf("duration", "1.5s")).toEqual({ number: "1500", unit: "milliseconds" });
    expect(partsOf("size", "67108864")).toEqual({ number: "64", unit: "MiB" });
    expect(partsOf("size", "100")).toEqual({ number: "100", unit: "bytes" });
    expect(partsOf("size or 0", "0")).toEqual({ number: "0", unit: "KiB" });
    expect(partsOf("string", "x")).toEqual({ number: "x", unit: "" });
    for (const value of ["240h0m0s", "90s", "20s", "1ms", "1500ms", "36h", "7m"]) {
      const { number, unit } = partsOf("duration", value);
      expect(secondsOf(valueOf("duration", number, unit)), value).toBe(secondsOf(value));
    }
    for (const value of ["67108864", "100", "0", "1536"]) {
      const { number, unit } = partsOf("size", value);
      expect(valueOf("size", number, unit)).toBe(value);
    }
    expect(valueOf("duration", "1,5", "hours")).toBe("90m");
  });

  it("goes to gonn as it was typed if it is no number", () => {
    expect([valueOf("duration", " soon ", "hours"), valueOf("duration", "-1", "hours"), valueOf("size", "", "MiB"), valueOf("integer", "lots", "")]).toEqual(["soon", "-1", "", "lots"]);
    expect(valueOf("duration", "0", "days")).toBe("0s"); // gonn says why not.
  });
});

describe("before a change", () => {
  const costs = (key: string, value: string, host = "news.example.net:8443", more: Record<string, string> = {}) =>
    together({ [key]: value }, host, more);
  const together = (changes: Record<string, string>, host = "news.example.net:8443", more: Record<string, string> = {}) =>
    costsOf(changes, { value: (name) => more[name] ?? one(name)?.value ?? "", connected, protocol: "https:", host });
  const words = (key: string, value: string, more?: Record<string, string>) => costs(key, value, undefined, more).warnings.join(" ");

  it("the page says who loses the connection", () => {
    expect(words("nntp.enabled", "false")).toMatch(/2 peers that feed gonn, and 1 reader over NNTP.*other sites: 3 are connected now/);
    expect(words("nntp.starttls", "0.0.0.0:1119")).toMatch(/connect to 0\.0\.0\.0:119 any more\. Connected now: 2 peers/);
    expect(words("reader.enabled", "false")).toMatch(/1 reader over NNTP.*Peers stay/);
    expect(words("web.enabled", "false")).toMatch(/4 sessions of readers in the last ten minutes, and 2 sessions of admins/);
    expect(words("web.readers", "false", { "web.readers": "true" })).toMatch(/4 sessions/);
    expect(words("metrics.address", "0.0.0.0:1", { "metrics.enabled": "true", "metrics.address": "127.0.0.1:1" })).toMatch(/at 127\.0\.0\.1:1 has to be told.*2 peers/);
    expect(words("metrics.enabled", "false", { "metrics.enabled": "true" })).toMatch(/2 peers/);
    expect(costsOf({ "nntp.enabled": "false" }, { value: () => "true", connected: undefined, protocol: "", host: "" }).warnings.join()).toContain("did not say who is connected");
  });

  it("asks also where the values are gone or nobody could log in", () => {
    expect(words("search.enabled", "false")).toContain("deletes the header file");
    expect(words("controls.check-signatures", "false")).toContain("none takes effect by itself");
    expect(words("articles.history-window", "24h")).toContain("forgets");
    expect(words("web.login-wait", "1ms")).toContain("gonn config set web.login-wait 20s");
    expect(words("login.deadline", "1s")).toContain("Peers and readers");
  });

  it("judges the settings of a reload as they will be together", () => {
    const words = (changes: Record<string, string>, more?: Record<string, string>) => together(changes, undefined, more).warnings.join(" ");
    const metrics = { "metrics.enabled": "false", "metrics.address": "127.0.0.1:9564" };
    // In both orders.
    for (const changes of [{ "metrics.enabled": "true", "metrics.address": "0.0.0.0:9999" }, { "metrics.address": "0.0.0.0:9999", "metrics.enabled": "true" }]) {
      expect(words(changes, metrics)).toMatch(/^Whoever reaches 0\.0\.0\.0:9999 can read.*2 peers/);
      expect(words(changes, metrics)).not.toContain("9564");
    }
    expect(words({ "metrics.enabled": "false", "metrics.address": "0.0.0.0:9999" }, { ...metrics, "metrics.enabled": "true" })).not.toContain("9999");
    // Nobody stays connected, and nobody needs the new address.
    const closed = words({ "nntp.enabled": "false", "nntp.starttls": "0.0.0.0:1119", "reader.enabled": "false", "metrics.enabled": "true" }, metrics);
    expect(closed).toContain("Peers and readers cannot connect any more");
    expect(closed).not.toMatch(/Peers stay connected|not affected|new address/);
    // Readers were not connected before.
    expect(words({ "reader.enabled": "false" }, { "nntp.enabled": "false" })).toBe("");
    // The two listeners change places, so nobody is cut off.
    const swapped = words({ "nntp.starttls": "0.0.0.0:563", "nntp.implicit-tls": "0.0.0.0:119" }, { "nntp.implicit-tls": "0.0.0.0:563" });
    expect(swapped).toMatch(/0\.0\.0\.0:119 is for implicit TLS then.*0\.0\.0\.0:563 is for STARTTLS then/);
    expect(swapped).not.toContain("cut off");
    expect(words({ "web.enabled": "false", "web.readers": "false", "web.peers": "false", "web.address": "0.0.0.0:9443" })).toMatch(/^This closes the web service[^.]*\.[^.]*\.$/);
  });

  it("does not promise a new address for a page that is switched off as well", () => {
    expect(together({ "web.address": "0.0.0.0:9443", "web.admin": "false" }).cut).toEqual({
      undo: "gonn config set web.address 0.0.0.0:8443 && gonn config set web.admin true", unknown: "Only a command brings it back.",
    });
    expect(together({ "web.enabled": "false", "web.admin": "false" }).cut!.undo).toBe("gonn config set web.admin true && gonn config set web.enabled true");
  });

  it("asks nothing if nobody loses anything", () => {
    for (const [key, value] of [["nntp.enabled", "true"], ["articles.max-bytes", "300000"], ["articles.history-window", "2400h"], ["web.login-wait", "30s"], ["web.admin", "true"], ["metrics.address", "127.0.0.1:1"]] as const) {
      expect(costs(key, value), key).toEqual({ warnings: [], cut: undefined });
    }
    expect(costs("nntp.implicit-tls", "0.0.0.0:563", undefined, { "nntp.implicit-tls": "" }).warnings).toEqual([]);
  });

  it("names the command that brings the page back", () => {
    expect(costs("web.admin", "false").cut).toMatchObject({ undo: "gonn config set web.admin true" });
    expect(costs("web.enabled", "false").cut).toMatchObject({ undo: "gonn config set web.enabled true" });
    expect(costs("web.address", "0.0.0.0:9443").cut).toEqual({ undo: "gonn config set web.address 0.0.0.0:8443", address: "https://news.example.net:9443/admin/" });
    expect(costs("web.address", "x:1", undefined, { "web.address": "[::]:8443" }).cut!.undo).toBe("gonn config set web.address '[::]:8443'");
  });

  it("knows where the page is after the change, or says that it does not", () => {
    const moved = (value: string, host?: string) => costs("web.address", value, host).cut!;
    expect(moved("192.0.2.7:443").address).toBe("https://192.0.2.7/admin/");
    expect(moved("[2001:db8::7]:9443").address).toBe("https://[2001:db8::7]:9443/admin/");
    expect(moved("127.0.0.1:9443", "localhost:8443").address).toBe("https://localhost:9443/admin/");
    expect(moved("127.0.0.1:9443").unknown).toContain("only be reached from the computer");
    expect(moved("0.0.0.0:0").unknown).toContain("gonn stats");
    expect(moved("0.0.0.0:9443", "news.example.net").unknown).toContain("proxy");
    expect(moved("").address).toBeUndefined();
  });
});

it("a reload brings what waits in the file, but not what a flag hides or a restart needs", () => {
  expect(one("articles.max-bytes").set_by && one("articles.max-bytes").waiting && one("sync.interval").waiting).toBeTruthy();
  const ready = { ...one("web.login-wait"), waiting: "30s" };
  expect(waitingForReload([...all, ready]).map(({ key }) => key)).toEqual(["metrics.token-file", "web.login-wait"]);
  expect(movedPaths(all).map(({ key }) => key)).toEqual(["paths.storage"]);
});
