// Money in the browser is integer minor units (paise/cents) only; no float
// arithmetic on amounts. The backend serialises totals as JSON numbers with
// two decimals and compares them exactly.

// toCents converts a backend total (number or numeric string) to integer cents.
export function toCents(v) {
  const s = typeof v === "number" ? v.toFixed(2) : String(v).trim();
  const m = /^(-?)(\d+)(?:\.(\d{1,2}))?$/.exec(s);
  if (!m) throw new Error(`not a 2-decimal amount: ${v}`);
  const cents = Number(m[2]) * 100 + Number((m[3] || "0").padEnd(2, "0"));
  return m[1] ? -cents : cents;
}

// toWire renders integer cents as the JSON number the API expects (e.g. 499.5).
export function toWire(cents) {
  if (!Number.isInteger(cents)) throw new Error("cents must be an integer");
  return Number(`${Math.trunc(cents / 100)}.${String(Math.abs(cents % 100)).padStart(2, "0")}`);
}

export function sumCents(lines) {
  return lines.reduce((acc, l) => acc + l.priceCents * l.qty, 0);
}

// The backend's currency is an opaque unit; the demo catalogue prices in INR,
// so amounts are displayed as rupees.
const fmt = new Intl.NumberFormat("en-IN", { style: "currency", currency: "INR", minimumFractionDigits: 2 });
export function formatCents(cents) {
  return fmt.format(cents / 100);
}

export function formatTotal(v) {
  try {
    return formatCents(toCents(v));
  } catch {
    return String(v);
  }
}
