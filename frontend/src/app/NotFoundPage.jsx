import { Link } from "react-router";

export function NotFoundPage() {
  return (
    <section className="mx-auto max-w-lg py-16 text-center">
      <p className="eyebrow">404</p>
      <h1 className="display mt-2 text-3xl">There's nothing on this page</h1>
      <p className="mt-3 text-muted">The link may be mistyped, or the page may have moved.</p>
      <Link to="/" className="btn btn-primary mt-6">Back to start</Link>
    </section>
  );
}
