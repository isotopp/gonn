import { useLayoutEffect, useMemo, useRef } from "preact/hooks";
import { useApp } from "../../../shared/views/use";
import type { App } from "../logic/app";
import { Loader, type Loaded, type LoadOptions } from "../logic/loader";

/**
 * The answer of a GET, kept fresh with `every` (milliseconds). It is loaded again when
 * the path or the query changes. With another query, the answer to the one before stays,
 * with `loading`, until the new one is there.
 */
export function useLoaded<T>(app: App, path: string, options: LoadOptions = {}): Loaded<T> & { reload(): Promise<void> } {
  const last = useRef<{ path: string; loader: Loader<T> }>(undefined);
  const loader = useMemo(() => {
    const before = last.current?.path === path ? last.current.loader.state.data : undefined;
    return new Loader<T>(app, path, options, before);
  }, [app, path, JSON.stringify(options)]);
  last.current = { path, loader };
  useLayoutEffect(() => {
    loader.start();
    return () => loader.stop();
  }, [loader]);
  return { ...useApp(loader), reload: () => loader.reload() };
}
