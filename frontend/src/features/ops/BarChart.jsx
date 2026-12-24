// Single-series horizontal bar chart (SVG). One hue (sequential blue 500
// light / 400 dark), 4px rounded data ends, values printed in text ink beside
// each bar, a hover title per bar, and the same numbers in a table for screen
// readers. Used only for counts the server measured; empty data shows a note.
export function BarChart({ rows, label, unit = "", empty = "No data in this window." }) {
  const data = rows.filter((r) => r.value != null);
  if (!data.length) return <p className="text-sm text-muted">{empty}</p>;
  const max = Math.max(...data.map((r) => r.value), 1);
  const rowH = 28;
  return (
    <figure className="grid gap-2">
      <svg viewBox={`0 0 400 ${data.length * rowH}`} className="w-full max-w-[560px]" role="img" aria-label={label}>
        {data.map((r, i) => {
          const w = Math.max(r.value > 0 ? 4 : 0, (r.value / max) * 160);
          const short = r.label.length > 30 ? `${r.label.slice(0, 29)}…` : r.label;
          return (
            <g key={r.label} transform={`translate(0 ${i * rowH})`}>
              <title>{`${r.label}: ${r.value}${unit}`}</title>
              <rect x="0" y="0" width="400" height={rowH} fill="transparent" />
              <text x="0" y={rowH / 2 + 4} className="fill-[var(--muted)]" fontSize="11">{short}</text>
              <rect x="190" y="7" width={w} height={rowH - 14} rx="4" className="fill-[#2370cd] dark:fill-[#338ced]" />
              <text x={194 + w} y={rowH / 2 + 4} className="fill-[var(--ink)]" fontSize="12" fontWeight="600">{r.value}{unit}</text>
            </g>
          );
        })}
      </svg>
      {/* A table ignores width:1px, so the clipping box is a wrapper div. */}
      <div className="sr-only">
        <table>
          <caption>{label}</caption>
          <tbody>
            {data.map((r) => (
              <tr key={r.label}><th scope="row">{r.label}</th><td>{r.value}{unit}</td></tr>
            ))}
          </tbody>
        </table>
      </div>
    </figure>
  );
}
