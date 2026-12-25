"""AI batch 2 negative control: revert one batch-2 fix (or disable one
pre-existing grounding guard) at a time in a scratch export, run the support
and groq unit tests, expect failure, restore. Usage:
python -I negative_control.py <export_root>"""
import pathlib, re, subprocess, sys

root = pathlib.Path(sys.argv[1])
SUP = "internal/application/support/"

MUTANTS = [
    ("evidence cites get_tracking even when it never ran", SUP + "compose.go",
     "if !b.done[ToolGetTracking] {\n\t\t\tsrc = ToolClassifyDelay", "if false {\n\t\t\tsrc = ToolClassifyDelay"),
    ("payment/refund status never stated", SUP + "compose.go",
     "func paymentSentence(pay string) string {\n\tswitch", "func paymentSentence(pay string) string {\n\treturn \"\"\n\tswitch"),
    ("pending refund premise accepted as completed", SUP + "compose.go",
     "\t\t\tcase order.PaymentRefundPending:\n\t\t\t\tout = append(out, \"Our records show the refund is still pending, not completed.\")\n",
     "\t\t\tcase order.PaymentRefundPending:\n"),
    ("unverifiable_claims may be null", SUP + "compose.go",
     "if claims == nil {\n\t\tclaims = []Claim{}", "if false {\n\t\tclaims = []Claim{}"),
    ("raw question sent to the provider", SUP + "support.go",
     "Question: MinimizeForProvider(q)", "Question: q"),
    ("question minimizer disabled", SUP + "support.go",
     "func MinimizeForProvider(q string) string {", "func MinimizeForProvider(q string) string {\n\treturn q"),
    ("free-text timeline details forwarded to the model", SUP + "support.go",
     '"events": modelSafeTimeline(b.timeline)', '"events": b.timeline'),
    ("revalidation skipped (pre-existing guard)", SUP + "support.go",
     "if b.snap == nil || v.Version == b.snap.Order.Version {", "if true || b.snap == nil || v.Version == b.snap.Order.Version {"),
    ("refund-status questions treated as refund requests", SUP + "support.go",
     'case has("refund complete",', 'case false && has("refund complete",'),
    ("'mark my order delivered' not an action", SUP + "support.go",
     '"mark my order", ', ''),
    ("'where is my rider' gets no location", SUP + "support.go",
     'case has("where is my rider",', 'case false && has("where is my rider",'),
    ("'collected' questions answered as assignment only", SUP + "support.go",
     'case has("collected",', 'case false && has("collected",'),
    ("'estimated arrival' not an ETA question", SUP + "support.go",
     '"arrival", "estimated", ', ''),
    ("'is delivered' premise not detected", SUP + "support.go",
     '"is delivered", "it\'s delivered", "been delivered"', '"x-never-matches"'),
    ("server claim check dropped when the model answers (pre-existing guard)", SUP + "support.go",
     "claims = mergeClaims(claims, pr.Claims)", "claims = pr.Claims"),
]

PKGS = ["./internal/application/support/", "./internal/infrastructure/groq/"]
killed = 0
for name, rel, old, new in MUTANTS:
    f = root / rel
    orig = f.read_text(encoding="utf-8")
    if orig.count(old) != 1:
        print(f"ERROR  {name}: anchor found {orig.count(old)} times")
        continue
    f.write_text(orig.replace(old, new, 1), encoding="utf-8")
    try:
        r = subprocess.run(["go", "test", "-count=1"] + PKGS, cwd=root, capture_output=True, text=True, encoding="utf-8", errors="replace")
    finally:
        f.write_text(orig, encoding="utf-8")
    out = r.stdout + r.stderr
    failing = sorted(set(re.findall(r"--- FAIL: (\S+)", out)))
    if r.returncode != 0 and failing:
        killed += 1
        print(f"KILLED {name}: {', '.join(failing[:6])}")
    elif r.returncode != 0:
        print(f"INVALID {name}: build failure, not a test kill\n{out[-600:]}")
    else:
        print(f"SURVIVED {name}")
print(f"\n{killed}/{len(MUTANTS)} mutants killed")
