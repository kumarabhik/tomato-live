# Independent research references

This file records the source-level research performed by Codex batch 08. It is
not a production dependency decision. Exact revisions, license obligations and
the distinction between code reuse and algorithm reference are recorded in
`artifacts/codex/batch-08/CODEX-73-84-REPORT.md`.

## Sources

- FoodMatch: https://github.com/idea-iitd/FoodMatch at
  `3270e0319e88c88134f9bb0100c41a024c2345ad`; paper:
  https://arxiv.org/abs/2008.12905. No root license was found in the checkout;
  do not copy source without permission.
- OR-Tools: https://github.com/google/or-tools at
  `2c61db315f4f5ad2ac2aed73abc1daabedfdedaf`; Apache-2.0.
- VROOM: https://github.com/VROOM-Project/vroom at
  `3408457e6aab65448edfe74ee575255279869401`; BSD-2-Clause. Existing
  `spikes/vroom/batch07` is the only Tomato reuse and remains isolated.
- MDRP library: https://github.com/grubhub/mdrplib at
  `a3eca9c56fb70e2bf10768f45c99020a6b8b8e84`; public instances and evaluator;
  confirm data terms before redistribution.
- MDRP simulator: https://github.com/sebastian-quintero/mdrp-sim at
  `94656681006f7bbc32b2f1970e288944c52d308a`; reference simulator only.
- Rust VRP: https://github.com/reinterpretcat/vrp at
  `e49bee0eccb9d732d0e020d7f9bbbb378e2de2bc`; no Tomato integration.
- jsprit: https://github.com/graphhopper/jsprit at
  `da13281b178f0c3c128763a718d87674db53fd6a`; Apache-2.0 core with NOTICE and
  dependency obligations.
- Traccar: https://github.com/traccar/traccar at
  `fa9e6b2b173216882dda9a062cc4447c8bae5b30`; Apache-2.0 reference code.
- Fleet-Ops: https://github.com/fleetbase/fleetops at
  `dc21be29038f15722169a57e8e131cff450d992e`; AGPL-3.0-or-later, no direct
  source incorporation recommended.
- LaDe code: https://github.com/wenhaomin/LaDe at
  `4d64660aa0c49c7dc9cf627411743faac7753e6f`; parcel-delivery research code.
- LaDe dataset: https://huggingface.co/datasets/Cainiao-AI/LaDe; dataset card
  reports an Apache-2.0 label but also requires reading its dataset terms before
  use. It is parcel delivery, not Tomato food-delivery traffic.

