#!/usr/bin/env python3
"""Spike #169 analysis. Produces the numbers in FINDINGS.md.

The key discipline here: a call that never returned parseable output is a
DELIVERY failure, not a token-fidelity failure. Blending the two would let a
broken endpoint masquerade as a model with bad token discipline. Delivery is
reported first, and the three checks are then measured only over delivered
responses.
"""
import json
import re
import sys
from collections import Counter, defaultdict
from math import comb

RESULTS = "scripts/spike169/results"


def load(path):
    with open(path) as f:
        return json.load(f)


def delivered(rec):
    """True when the provider returned something the checks can actually read."""
    c = rec.get("call")
    if not c or c.get("error"):
        return False
    if not rec.get("output"):
        return False
    if re.fullmatch(r"\{\s*", c.get("content") or ""):
        return False
    return True


def failure_mode(rec):
    c = rec.get("call")
    if not c:
        return "no_call"
    if c.get("error"):
        return "api_429" if "429" in c["error"] else "api_error"
    if re.fullmatch(r"\{\s*", c.get("content") or ""):
        return "degenerate_brace_whitespace"
    if not c.get("strict_honoured"):
        return "nonschema_other"
    return "ok"


def summarize(records, label):
    by = defaultdict(list)
    for r in records:
        by[(r["model"], r["pin"], r["lang"])].append(r)

    print(f"\n### {label}\n")
    hdr = f"{'candidate':<42} {'lang':<4} {'deliv':>9} {'tokenX':>11} {'glossX':>9} {'regX':>7} {'tok/s':>7} {'served':>12}"
    print(hdr)
    print("-" * len(hdr))
    out = {}
    for (model, pin, lang), rs in sorted(by.items()):
        n = len(rs)
        dl = [r for r in rs if delivered(r)]
        tokbad = sum(1 for r in dl if not r["token_check"]["ok"])
        gapp = sum(len(r["glossary_check"].get("applicable") or []) for r in dl)
        gbad = sum(len(r["glossary_check"].get("violations") or []) for r in dl)
        reg = sum(len(r["register_check"].get("hits") or []) for r in dl)
        regfp = sum(len(r["register_check"].get("suspected_false_positives") or []) for r in dl)
        tps = sorted(r["call"]["tokens_per_second"] for r in dl if r["call"]["tokens_per_second"] > 0)
        served = Counter(r["call"]["served_by"] for r in dl if r["call"].get("served_by"))
        med = tps[len(tps) // 2] if tps else 0
        short = model.split("/")[-1]
        print(f"{short:<42} {lang:<4} {f'{len(dl)}/{n}':>9} "
              f"{f'{tokbad}/{len(dl)}' if dl else 'n/a':>11} "
              f"{f'{gbad}/{gapp}':>9} {f'{reg}+{regfp}q':>7} {med:>7.1f} "
              f"{(served.most_common(1)[0][0] if served else '-'):>12}")
        out[(model, lang)] = dict(n=n, delivered=len(dl), tokbad=tokbad, gapp=gapp,
                                  gbad=gbad, reg=reg, regfp=regfp, med_tps=med,
                                  served=dict(served),
                                  cost=sum(r["call"]["cost"] for r in rs if r.get("call")))
    return out


def modes(records, label):
    print(f"\n### {label} — delivery / failure modes (per 100 calls)\n")
    by = defaultdict(Counter)
    for r in records:
        by[r["model"]][failure_mode(r)] += 1
    for model, c in sorted(by.items()):
        total = sum(c.values())
        parts = ", ".join(f"{k} {v}" for k, v in c.most_common())
        print(f"  {model.split('/')[-1]:<42} n={total:<4} {parts}")


def fisher_ish(a, n1, b, n2):
    """Two-sided Fisher exact test. Small n, so exact beats an approximation."""
    c, d = n1 - a, n2 - b
    total = n1 + n2
    krow = a + b

    def p(x):
        return comb(n1, x) * comb(n2, krow - x) / comb(total, krow)

    obs = p(a)
    lo = max(0, krow - n2)
    hi = min(n1, krow)
    return sum(p(x) for x in range(lo, hi + 1) if p(x) <= obs + 1e-12)


def main():
    ver = sys.argv[1] if len(sys.argv) > 1 else "v2"
    print(f"# Spike #169 analysis — prompt {ver}")
    p1 = load(f"{RESULTS}/phase1-shapeA-{ver}.json")
    modes(p1, "Phase 1 (shape A)")
    summarize(p1, "Phase 1 — shape A, tokenize-everything (adopted)")

    try:
        p2 = load(f"{RESULTS}/phase2-shapeB-{ver}.json")
    except FileNotFoundError:
        return
    summarize(p2, "Phase 2 — shape B, inline-only-plus-array (challenger)")

    # ── #147 §8 trigger ───────────────────────────────────────────────────
    print("\n### #147 §8 trigger — shape A vs shape B\n")
    models = sorted({r["model"] for r in p2})
    for win in models:
        a = [r for r in p1 if r["model"] == win and delivered(r)]
        b = [r for r in p2 if r["model"] == win and delivered(r)]
        if not a or not b:
            continue
        abad = sum(1 for r in a if not r["token_check"]["ok"])
        bbad = sum(1 for r in b if not r["token_check"]["ok"])
        pval = fisher_ish(abad, len(a), bbad, len(b))
        verdict = ("NOT materially worse -> trigger stays UNPULLED"
                   if pval > 0.05 else "materially worse -> trigger FIRES")
        print(f"  {win}")
        print(f"    shape A (tokenize-everything, adopted): {abad}/{len(a)} slots with token violations")
        print(f"    shape B (inline-only-plus-array):       {bbad}/{len(b)} slots with token violations")
        print(f"    Fisher exact two-sided p = {pval:.3f} -> shape A is {verdict}")
        if abad:
            print("    shape A violating:", sorted(r["slot_id"] + "/" + r["lang"] for r in a if not r["token_check"]["ok"]))
        if bbad:
            print("    shape B violating:", sorted(r["slot_id"] + "/" + r["lang"] for r in b if not r["token_check"]["ok"]))
        print()

    # ── total spend ───────────────────────────────────────────────────────
    cost = sum(r["call"]["cost"] for r in p1 + p2 if r.get("call"))
    print(f"\n### spend\n\n  phase 1 + phase 2 metered cost: ${cost:.4f}")


if __name__ == "__main__":
    sys.exit(main())
