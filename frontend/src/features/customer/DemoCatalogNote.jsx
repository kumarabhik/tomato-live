import { DemoFlag } from "../../components/ui.jsx";

export function DemoCatalogNote() {
  return (
    <p className="flex flex-wrap items-center gap-2 text-sm text-muted">
      <DemoFlag>Demo catalogue</DemoFlag>
      The backend has no menu API, so these kitchens and menus are demo content. Your orders are real.
    </p>
  );
}
