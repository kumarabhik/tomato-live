# Project licence proposal: MIT (PUB-05)

**Status: proposal, subject to the owner's explicit approval.** No `LICENSE` file has been added to the repository root. The proposed text is [`LICENSE.MIT.proposed`](LICENSE.MIT.proposed). Two placeholders are open:
- the copyright holder (the owner's legal name or organisation);
- whether the year is 2026.

## Dependency compatibility (evidence: `gate/07-license-compatibility.txt`)

An MIT project may use, link and ship permissively licensed components as long as their notices are kept. The repository already keeps them: `THIRD_PARTY_NOTICES.md` and `LICENSES/third-party/`, both copied into the container image under `/licenses/`.

| Component group | Licences found | Compatible with an MIT project licence |
|---|---|---|
| Go modules linked into the binary (50 modules, all listed in the notices) | MIT, BSD-2/3-Clause, Apache-2.0 (Prometheus client with its NOTICE; Anthropic SDK v2; OpenTelemetry; h3-go) | yes. Apache-2.0 needs its licence and NOTICE kept, which the notices and image already do |
| Frontend runtime bundle (62 packages including transitive) | 43 MIT, 9 ISC, 3 BSD-3, 2 BSD-2, 1 Apache-2.0, 1 0BSD, 1 MIT-or-Apache-2.0, 2 OFL-1.1 | yes |
| Fonts (Inter, Fraunces, bundled in the build) | SIL OFL 1.1 | yes, as separate font files under their own licence (stated in the scope note) |
| Frontend dev tools (Vite, Vitest, Playwright, Tailwind, Testing Library) | MIT, Apache-2.0 | yes (not shipped) |
| Food photos `frontend/public/photos/*.webp` | Unsplash License | **not MIT**. They stay under the Unsplash License, are excluded in the scope note, and are credited in `frontend/public/photos/CREDITS.md`. The Unsplash License allows use and redistribution in a project, but not selling the photos unaltered or building a competing photo service |
| Runtime services (not linked, not distributed): PostgreSQL, Redis 7.4.2, Caddy, VROOM, OSRM, Prometheus, k6 | PostgreSQL License; Redis 7.4 RSALv2/SSPLv1; Apache-2.0; BSD-2; AGPL-3.0 (k6, development only) | no effect on the project licence. They run as separate, unmodified containers pulled from their own registries. Redis 7.4's RSALv2 forbids offering Redis itself as a managed service, which this project does not do |
| Architectural references (Fleetbase AGPL-3.0, FoodMatch with no licence, Traccar, others) | — | no effect: no code was copied (`THIRD_PARTY_NOTICES.md` "Architectural references") |
| LaDe dataset | Apache-2.0 (dataset card), research use | not distributed. Only derived metrics are in `artifacts/P5/batch-09` |

No copyleft code is linked or bundled. No component blocks MIT.

## Changes to make once the owner approves (not made yet)

1. Copy `LICENSE.MIT.proposed` to `/LICENSE`, filling the copyright holder.
2. `Dockerfile`: add `COPY --from=build /src/LICENSE /licenses/LICENSE`.
3. `THIRD_PARTY_NOTICES.md` line 7: replace "The project's own license has not been selected yet" with "Tomato Live is MIT-licensed (see LICENSE); this file covers third-party code".
4. `README.md` "Known limitations": replace "No project licence chosen yet" with a Licence section that points to `LICENSE` and states the photo exception.
5. `frontend/package.json`: add `"license": "MIT"` (keep `"private": true`, so it is never published to npm).
6. `docs/DEPLOYMENT.md` O9 and `docs/SUBMISSION_CHECKLIST.md`: mark the licence as decided.
