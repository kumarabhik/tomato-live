// Operations F1: look up any order by id (admins may read and track every
// order). The full control tower is planned for F2; the backend has no
// admin order-list endpoint, which the page states rather than faking a list.
import { useState } from "react";
import { useNavigate } from "react-router";
import { Search } from "lucide-react";
import { PageHeader } from "../../components/ui.jsx";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function OpsLookupPage() {
  const [id, setId] = useState("");
  const [touched, setTouched] = useState(false);
  const navigate = useNavigate();
  const ok = UUID.test(id.trim());

  return (
    <section className="mx-auto grid max-w-2xl gap-6">
      <PageHeader eyebrow="Operations" title="Order lookup" />
      <p className="text-muted">
        Open any order with its id to see its full record, payment state and live tracking. The control tower with live
        queues and maps is planned for frontend batch F2.
      </p>
      <form
        className="card grid gap-3 p-5"
        onSubmit={(e) => {
          e.preventDefault();
          setTouched(true);
          if (ok) navigate(`/ops/orders/${id.trim().toLowerCase()}`);
        }}
      >
        <label className="field">
          <span>Order id</span>
          <input
            className="input font-mono"
            placeholder="00000000-0000-0000-0000-000000000000"
            value={id}
            onChange={(e) => setId(e.target.value)}
            aria-invalid={touched && !ok}
            aria-describedby="id-help"
            spellCheck="false"
            autoComplete="off"
          />
        </label>
        <p id="id-help" className={`text-xs ${touched && !ok ? "text-tomato-strong" : "text-muted"}`}>
          {touched && !ok ? "Enter a full order id (a UUID)." : "Order ids are UUIDs, as returned by POST /api/orders."}
        </p>
        <button type="submit" className="btn btn-dark w-fit">
          <Search className="size-4" aria-hidden="true" /> Open order
        </button>
      </form>
      <p className="rounded-xl border border-line bg-surface-2 p-4 text-sm text-muted">
        There's no list of all orders because the backend has no admin order-list endpoint. Adding one needs agreement with
        the backend owners (see FRONTEND_COVERAGE.md).
      </p>
    </section>
  );
}
