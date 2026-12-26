// The command palette asks the viewer to open its panel of Claude. The request
// waits for a viewer that is still loading its artifact.

import { useEffect, useRef } from "react";

let pending: string | null = null;
const listeners = new Set<() => void>();

export function askRevise(id: string): void {
  pending = id;
  for (const listener of listeners) listener();
}

/** Calls open for a request about the artifact id. */
export function useReviseRequest(id: string, open: () => void): void {
  const latest = useRef(open);
  latest.current = open;
  useEffect(() => {
    const take = () => {
      if (pending !== id) return;
      pending = null;
      latest.current();
    };
    take();
    listeners.add(take);
    return () => void listeners.delete(take);
  }, [id]);
}
