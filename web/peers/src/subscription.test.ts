import { afterEach, describe, expect, it, vi } from "vitest";
import { connect, errorMessage, withNotice } from "./connection";
import { openSubscription } from "./subscription";

const endpoint = "/peers/api/v1/relay.example/subscription";

function document(requested: string, tag: string, allowed = "local.*"): Response {
  return Response.json(
    { allowed, requested, effective: { allowed, requested }, effectiveGroups: [requested] },
    { headers: { ETag: tag } },
  );
}

describe("subscription editor", () => {
  it("saves only requested patterns with the current strong ETag", async () => {
    const fetch = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValueOnce(document("local.old", '"initial"'))
      .mockResolvedValueOnce(document("local.new", '"saved"', "local.*,comp.*"));

    const editor = await openSubscription(connect("relay.example", "reader", "fixture", fetch));
    expect(editor.view.requested).toBe("local.old");
    expect(editor.view.effectiveGroups).toEqual(["local.old"]);
    await expect(editor.save("local.new")).resolves.toBe("saved");
    expect(editor.view.effective.allowed).toBe("local.*,comp.*");
    expect(editor.view.effectiveGroups).toEqual(["local.new"]);

    const [path, request] = fetch.mock.calls[1] ?? [];
    expect(path).toBe(endpoint);
    expect(request).toMatchObject({
      method: "PUT",
      body: '{"requested":"local.new"}',
      credentials: "omit",
      redirect: "error",
    });
    expect(new Headers(request?.headers).get("If-Match")).toBe('"initial"');
    expect(new Headers(request?.headers).get("Authorization")).toBe(
      "Basic cmVhZGVyOmZpeHR1cmU=",
    );
  });

  it("keeps the last view on conflict and requires reload before another save", async () => {
    const fetch = vi
      .fn<typeof globalThis.fetch>()
      .mockResolvedValueOnce(document("local.old", '"initial"'))
      .mockResolvedValueOnce(new Response("reload", { status: 412 }))
      .mockResolvedValueOnce(document("local.other", '"reloaded"'))
      .mockResolvedValueOnce(document("local.mine", '"saved"'));

    const editor = await openSubscription(connect("relay.example", "reader", "fixture", fetch));
    await expect(editor.save("local.mine")).resolves.toBe("conflict");
    expect(editor.conflict).toBe(true);
    expect(editor.view.requested).toBe("local.old");
    await expect(editor.save("local.mine")).resolves.toBe("conflict");
    expect(fetch).toHaveBeenCalledTimes(2);

    await editor.reload();
    expect(editor.conflict).toBe(false);
    expect(editor.view.requested).toBe("local.other");
    await expect(editor.save("local.mine")).resolves.toBe("saved");
    expect(new Headers(fetch.mock.calls[3]?.[1]?.headers).get("If-Match")).toBe(
      '"reloaded"',
    );
  });
});

describe("a server that makes a login wait", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  // answerAfter is a fetch with a slow server that obeys its signal.
  function answerAfter(milliseconds: number): typeof fetch {
    return (_input, init) =>
      new Promise((resolve, reject) => {
        setTimeout(() => resolve(document("local.*", '"late"')), milliseconds);
        init?.signal?.addEventListener("abort", () => reject(init.signal?.reason));
      });
  }

  function fakeTime(): void {
    vi.useFakeTimers();
    // The real one does not obey the fake clock.
    vi.spyOn(AbortSignal, "timeout").mockImplementation((milliseconds) => {
      const controller = new AbortController();
      setTimeout(() => controller.abort(new DOMException("late", "TimeoutError")), milliseconds);
      return controller.signal;
    });
  }

  it("waits longer than the longest delay and the wait for a slot together", async () => {
    fakeTime();
    const opened = openSubscription(connect("relay.example", "reader", "fixture", answerAfter(51_000)));
    await vi.advanceTimersByTimeAsync(51_000);
    expect((await opened).view.requested).toBe("local.*");
  });

  it("gives up in the end, and does not blame the connection", async () => {
    fakeTime();
    const opened = openSubscription(connect("relay.example", "reader", "fixture", answerAfter(600_000))).catch(errorMessage);
    await vi.advanceTimersByTimeAsync(600_000);
    expect(await opened).toBe("The server did not answer in time. Try again in a minute.");
    expect(errorMessage(new TypeError("fetch failed"))).toContain("Could not reach");
  });

  it("gives notice only when an answer takes long", async () => {
    vi.useFakeTimers();
    const notice = vi.fn();
    const answer = new Promise((resolve) => setTimeout(resolve, 10_000, "answer"));
    const waiting = withNotice(answer, notice);
    await vi.advanceTimersByTimeAsync(1_000);
    expect(notice).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(9_000);
    expect(notice).toHaveBeenCalledOnce();
    await expect(waiting).resolves.toBe("answer");

    notice.mockClear();
    await expect(withNotice(Promise.reject(new Error("no")), notice)).rejects.toThrow("no");
    await vi.advanceTimersByTimeAsync(60_000);
    expect(notice).not.toHaveBeenCalled();
  });
});

describe("a locked-out address", () => {
  it.each([
    ["900", "Too many failed logins from your address. It is locked out for at most 15 minutes. Check the login before you try again."],
    ["61", "at most 2 minutes."],
    ["60", "at most 60 seconds."],
    ["1", "at most 1 second."],
    [null, "Too many failed logins from your address. It is locked out for a while. Check"],
    ["Thu, 17 Dec 2026 12:00:00 GMT", "locked out for a while."],
  ])("is told how long to wait: %s", async (after, text) => {
    const headers = after === null ? undefined : { "Retry-After": after };
    const fetch = async () => new Response("Too many failed logins", { status: 429, headers });
    const error = await openSubscription(connect("relay.example", "reader", "fixture", fetch)).catch((reason) => reason);
    expect(error).toMatchObject({ status: 429 });
    expect(errorMessage(error)).toContain(text);
  });
});
