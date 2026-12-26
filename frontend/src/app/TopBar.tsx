// The sticky top bar: breadcrumb on the left, the screen's actions on the right.

import { Fragment, type ReactNode } from "react";

export interface Crumb {
  label: string;
  /** Where a previous item leads; the last item is not a link. */
  href?: string;
}

export function TopBar({ crumbs, actions }: { crumbs: Crumb[]; actions?: ReactNode }) {
  return (
    <header className="topbar">
      <div className="topbar-title">
        <nav className="breadcrumb" aria-label="Breadcrumb">
          {crumbs.map((crumb, i) => (
            <Fragment key={i}>
              {i > 0 && (
                <span className="crumb-separator" aria-hidden="true">
                  ›
                </span>
              )}
              {crumb.href !== undefined ? (
                <a className="crumb" href={crumb.href}>
                  {crumb.label}
                </a>
              ) : (
                <span className={i === crumbs.length - 1 ? "crumb crumb-current" : "crumb"}>{crumb.label}</span>
              )}
            </Fragment>
          ))}
        </nav>
      </div>
      <div className="topbar-actions">{actions}</div>
    </header>
  );
}
