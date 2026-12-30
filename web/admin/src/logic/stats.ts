// The parts of GET /stats and GET /metrics/peers that the pages of the metrics use.

export interface Stats {
  readonly uptime_seconds: number;
  readonly admission: { readonly state: string; readonly reason: string };
  readonly article_store: { readonly size_bytes: number | null };
  readonly spools: readonly { readonly name: string }[];
  readonly outbound: readonly OutboundStats[];
}

/** Counts are since the start of gonn. */
export interface OutboundStats {
  readonly name: string;
  readonly accepted: number;
  readonly refused: number;
  readonly deferred: number;
  /** null if the queue cannot be read. */
  readonly waiting: number | null;
  readonly open_connections: number;
}

/** The feeds with a peer: from it, and to it. One without an agreement is null. */
export interface PeerDirections {
  readonly name: string;
  readonly inbound: { readonly paused: boolean } | null;
  readonly outbound: { readonly paused: boolean } | null;
}

export interface PeersAnswer {
  readonly peers: readonly PeerDirections[];
}

/** The feeds in a few words, such as "to it, from it (paused)". */
export function feedsText({ inbound, outbound }: PeerDirections): string {
  const feeds = [outbound && `to it${outbound.paused ? " (paused)" : ""}`, inbound && `from it${inbound.paused ? " (paused)" : ""}`].filter(Boolean);
  return feeds.length > 0 ? feeds.join(", ") : "none";
}
