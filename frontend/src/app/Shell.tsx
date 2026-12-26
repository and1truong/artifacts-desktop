// The shell around every screen: routing, links, global keys, toasts, dialogs
// and errors. Copied, in part, from ccviewer/frontend/src/app/Shell.tsx.

import { Component, type ReactNode, useLayoutEffect, useMemo, useSyncExternalStore } from "react";
import { mayStepHistory, shortcutFor } from "../../../../ccviewer/frontend/src/lib/keys.ts";
import { inboxMessage } from "../lib/inbox.ts";
import { linkAction, listPath, type Route, type Router, screenKey } from "../lib/router.ts";
import { AppInfo, events } from "../mygo.ts";
import { ArtifactList } from "./artifacts/ArtifactList.tsx";
import { ClaudePage } from "./artifacts/ClaudePage.tsx";
import { CollectionPage } from "./artifacts/CollectionPage.tsx";
import { CreatePage } from "./artifacts/CreatePage.tsx";
import { ImportPage } from "./artifacts/ImportPage.tsx";
import { TrashPage } from "./artifacts/TrashPage.tsx";
import { ViewerPage } from "./artifacts/ViewerPage.tsx";
import { type App, AppContext, errorText, isComposing, overlays } from "./context.ts";
import { cancelDialogs, DialogHost } from "./Dialogs.tsx";
import { LinkStatus } from "./ExternalLink.tsx";
import { PaletteHost } from "./Palette.tsx";
import { SettingsPage } from "./SettingsPage.tsx";
import { clearToast, showToast, Toasts } from "./Toasts.tsx";
import { TopBar } from "./TopBar.tsx";

export function Shell({ router }: { router: Router }) {
  const { route } = useSyncExternalStore(router.subscribe, router.location);
  const screen = screenKey(route);
  const app = useMemo<App>(() => ({ router }), [router]);

  useLayoutEffect(
    () =>
      router.onScreenChange(() => {
        clearToast();
        cancelDialogs();
      }),
    [router],
  );
  // A body, not an expression: an effect's return value is its cleanup, and some
  // webviews make scrollTo return a Promise.
  useLayoutEffect(() => {
    window.scrollTo(0, 0);
  }, [screen]);
  useLinks(router);
  useKeys();
  useHistoryMenu();
  useInboxToasts();

  return (
    <div>
      <main className="main">
        <AppContext value={app}>
          <ScreenBoundary key={screen}>
            <Screen route={route} />
          </ScreenBoundary>
          <PaletteHost />
        </AppContext>
      </main>
      <DialogHost />
      <Toasts />
      <LinkStatus />
    </div>
  );
}

function Screen({ route }: { route: Route }) {
  switch (route.page) {
    case "artifact":
      return <ViewerPage id={route.id} collection={route.collection} />;
    case "collection":
      return <CollectionPage id={route.id} />;
    case "new":
      return <CreatePage folder={route.folder ?? 0} />;
    case "claude":
      return <ClaudePage folder={route.folder ?? 0} />;
    case "trash":
      return <TrashPage />;
    case "settings":
      return <SettingsPage />;
    case "import":
      return <ImportPage />;
    case "list":
      return <ArtifactList tags={route.tags} folder={route.folder ?? 0} q={route.q ?? ""} />;
  }
}

// Clicks on links. A component that handles a click itself calls
// preventDefault. A layout effect: a passive one runs after the first paint,
// and a link clicked before then would load the page anew instead.
function useLinks(router: Router): void {
  useLayoutEffect(() => {
    const onClick = (event: MouseEvent) => {
      if (event.defaultPrevented || !(event.target instanceof Element)) return;
      const link = event.target.closest("a[href]");
      if (!link) return;
      const action = linkAction({
        href: link.getAttribute("href") ?? "",
        base: window.location.href,
        button: event.button,
        metaKey: event.metaKey,
        ctrlKey: event.ctrlKey,
        shiftKey: event.shiftKey,
        altKey: event.altKey,
        target: link.getAttribute("target") ?? "",
        download: link.hasAttribute("download"),
      });
      if (action.kind === "default") return;
      event.preventDefault();
      const report = (error: unknown) => showToast(errorText(error));
      if (action.kind === "navigate") router.navigate(action.path);
      else if (action.kind === "window") AppInfo.openWindow(action.path).catch(report);
      else if (action.kind === "external") AppInfo.openExternal(action.url).catch(report);
    };
    document.addEventListener("click", onClick);
    return () => document.removeEventListener("click", onClick);
  }, [router]);
}

// Back and Forward of the History menu (internal/app/menu.go).
function useHistoryMenu(): void {
  useLayoutEffect(
    () =>
      events.historyStep.on((delta) => {
        if (mayStepHistory(document.activeElement as HTMLElement | null, overlays.isOpen)) window.history.go(delta);
      }),
    [],
  );
}

// What became of requests of the command line (internal/app/inbox.go).
function useInboxToasts(): void {
  useLayoutEffect(() => events.inboxApplied.on((results) => showToast(inboxMessage(results ?? []))), []);
}

// Esc closes the topmost overlay.
function useKeys(): void {
  useLayoutEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const shortcut = shortcutFor(
        {
          key: event.key,
          metaKey: event.metaKey,
          ctrlKey: event.ctrlKey,
          altKey: event.altKey,
          shiftKey: event.shiftKey,
          isComposing: isComposing(event),
        },
        document.activeElement as HTMLElement | null,
        overlays.isOpen,
      );
      // Something nearer the focus may have dealt with the key.
      if (shortcut?.kind !== "closeOverlay" || event.defaultPrevented) return;
      event.preventDefault();
      overlays.closeTop();
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, []);
}

// An error while rendering a screen. The key of the boundary is the screen, so
// another screen starts clean.
class ScreenBoundary extends Component<{ children: ReactNode }, { error: string | null }> {
  state: { error: string | null } = { error: null };

  static getDerivedStateFromError(error: unknown) {
    return { error: errorText(error) };
  }

  render() {
    if (this.state.error === null) return this.props.children;
    return (
      <>
        <TopBar crumbs={[{ label: "Artifacts", href: listPath() }]} />
        <p className="content error" role="alert">
          Error: {this.state.error}
        </p>
      </>
    );
  }
}
