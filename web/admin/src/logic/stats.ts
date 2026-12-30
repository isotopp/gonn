// The parts of GET /stats that the pages of the metrics use.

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
