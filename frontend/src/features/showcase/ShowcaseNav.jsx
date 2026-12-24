// Sub-navigation for the public showcase. Plain links (keyboard and screen
// reader friendly); the current page is marked with aria-current.
import { NavLink } from "react-router";

export const SHOWCASE_LINKS = [
  { to: "/showcase", label: "Overview", end: true },
  { to: "/showcase/journey", label: "Guided journey" },
  { to: "/showcase/scenarios", label: "Scenarios" },
  { to: "/showcase/engineering", label: "Engineering evidence" },
  { to: "/showcase/research", label: "Research & OSS" },
];

export function ShowcaseNav() {
  return (
    <nav aria-label="Showcase" className="-mx-1 flex gap-1 overflow-x-auto pb-1">
      {SHOWCASE_LINKS.map((l) => (
        <NavLink
          key={l.to}
          to={l.to}
          end={l.end}
          className={({ isActive }) =>
            `shrink-0 rounded-full px-3 py-1.5 text-sm font-medium ${isActive ? "bg-ink text-bg" : "text-muted hover:bg-surface-2 hover:text-ink"}`
          }
        >
          {l.label}
        </NavLink>
      ))}
    </nav>
  );
}
