// @title Network probes in TSX
// The network probes of the HTML artifact, run from index.tsx through the
// wrapper page and the TSX runtime.
import { useEffect } from "react";

import "./net.js";

export default function Net() {
  useEffect(() => {
    (globalThis as unknown as { ccvNet(): void }).ccvNet();
  }, []);
  return <p>Synthetic hostile TSX artifact: the network probes.</p>;
}
