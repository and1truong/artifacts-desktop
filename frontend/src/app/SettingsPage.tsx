// The settings of the app. A new one is a field of library.Settings and
// SettingsPatch and a SettingRow here.

import { useId } from "react";
import { importPath, listPath } from "../lib/router.ts";
import { AppSettings, type SettingsPatch } from "../mygo.ts";
import { artifactsChanged, useArtifactData } from "./artifacts/data.ts";
import { errorText } from "./context.ts";
import { showToast } from "./Toasts.tsx";
import { TopBar } from "./TopBar.tsx";

// The screens of every window ask for the settings again, as after a change to
// an artifact.
const change = (patch: SettingsPatch) =>
  void AppSettings.update(patch).then(artifactsChanged, (error: unknown) => showToast(errorText(error)));

export function SettingsPage() {
  const { data, error } = useArtifactData(AppSettings.get);

  return (
    <>
      <TopBar crumbs={[{ label: "Artifacts", href: listPath() }, { label: "Settings" }]} />
      <div className="content settings">
        {!data && !error && <p className="muted">Loading…</p>}
        {!data && error && (
          <p className="error" role="alert">
            Error: {error}
          </p>
        )}
        {data && (
          <SettingRow
            title="Viewer width control"
            hint="Show Fit, 768 and 390 in the viewer toolbar. Off: the artifact always fits the window."
            checked={data.viewWidthControl}
            onChange={(on) => change({ viewWidthControl: on })}
          />
        )}
        <p>
          <a href={importPath()}>Import from CC Viewer / ccweb</a>
        </p>
      </div>
    </>
  );
}

function SettingRow({
  title,
  hint,
  checked,
  onChange,
}: {
  title: string;
  hint: string;
  checked: boolean;
  onChange(on: boolean): void;
}) {
  const id = useId();
  return (
    <div className="setting-row">
      <div>
        <label htmlFor={id}>{title}</label>
        <p id={`${id}-hint`} className="muted">
          {hint}
        </p>
      </div>
      <input
        id={id}
        type="checkbox"
        role="switch"
        aria-describedby={`${id}-hint`}
        checked={checked}
        onChange={(event) => onChange(event.target.checked)}
      />
    </div>
  );
}
