// "New with Claude": a brief, from which the in-app agent writes a new artifact.

import { listPath } from "../../lib/router.ts";
import { folderTree } from "../../lib/organize.ts";
import { Organize } from "../../mygo.ts";
import { useApp } from "../context.ts";
import { TopBar } from "../TopBar.tsx";
import { ClaudeCreateForm } from "./ClaudeForms.tsx";
import { useArtifactData } from "./data.ts";

export function ClaudePage({ folder }: { folder: number }) {
  const { router } = useApp();
  const overview = useArtifactData(Organize.overview).data;
  const into = folder ? folderTree(overview?.folders ?? []).find((n) => n.folder.id === folder) : undefined;

  return (
    <>
      <TopBar
        crumbs={[
          { label: "Artifacts", href: listPath() },
          ...(into ? [{ label: into.path, href: listPath([], folder) }] : []),
          { label: "New with Claude" },
        ]}
      />
      <div className="content claude">
        <header className="art-header">
          <h1>New with Claude</h1>
          <p className="muted">Claude writes the files. It gets no tools, and the artifact starts with the network off.</p>
        </header>
        <ClaudeCreateForm router={router} folder={folder} />
      </div>
    </>
  );
}
