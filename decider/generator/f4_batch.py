"""Batch runner: sampler -> renderer -> oracle round-trip filter -> writer+report.

Usage: python3 f4_batch.py --out . --seed 20261201 --n 200
Writes packets/, ground-truth.jsonl, BATCH-REPORT.md under --out.
"""
import argparse
import collections
import datetime
import json
import os
import random
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import form4_oracle
import f4_renderer
import f4_sampler

LARGE_PLAN = {"SIGNAL_P_CLUSTER": 6, "SIGNAL_S_CLUSTER": 7,
              "SIGNAL_SINGLE": 5, "SIGNAL_CLUSTER_5_10": 7,
              "PLAN_10B51": 8, "ESPP": 4, "MECHANICS": 10,
              "SMALL": 5, "J_ONLY": 0, "ON_LINE": 8, "BOUNDARY": 0}
NETTING_PLAN = {"SIGNAL_S_CLUSTER": 3, "PLAN_10B51": 5, "SMALL": 5,
                "ON_LINE": 5}


def expected_aggregates(spec):
    """Mirror of the oracle's _aggregates over sampled rows (pre-render)."""
    rows = spec["rows"]
    disc = [r for r in rows if r["table"] == "I"
            and r["code"] in ("P", "S")]
    m_acq = {}
    for r in rows:
        if r["table"] == "I" and r["code"] == "M" and r["ad"] == "A":
            m_acq[r["title"]] = m_acq.get(r["title"], 0) + r["shares"]
    disc_sh = 0
    for r in disc:
        sh = r["shares"]
        if r["code"] == "S" and r["ad"] == "D":
            cover = min(sh, m_acq.get(r["title"], 0))
            m_acq[r["title"]] = m_acq.get(r["title"], 0) - cover
            sh -= cover
        disc_sh += sh
    base = 0.0
    for title in {r["title"] for r in disc}:
        owned = [r["owned_after"] for r in rows
                 if r["table"] == "I" and r["title"] == title
                 and r["owned_after"] is not None]
        held = [h["shares"] for h in spec["holdings"] if h["title"] == title]
        post = max(owned + held) if (owned or held) else 0.0
        disposed = sum(r["shares"] for r in rows
                       if r["title"] == title and r["ad"] == "D")
        base += post + (disposed if post else 0.0)
    pct = (disc_sh / base) if base > 0 else None
    return disc_sh, base, pct


def filter_packet(text, spec):
    """Round-trip filter. Returns (ok, parsed, verdict, why, causes)."""
    parsed = form4_oracle.parse_packet(text)
    causes = []
    exp_codes = sorted(r["code"] for r in spec["rows"])
    if parsed["n_txns"] != len(spec["rows"]):
        causes.append("n_txns: got %d want %d"
                      % (parsed["n_txns"], len(spec["rows"])))
    if parsed["codes"] != exp_codes:
        causes.append("codes: got %s want %s" % (parsed["codes"], exp_codes))
    claim = {"codes": exp_codes,
             "plan_based": spec["plan_type"] is not None,
             "disc_shares": spec["disc_expected"],
             "clustered": spec["clustered_expected"]}
    for f in form4_oracle.check_claim(parsed, claim):
        causes.append(f)
    if not parsed["parse_ok"]:
        causes.append("parse_ok: False")
    if not parsed["amounts_complete"]:
        causes.append("amounts_complete: False")
    exp_disc, exp_base, exp_pct = expected_aggregates(spec)
    got_base = parsed["holdings_base"]
    if abs(got_base - exp_base) > max(1.0, 0.01 * max(1.0, exp_base)):
        causes.append("holdings_base: got %s want %s" % (got_base, exp_base))
    got_pct, want_pct = parsed["disc_pct"], exp_pct
    if (got_pct is None) != (want_pct is None):
        causes.append("disc_pct: got %s want %s" % (got_pct, want_pct))
    elif got_pct is not None and abs(got_pct - want_pct) > 0.0005:
        causes.append("disc_pct: got %s want %s" % (got_pct, want_pct))
    verdict, why = form4_oracle.rule_verdict(parsed)
    return (not causes), parsed, verdict, why, causes


def plan_slots(seed, n):
    rng = random.Random(seed + 999)
    slots = []
    counters = collections.Counter()
    for sid in f4_sampler.scenario_list(n):
        counters[sid] += 1
        # 1-based position within this scenario's per-cycle quota, so the
        # 200-slot cycle (incl. LARGE/NETTING quotas and boundary bands)
        # repeats identically for any n.
        per_cycle = f4_sampler.scenario_count(sid)
        idx = (counters[sid] - 1) % per_cycle + 1
        large = idx <= LARGE_PLAN.get(sid, 0)
        netting = idx <= NETTING_PLAN.get(sid, 0)
        b_idx = None
        if sid == "BOUNDARY":
            b_idx = ((counters[sid] - 1)
                     % len(f4_sampler.BOUNDARY_BANDS))
        slots.append({"sid": sid, "large": large, "netting": netting,
                      "b_idx": b_idx})
    rng.shuffle(slots)
    return slots


def target_text(accession, parsed, verdict, why):
    lines = ["%s | %s | %s" % (t["date"], t["code"],
                               int(t["shares"]) if t["shares"] == int(t["shares"])
                               else t["shares"])
             for t in parsed["txns"]]
    arm = {"accession": accession, "verdict": verdict,
           "codes": parsed["codes"],
           "plan_based": parsed["plan_mechanics"],
           "disc_shares": parsed["disc_shares"],
           "clustered": parsed["clustered"], "basis": why}
    return "\n".join(lines + [json.dumps(arm, sort_keys=True)])


def _hist_bin(n):
    if n == 1:
        return "1"
    if n <= 4:
        return "2-4"
    if n <= 9:
        return "5-9"
    if n <= 14:
        return "10-14"
    if n <= 20:
        return "15-20"
    if n <= 30:
        return "21-30"
    return "31-40"


def run(seed, outdir, n):
    ctx = f4_sampler.make_ctx(seed, n)
    tickers = set()
    slots = plan_slots(seed, n)[:n]
    pkt_dir = os.path.join(outdir, "packets")
    os.makedirs(pkt_dir, exist_ok=True)
    accepted, discards = [], collections.Counter()
    discard_examples = {}
    attempts = 0
    for i, slot in enumerate(slots):
        ok = False
        for _try in range(25):
            attempts += 1
            spec = f4_sampler.sample_packet(
                slot["sid"], ctx, large=slot["large"],
                netting=slot["netting"], boundary_idx=slot["b_idx"],
                tickers=tickers)
            text = f4_renderer.render(spec)
            passed, parsed, verdict, why, causes = filter_packet(text, spec)
            if passed:
                spec["verdict"], spec["why"], spec["parsed"] = verdict, why, parsed
                spec["text"] = text
                accepted.append(spec)
                ok = True
                break
            for c in causes:
                key = c.split(":")[0]
                discards[key] += 1
                discard_examples.setdefault(key, c)
        if not ok:
            raise RuntimeError("slot %s failed 25 attempts" % slot)
        if (i + 1) % 2500 == 0:
            print("progress: %d/%d accepted=%d discards=%d"
                  % (i + 1, len(slots), len(accepted),
                     sum(discards.values())), flush=True)
    # Write packets + ground truth.
    gt_path = os.path.join(outdir, "ground-truth.jsonl")
    with open(gt_path, "w") as gt:
        for spec in sorted(accepted, key=lambda s: s["accession"]):
            parsed = spec["parsed"]
            with open(os.path.join(pkt_dir, spec["accession"] + ".md"),
                      "w") as f:
                f.write(spec["text"])
            rec = {"accession": spec["accession"],
                   "issuer": spec["issuer"]["name"],
                   "insider": spec["insider"]["name"],
                   "ticker": spec["issuer"]["ticker"],
                   "codes": [t["code"] for t in parsed["txns"]],
                   "codes_sorted": parsed["codes"],
                   "disc_shares": parsed["disc_shares"],
                   "clustered": parsed["clustered"],
                   "plan_based": parsed["plan_mechanics"],
                   "holdings_base": parsed["holdings_base"],
                   "disc_pct": parsed["disc_pct"],
                   "verdict": spec["verdict"], "why": spec["why"],
                   "n_txns": parsed["n_txns"],
                   "n_table1": len(spec["rows_t1"]),
                   "n_table2": len(spec["rows_t2"]),
                   "n_holdings": len(spec["holdings"]),
                   "scenario": spec["scenario"], "knobs": spec["knobs"],
                   "target_text": target_text(
                       spec["accession"], parsed, spec["verdict"], spec["why"])}
            gt.write(json.dumps(rec, sort_keys=True) + "\n")
    report = make_report(seed, outdir, accepted, discards, discard_examples,
                         attempts)
    with open(os.path.join(outdir, "BATCH-REPORT.md"), "w") as f:
        f.write(report)
    return accepted, discards, report


def make_report(seed, outdir, accepted, discards, discard_examples, attempts):
    n = len(accepted)
    vmix = collections.Counter(s["verdict"] for s in accepted)
    hist = collections.Counter(_hist_bin(len(s["rows"])) for s in accepted)
    knobs = collections.Counter(k for s in accepted for k in s["knobs"])
    scen = collections.Counter(s["scenario"] for s in accepted)
    scen_v = collections.defaultdict(collections.Counter)
    for s in accepted:
        scen_v[s["scenario"]][s["verdict"]] += 1
    # Collision check vs sample real names/accessions.
    real = f4_sampler.REAL_NAMES
    collisions = []
    seen_acc = set()
    for s in accepted:
        for nm in (s["issuer"]["name"], s["insider"]["name"],
                   s["issuer"]["ticker"]):
            if nm.lower() in real:
                collisions.append(nm)
        if s["accession"] in f4_sampler.REAL_ACCESSIONS:
            collisions.append(s["accession"])
        if s["accession"] in seen_acc:
            collisions.append("dup:" + s["accession"])
        seen_acc.add(s["accession"])
    full = n >= 10000
    L = []
    if full:
        L.append("# Full batch report: synthetic Form 4 v2 (10,000 packets)")
    else:
        L.append("# Pilot batch report: synthetic Form 4 v1")
    L.append("")
    L.append("- Date (UTC): %s" % datetime.datetime.utcnow().isoformat() + "Z")
    L.append("- Master seed: %d" % seed)
    L.append("- Out dir: %s" % outdir)
    L.append("- Attempts: %d, accepted: %d" % (attempts, n))
    L.append("")
    L.append("## Discards by cause")
    L.append("")
    if discards:
        L.append("| cause | count | example |")
        L.append("|---|---|---|")
        for k in sorted(discards):
            L.append("| %s | %d | %s |" % (k, discards[k],
                                           discard_examples.get(k, "")))
    else:
        L.append("None: 0 discards (every rendered packet passed the "
                 "round-trip filter on first attempt).")
    L.append("")
    L.append("## Verdict mix (target ~35%% SIGNAL / 45%% NO SIGNAL / 20%% ABSTAIN)")
    L.append("")
    L.append("| verdict | count | pct |")
    L.append("|---|---|---|")
    for v in ("SIGNAL", "NO SIGNAL", "ABSTAIN"):
        L.append("| %s | %d | %.1f%% |" % (v, vmix[v], 100.0 * vmix[v] / n))
    L.append("")
    L.append("## Row-count histogram (transaction rows per packet)")
    L.append("")
    L.append("| rows | count |")
    L.append("|---|---|---|")
    for b in ("1", "2-4", "5-9", "10-14", "15-20", "21-30", "31-40"):
        L.append("| %s | %d |" % (b, hist[b]))
    L.append("")
    L.append("## Knob coverage (packets carrying each knob)")
    L.append("")
    L.append("| knob | count |")
    L.append("|---|---|---|")
    for k in sorted(knobs):
        L.append("| %s | %d |" % (k, knobs[k]))
    L.append("")
    L.append("## Scenarios x verdicts")
    L.append("")
    L.append("| scenario | n | SIGNAL | NO SIGNAL | ABSTAIN |")
    L.append("|---|---|---|---|---|")
    for s in sorted(scen):
        c = scen_v[s]
        L.append("| %s | %d | %d | %d | %d |"
                 % (s, scen[s], c["SIGNAL"], c["NO SIGNAL"], c["ABSTAIN"]))
    L.append("")
    L.append("## Collision check")
    L.append("")
    L.append("- Real sample names checked: %d" % len(real))
    L.append("- Fictional issuer/insider/ticker collisions: %d" % len(
        [c for c in collisions if not c.startswith("dup:")]))
    L.append("- Accession collisions/dups: %d" % len(
        [c for c in collisions if c.startswith("dup:") or "-" in c]))
    if collisions:
        L.append("- COLLISIONS: %s" % ", ".join(sorted(collisions)[:20]))
    else:
        L.append("- Result: PASS (fictional names and accessions only).")
    L.append("")
    L.append("## Repro")
    L.append("")
    L.append("    python3 f4_batch.py --out %s --seed %d --n %d"
             % (outdir, seed, n))
    L.append("")
    L.append("Files: packets/*.md, ground-truth.jsonl, BATCH-REPORT.md.")
    if full:
        L.append("Commit note: only ground-truth.jsonl, BATCH-REPORT.md, and "
                 "the generator code are committed to the coordination repo "
                 "under halo/generator-v2-full/; the 10,000 packet files are "
                 "NOT committed. They are reproducible byte-for-byte from "
                 "the committed code alone via the command above.")
    L.append("Whitespace note: body tokens are joined with blank lines; the "
             "oracle strips tokens, so padding spaces from XML flattening "
             "are normalized away.")
    L.append("")
    return "\n".join(L)


def self_check(outdir, sample=0, sample_seed=1):
    """Clean-process re-run of the filter over final packets + name check.

    sample=0 checks every packet; otherwise a random sample of that size.
    Duplicate accession/name/ticker detection always scans the full batch.
    Returns (ok, checked, total, bad, hits, dups).
    """
    gt_path = os.path.join(outdir, "ground-truth.jsonl")
    pkt_dir = os.path.join(outdir, "packets")
    all_recs = [json.loads(x) for x in open(gt_path) if x.strip()]
    dups = {}
    for key in ("accession", "issuer", "insider", "ticker"):
        seen, dd = set(), 0
        for rec in all_recs:
            v = rec.get(key)
            if v in seen:
                dd += 1
            seen.add(v)
        dups[key] = dd
    recs = all_recs
    if sample and sample < len(all_recs):
        recs = random.Random(sample_seed).sample(all_recs, sample)
    ok = 0
    bad = []
    for rec in recs:
        text = open(os.path.join(pkt_dir, rec["accession"] + ".md")).read()
        facts = form4_oracle.parse_packet(text)
        fails = form4_oracle.check_claim(
            facts, {"codes": rec["codes_sorted"],
                    "plan_based": rec["plan_based"],
                    "disc_shares": rec["disc_shares"],
                    "clustered": rec["clustered"]})
        verdict, _why = form4_oracle.rule_verdict(facts)
        if (not fails and facts["parse_ok"] and facts["amounts_complete"]
                and verdict == rec["verdict"]):
            ok += 1
        else:
            bad.append((rec["accession"], fails, verdict, rec["verdict"]))
    # Name collision: scan packet bodies for real sample names.
    import re
    real = f4_sampler.REAL_NAMES | {a.lower() for a in
                                    f4_sampler.REAL_ACCESSIONS}
    hits = []
    for rec in recs:
        low = open(os.path.join(pkt_dir, rec["accession"] + ".md"),
                   errors="replace").read().lower()
        for r in sorted(real):
            if len(r) <= 4:
                if re.search(r"\b%s\b" % re.escape(r), low):
                    hits.append((rec["accession"], r))
            elif r in low:
                hits.append((rec["accession"], r))
    return ok, len(recs), len(all_recs), bad[:10], hits[:20], dups


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", default=".")
    ap.add_argument("--seed", type=int, default=20261201)
    ap.add_argument("--n", type=int, default=200)
    ap.add_argument("--self-check-only", action="store_true")
    ap.add_argument("--sample", type=int, default=0)
    ap.add_argument("--sample-seed", type=int, default=1)
    args = ap.parse_args()
    if args.self_check_only:
        ok, checked, total, bad, hits, dups = self_check(
            args.out, args.sample, args.sample_seed)
        print("round-trip: %d/%d (batch %d)" % (ok, checked, total))
        print("bad: %s" % (bad,))
        print("name_hits: %s" % (hits,))
        print("dups: %s" % (dups,))
        sys.exit(0 if ok == checked and not hits
                 and not any(dups.values()) else 1)
    accepted, discards, _rep = run(args.seed, args.out, args.n)
    vmix = collections.Counter(s["verdict"] for s in accepted)
    print("accepted=%d discards=%d verdicts=%s"
          % (len(accepted), sum(discards.values()), dict(vmix)))


if __name__ == "__main__":
    main()
