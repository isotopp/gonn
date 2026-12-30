import { describe, expect, it } from "vitest";
import attention from "../../../../internal/adminapi/examples/attention.json";
import overview from "../../../../internal/adminapi/examples/overview.json";
import {
  attentionEvery, coverageText, inboundText, isAway, keyOf, linkOf, newsOf, numbersEvery, outboundText, patience, sizeText, verdictOf, waitingText,
  type Attention, type Item, type Numbers, type Peer,
} from "./overview";
import type { Page } from "./pages";
import { duration } from "./time";

const { items } = attention as Attention;
const { articles, peers } = overview as Numbers;
const named = (name: string) => items.find((item) => item.name === name)!;

it("news is on the page within 10 seconds, also if gonn's list is as old as it can be", () => {
  const oldest = 5_000; // interval in internal/attention/watch.go
  expect(oldest + attentionEvery).toBeLessThan(10_000);
  expect(attentionEvery + patience).toBeLessThan(10_000);
  expect(numbersEvery).toBeLessThan(10_000);
});

describe("what is new", () => {
  it("is known by its name and what it is about, not by its text or place", () => {
    expect(new Set(items.map(keyOf)).size).toBe(items.length);
    const [first, second] = [named("long-queue"), named("peer-takes-nothing")];
    expect(newsOf([first, second], [second, { ...first, text: "20001 articles wait." }])).toBe("");
    expect(newsOf([first], [{ ...first, about: { kind: "peer", name: "other.example" }, text: "7 articles wait." }])).toBe("Warning: 7 articles wait.");
  });

  it("is all that was not there, with how bad it is", () => {
    expect(newsOf([], [named("no-articles"), named("control-messages-wait")])).toBe(
      "Urgent: gonn has accepted no article for an hour. Look at the peers that send to this site. To decide: 1 control message waits for your review.");
    expect(newsOf(items, [])).toBe("");
  });
});

it("the verdict goes by the worst, and a decision that waits is nothing wrong", () => {
  const [urgent, warning, notice] = (["urgent", "warning", "notice"] as const).map((severity): Item => ({ ...named("no-articles"), severity })) as [Item, Item, Item];
  const verdict = (...list: Item[]) => Object.values(verdictOf(list));
  expect(verdict()).toEqual(["well", "All is well", "Nothing needs your attention."]);
  expect(verdict(notice)).toEqual(["notice", "Nothing is wrong", "1 thing waits for your decision."]);
  expect(verdict(warning)).toEqual(["warning", "1 warning", ""]);
  expect(verdict(urgent, warning, warning, notice, notice)).toEqual(["urgent", "1 urgent problem, 2 warnings", "2 things wait for your decision."]);
});

it("all is not well while articles wait for a peer that is not connected", () => {
  const [both, broken, down] = peers as [Peer, Peer, Peer];
  expect(verdictOf([], [both, broken]).mood).toBe("well"); // Paused, as the operator wants it.
  expect(verdictOf([], [both, down])).toEqual({ mood: "notice", title: "No warnings", text: "But articles wait for a peer that is not connected. After an hour, that is a warning." });
  expect(verdictOf([], [down, down]).text).toContain("2 peers that are not connected");
  expect(verdictOf([named("long-queue")], [down]).title).toBe("1 warning");
});

describe("the page for an item", () => {
  const page = (path: string, title: Page["title"], access: Page["access"] = "read-only"): Page => ({ path, title, access, view: () => null });
  const all = [page("/", "Overview"), page("/feed", "Feed"), page("/peers", "Peers")];

  it("is linked only if the app has it and the account may open it", () => {
    expect(linkOf([all[0]!], "full", named("no-articles"))).toBeUndefined();
    expect(linkOf(all, "read-only", named("no-articles"))).toEqual({ address: "#/feed", title: "Feed" });
    expect(linkOf([page("/feed", "Feed", "full")], "read-only", named("no-articles"))).toBeUndefined();
    expect(linkOf(all, "full", named("certificate-ends"))).toBeUndefined();
  });

  it("is that of the peer, if peers have one", () => {
    expect(linkOf(all, "full", named("long-queue"))).toEqual({ address: "#/peers", title: "Peers" });
    const own = [...all, page("/peers/:peer", ({ peer }) => peer!)];
    expect(linkOf(own, "full", named("long-queue"))).toEqual({ address: "#/peers/down.example", title: "down.example" });
  });
});

it("a peer has the state of each direction", () => {
  expect(peers.map((peer) => [peer.name, inboundText(peer), outboundText(peer), waitingText(peer)])).toEqual([
    ["both.example", "active", "2 connections", "12"],
    ["broken.example", "–", "paused", "not known"],
    ["down.example", "–", "not connected", "20,000"],
    ["neither.example", "–", "–", "–"],
    ["sender.example", "paused", "–", "–"],
  ]);
  expect(peers.filter(isAway).map(({ name }) => name)).toEqual(["down.example"]);
  const idle = { name: "idle.example", inbound: null, outbound: { paused: false, waiting: 0, connections: 0 } };
  expect(outboundText(idle)).toBe("nothing to send");
  expect(outboundText({ ...idle, outbound: { ...idle.outbound, connections: 1 } })).toBe("1 connection");
});

it("the numbers of a day say which part of it they are for", () => {
  expect(coverageText(articles!, duration)).toBe("");
  expect(coverageText({ ...articles!, minutes: 185 }, duration)).toBe("gonn has numbers for 3 hours 5 minutes of this time.");
  expect(coverageText({ ...articles!, minutes: 0 }, duration)).toContain("no numbers yet");
  expect([0, 1023, 1536, articles!.accepted_bytes, 2 ** 60].map(sizeText)).toEqual(["0 bytes", "1023 bytes", "1.5 KiB", "4.5 GiB", "1024.0 PiB"]);
});
