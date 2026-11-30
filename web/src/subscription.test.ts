import { describe, expect, it, vi } from "vitest";
import { openSubscription } from "./subscription";

const endpoint = "/api/v1/peers/relay.example/subscription";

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

    const editor = await openSubscription("relay.example", "reader", "fixture", fetch);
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

    const editor = await openSubscription("relay.example", "reader", "fixture", fetch);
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
