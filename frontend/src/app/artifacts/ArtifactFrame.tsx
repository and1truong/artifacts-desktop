// The frame an artifact is viewed in (docs/plan/04-security.md R2 and R4). Its
// content is untrusted: it runs on the origin of its own artifact, which is
// neither the app's nor another artifact's, so it has no bridge to Go and
// cannot read the app's page. The sandbox leaves out every
// allow-top-navigation, so it cannot take the window elsewhere. A link it opens
// is asked about first, and so is a download it starts (R3, R11). Nothing but an
// artifact origin goes into the frame (R6). The caller never renders it for an
// artifact that opens in a window of its own (lib/view.ts isFramed).
// With preview, it is that old version which is framed, on the history host of
// its own, where the network is always off (docs/artifacts/00-overview.md §5).
// target is where the navigation tree last sent it: another file of the
// version, a section, or both. Changing only the section does not load the page
// again (spike K4).
// Copied from ccviewer/frontend/src/app/artifacts/ArtifactFrame.tsx: a change to
// one must be checked against the other.

import { useEffect, useState } from "react";
import { artifactFrameURL } from "../../lib/frames.ts";
import { previewKey } from "../../lib/history.ts";
import { pageURL, type Target } from "../../lib/nav.ts";
import { frameKey } from "../../lib/view.ts";
import { AppInfo, type Artifact } from "../../mygo.ts";
import { errorText } from "../context.ts";

const SANDBOX =
  "allow-scripts allow-same-origin allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads";

// What came of asking for an address, and what was asked.
type Address = { of: string; url: string } | { of: string; error: string };

const OWN_PAGE: Target = { file: "", fragment: "" };

export function ArtifactFrame({
  artifact,
  preview,
  target = OWN_PAGE,
  visit = 0,
}: {
  artifact: Artifact;
  preview?: number | undefined;
  target?: Target | undefined;
  /** A new number puts a new frame in place of the old one. */
  visit?: number;
}) {
  const { id } = artifact;
  const version = preview ?? artifact.version;
  const of = preview === undefined ? id : previewKey(id, preview);
  const [address, setAddress] = useState<Address | null>(null);
  useEffect(() => {
    let stopped = false;
    // Only Go knows the origin of an artifact.
    (preview === undefined ? AppInfo.artifactURL(id) : AppInfo.historyURL(id, preview)).then(
      (url) => !stopped && setAddress({ of, url }),
      (error: unknown) => !stopped && setAddress({ of, error: errorText(error) }),
    );
    return () => {
      stopped = true;
    };
  }, [id, preview, of]);

  // Not the answer for what was shown before this.
  if (address?.of !== of) return null;
  if ("error" in address) return <p className="muted">{address.error}</p>;
  if (artifactFrameURL(address.url) === null) return null;
  return (
    <iframe
      key={`${preview === undefined ? frameKey(artifact) : of} ${visit}`}
      className="artifact-frame"
      title={id}
      sandbox={SANDBOX}
      referrerPolicy="no-referrer"
      src={artifactFrameURL(pageURL(address.url, version, target))!}
    />
  );
}
