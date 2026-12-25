"""AI batch 1 compose validation (re-check of PUB-08/PUB-09 requirements).

Extracts the A2 (prod.env), B2 (demo.env) and C2 (deploy/ai.env, GroqCloud)
steps from docs/DEPLOY_RUNBOOK.md, runs them in a scratch copy of deploy/
with test host names and a canary key, and renders the real compose files
with `docker compose config`. Nothing is started. Only non-secret values are
printed. Usage: python -I compose_check.py <repo_root> <scratch_dir>"""
import json, os, pathlib, re, shutil, subprocess, sys

repo, scratch = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])
CANARY = "gsk_canary_not_a_real_key_0123456789abcd"
rb = (repo / "docs/DEPLOY_RUNBOOK.md").read_text(encoding="utf-8")

def heredoc(target):
    m = re.search(r"cat > deploy/" + re.escape(target) + r" <<EOF\n(.*?)\nEOF\n", rb, re.S)
    assert m, target
    return m.group(1)

def render(body):
    body = body.replace("<eval-host>", "eval.example.test").replace("<demo-host>", "demo.example.test").replace("<tag>", "ai-b1")
    body = re.sub(r"<the brief's published test secret[^>]*>", "whsec_aiopen_r2_test", body)
    # Expand $(openssl rand -hex 32) like the shell would.
    return re.sub(r"\$\(openssl rand -hex 32\)", lambda _: os.urandom(32).hex(), body)

groq = re.search(r"printf '(SUPPORT_PROVIDER=groq\\nGROQ_API_KEY=%s\\n)' \"\$K\" > deploy/ai.env", rb)
assert groq, "C2 GroqCloud step missing from the runbook"
ai_env = groq.group(1).replace("\\n", "\n").replace("%s", CANARY)

if scratch.exists():
    shutil.rmtree(scratch)
shutil.copytree(repo / "deploy", scratch / "deploy")
d = scratch / "deploy"
(d / "prod.env").write_text(render(heredoc("prod.env")) + "\n", encoding="utf-8")
(d / "demo.env").write_text(render(heredoc("demo.env")) + "\n", encoding="utf-8")
(d / "ai.env").write_text(ai_env, encoding="utf-8")
(d / "ai120.env").write_text(ai_env + "SUPPORT_MODEL=openai/gpt-oss-120b\n", encoding="utf-8")

SHOW = ["EVAL_MODE", "SUPPORT_PROVIDER", "SUPPORT_MODEL", "SUPPORT_TIMEOUT_MS", "FEATURE_RATE_LIMIT", "OFFER_TTL_SECONDS", "RIDER_OFFLINE_SECONDS"]
ok = True
def check(label, files, envs, profiles, want_provider, want_model, want_key):
    global ok
    cmd = ["docker", "compose"]
    for f in files: cmd += ["-f", str(d / f)]
    for e in envs: cmd += ["--env-file", str(d / e)]
    for p in profiles: cmd += ["--profile", p]
    r = subprocess.run(cmd + ["config", "--format", "json"], capture_output=True, text=True, cwd=d)
    print(f"## {label}")
    if r.returncode != 0:
        print("compose config FAILED:", r.stderr.strip()[:400]); ok = False; return
    cfg = json.loads(r.stdout)
    for svc in ("api", "worker"):
        env = cfg["services"][svc].get("environment", {})
        shown = " ".join(f"{k}={env.get(k)}" for k in SHOW if k in env)
        key = env.get("GROQ_API_KEY") or ""
        akey = env.get("ANTHROPIC_API_KEY") or ""
        base = sorted(k for k in env if k.endswith("_BASE_URL") and k != "DATABASE_URL")
        print(f"{svc} env: {shown}")
        print(f"{svc} GROQ_API_KEY: {'set (%d chars, value not printed)' % len(key) if key else 'empty'}; ANTHROPIC_API_KEY: {'set' if akey else 'empty'}; *_BASE_URL vars: {base or 'none'}")
        if svc == "worker":  # the worker never calls a model: no provider, no keys
            good = env.get("SUPPORT_PROVIDER") == "none" and not key and not akey and not base
        else:
            good = env.get("SUPPORT_PROVIDER") == want_provider and (env.get("SUPPORT_MODEL") or "") == want_model and (key == CANARY) == want_key and not base
        if not good:
            ok = False; print(f"  UNEXPECTED for {svc}: want provider={want_provider} model={want_model!r} key={want_key}")
    ports = sorted({str(p.get("published")) for s in cfg["services"].values() for p in s.get("ports", [])})
    print("published ports:", ports)
    if ports != ["443", "80"]:
        ok = False; print("  UNEXPECTED published ports")
    # Top-level x-* extension blocks are compose's own resolved anchors, not
    # containers; only services matter. The canary must be in api env only.
    leaks = [n for n, s in cfg["services"].items() if n != "api" and CANARY in json.dumps(s)]
    if leaks:
        ok = False; print("  canary reaches non-api services:", leaks)

prod, demo = ["compose.prod.yaml"], ["compose.prod.yaml", "compose.demo.yaml"]
check("A: evaluator profile, prod.env only (default must stay none)", prod, ["prod.env"], [], "none", "", False)
check("A + ai.env (GroqCloud, default model)", prod, ["prod.env", "ai.env"], [], "groq", "", True)
check("A + ai.env (GroqCloud, openai/gpt-oss-120b)", prod, ["prod.env", "ai120.env"], [], "groq", "openai/gpt-oss-120b", True)
check("B: demo overlay + demo.env, --profile vroom --profile metrics", demo, ["demo.env"], ["vroom", "metrics"], "none", "", False)
check("B + ai.env (GroqCloud)", demo, ["demo.env", "ai.env"], ["vroom", "metrics"], "groq", "", True)
print("RESULT:", "PASS" if ok else "FAIL")
print("note: an empty SUPPORT_MODEL resolves in config to the provider default (none/anthropic: claude-opus-5-5; groq: openai/gpt-oss-20b), see internal/config TestSupportModelDefaults")
sys.exit(0 if ok else 1)
