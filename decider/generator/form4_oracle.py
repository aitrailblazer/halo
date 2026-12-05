"""Form 4 oracle for the PCC Decider (ExecPlan Arm F, 2026-12-01).

Deterministic, zero-token machinery over the locked Form 4 packets
(decider-training-20261016/packets-179). Three layers:

  1. parse_packet(text) -> facts: reconstructs the transaction table
     from the flattened ownership XML the packets carry, plus the
     text-level flags (10b5-1 plan mention) the gold bases cite.
  2. check_claim(facts, claim) -> failures: verifies a model's
     structured basis (the facts its verdict rests on) against the
     parsed packet facts. Returns the exact list of failed facts;
     an empty list means the basis checks out.
  3. rule_verdict(facts) -> verdict: the rubric's insider principle
     (Decider rubric principle 5) applied to verified facts alone,
     with the thresholds pre-registered in the Arm F amendment.
     This is the standalone oracle read: it needs no model at all.

The parser is deliberately conservative: anything it cannot
reconstruct cleanly is flagged (parse_ok False, or a row marked
partial), and the rule layer abstains on unparseable packets rather
than guessing. Abstention is a designed output, not a failure.

Transaction codes (SEC Form 4, Table I/II coding):
  P open-market purchase, S open-market sale: the discretionary pair.
  A grant/award, M option exercise, F tax withholding, G gift,
  C conversion, J other, U tender, X option exercise (out/in money),
  D disposition to issuer, L small acquisition, W will/inheritance.
"""
import json
import re
import sys

DISCRETIONARY = {"P", "S"}
MECHANICS = {"A", "M", "F", "G", "C", "J", "U", "X", "D", "L", "W"}

DATE_RE = re.compile(r"^\d{4}-\d{2}-\d{2}$")
NUM_RE = re.compile(r"^\d+(\.\d+)?$")


def _tokens(text):
    return [x.strip() for x in text.split("\n\n") if x.strip()]


def _coding_parts(tok):
    """A transaction coding token looks like '4 \\n S \\n 0' (form type,
    transaction code, equity-swap flag). Returns the code or None."""
    parts = [p.strip() for p in tok.split("\n")]
    # The swap flag flattens as 0/1 in some filer pipelines and as
    # true/false in others (both seen in the locked corpus).
    if (len(parts) == 3 and parts[0].isdigit()
            and re.fullmatch(r"[A-Z]", parts[1])
            and parts[2] in ("0", "1", "true", "false")):
        return parts[1]
    return None


def parse_packet(text):
    """Reconstruct the Form 4 facts from a packet's flattened text."""
    toks = _tokens(text)
    txns = []
    holdings = []          # (title, shares, nature) post rows w/o a code
    parse_notes = []
    i = 0
    while i < len(toks):
        code = _coding_parts(toks[i]) if i < len(toks) else None
        if code is None:
            i += 1
            continue
        # Transaction anchored at the coding token. Date precedes it;
        # before the date sits either the security title (Table I) or
        # a conversion price with the title before that (Table II).
        date = toks[i - 1] if i >= 1 and DATE_RE.match(toks[i - 1]) else None
        derivative = False
        title = None
        if i >= 3 and NUM_RE.match(toks[i - 2]):
            derivative = True
            title = toks[i - 3]
        elif i >= 2:
            title = toks[i - 2]
        if title and ("(obligation" in title or "forward" in title.lower()):
            derivative = True
        # Amounts follow: shares, price, A/D flag.
        shares = price = ad = None
        j = i + 1
        nums = []
        while j < len(toks) and len(nums) < 2:
            if NUM_RE.match(toks[j]):
                nums.append(float(toks[j]))
                j += 1
            else:
                break
        if len(nums) >= 1:
            shares = nums[0]
        if len(nums) >= 2:
            price = nums[1]
        if j < len(toks) and toks[j] in ("A", "D"):
            ad = toks[j]
            j += 1
        owned_after = nature = None
        partial = derivative
        if not derivative:
            if j < len(toks) and NUM_RE.match(toks[j]):
                owned_after = float(toks[j])
                j += 1
            else:
                partial = True
            if j < len(toks) and toks[j] in ("D", "I"):
                nature = toks[j]
                j += 1
        txns.append({
            "code": code, "date": date, "title": title,
            "shares": shares, "price": price, "ad": ad,
            "owned_after": owned_after, "nature": nature,
            "derivative": derivative, "partial": partial,
        })
        i = max(j, i + 1)
    # Holdings-only rows: title, share count, D/I with no coding token.
    # Used only to widen the holdings base when no transaction row for
    # a title carries owned_after.
    for k in range(len(toks) - 2):
        if (NUM_RE.match(toks[k + 1]) and toks[k + 2] in ("D", "I")
                and not DATE_RE.match(toks[k])
                and _coding_parts(toks[k]) is None
                and not NUM_RE.match(toks[k]) and toks[k] not in ("D", "I")):
            holdings.append({"title": toks[k],
                             "shares": float(toks[k + 1]),
                             "nature": toks[k + 2]})
    low = text.lower()
    facts = {
        "txns": txns,
        "holdings_rows": holdings,
        "codes": sorted([t["code"] for t in txns]),
        "n_txns": len(txns),
        # parse_ok: the table's shape was recovered (every row has a
        # code and an A/D direction). Missing amounts are tracked
        # separately: they block a size-based verdict, not a
        # plan-based one.
        "parse_ok": len(txns) > 0 and all(
            t["ad"] is not None for t in txns),
        "amounts_complete": all(
            t["shares"] is not None for t in txns),
        "plan_10b5_1": ("10b5-1" in low),
        # Plan mechanics beyond 10b5-1: an employee stock purchase
        # plan buys on terms predetermined by the issuer (the TSMC
        # ESPP footnote shape in the locked corpus).
        "plan_mechanics": ("10b5-1" in low or "espp" in low
                           or "employee stock purchase plan" in low),
        "plan_mention_context": _plan_context(text),
    }
    facts.update(_aggregates(facts))
    return facts


def _plan_context(text):
    """Where the 10b5-1 mention sits: 'footnote' text is the whole
    packet tail; v1 records only presence (a named v1 limit)."""
    return "present" if "10b5-1" in text.lower() else "absent"


def _aggregates(facts):
    txns = facts["txns"]
    disc = [t for t in txns if t["code"] in DISCRETIONARY
            and not t["derivative"]]
    # Exercise-and-sell netting (rubric: "option-exercise mechanics"
    # lean NO SIGNAL): shares an insider sells in the same filing in
    # which they acquire shares by exercising options (code M) are
    # netted against the exercised amount, per title. What remains
    # is the filing's true discretionary sale volume.
    m_acquired = {}
    for t in txns:
        if t["code"] == "M" and not t["derivative"] and t["ad"] == "A":
            m_acquired[t["title"]] = (m_acquired.get(t["title"], 0.0)
                                      + (t["shares"] or 0))
    disc_shares = 0.0
    for t in disc:
        sh = t["shares"] or 0
        if t["code"] == "S" and t["ad"] == "D":
            cover = min(sh, m_acquired.get(t["title"], 0.0))
            m_acquired[t["title"]] = m_acquired.get(t["title"], 0.0) - cover
            sh -= cover
        disc_shares += sh
    # Holdings base per transacted title: the largest owned_after the
    # packet reports for that title (any nature), plus shares the
    # filing itself disposed of, so a sale is measured against what
    # the insider held before it, not after.
    base = 0.0
    titles = {t["title"] for t in disc if t["title"]}
    for title in titles:
        owned = [t["owned_after"] for t in txns
                 if t["title"] == title and t["owned_after"] is not None]
        held = [h["shares"] for h in facts["holdings_rows"]
                if h["title"] == title]
        post = max(owned + held) if (owned or held) else 0.0
        disposed = sum(t["shares"] or 0 for t in txns
                       if t["title"] == title and t["ad"] == "D")
        base += post + (disposed if post else 0.0)
    pct = (disc_shares / base) if base > 0 else None
    same_dir = {}
    for t in disc:
        same_dir[t["code"]] = same_dir.get(t["code"], 0) + 1
    clustered = any(v >= 2 for v in same_dir.values())
    return {
        "disc_shares": disc_shares,
        "disc_count": len(disc),
        "holdings_base": base,
        "disc_pct": pct,
        "clustered": clustered,
        "mech_codes": sorted({t["code"] for t in txns} & MECHANICS),
        "has_derivative": any(t["derivative"] for t in txns),
    }


# --- Pre-registered rule thresholds (Arm F amendment, 2026-12-01).
# From the rubric's own language ("meaningful size relative to the
# insider's holdings", "small, routine"), fixed before any run.
PCT_SIGNAL = 0.10        # discretionary volume >= 10% of holdings
PCT_SIGNAL_CLUSTER = 0.05  # >= 5% when trades cluster (2+ same way)
PCT_SMALL = 0.02         # <= 2% is small/routine


def rule_verdict(facts):
    """The rubric's insider principle over verified facts alone."""
    # A plan fact is a text fact: it settles the verdict even when a
    # row's amounts were lost in flattening, as long as at least one
    # discretionary row was recovered to attach it to.
    if facts["plan_mechanics"] and facts["disc_count"] >= 1:
        return "NO SIGNAL", "discretionary trades under a plan " \
            "(10b5-1 or issuer purchase plan)"
    if not facts["parse_ok"]:
        return "ABSTAIN", "packet did not parse cleanly"
    if facts["disc_count"] == 0:
        # Code J is "other acquisition or disposition", described in
        # the footnotes: it is not mechanics by definition, so a
        # J-only filing's substance cannot be settled from codes
        # alone. Abstain and let the desk lane read it.
        if set(facts["codes"]) <= {"J"}:
            return "ABSTAIN", "J-code only: substance is in the " \
                "footnotes, not the codes"
        return "NO SIGNAL", "mechanics only (codes: %s)" % (
            ",".join(facts["codes"]) or "none")
    if not facts["amounts_complete"]:
        return "ABSTAIN", "a transaction's amount did not survive " \
            "flattening and no plan fact settles the verdict"
    pct = facts["disc_pct"]
    if pct is None:
        return "ABSTAIN", "no holdings base to size the trades against"
    if pct >= PCT_SIGNAL or (facts["clustered"] and pct >= PCT_SIGNAL_CLUSTER):
        return "SIGNAL", "discretionary %.1f%% of holdings%s" % (
            pct * 100, ", clustered" if facts["clustered"] else "")
    if pct <= PCT_SMALL:
        return "NO SIGNAL", "discretionary %.2f%% of holdings: small" % (
            pct * 100)
    return "ABSTAIN", "discretionary %.1f%% of holdings: on the line" % (
        pct * 100)


def check_claim(facts, claim):
    """Verify a model's structured basis against parsed facts.

    claim keys (all optional except verdict):
      codes: list of transaction codes the verdict rests on
      plan_based: bool
      disc_shares: number (checked within 1% or 1 share)
      clustered: bool
    Returns a list of failure strings; empty means the basis holds.
    """
    fails = []
    if "codes" in claim:
        want = sorted(claim["codes"])
        if want != facts["codes"]:
            fails.append("codes: claimed %s, packet has %s"
                         % (want, facts["codes"]))
    if "plan_based" in claim:
        if bool(claim["plan_based"]) != facts["plan_mechanics"]:
            fails.append("plan_based: claimed %s, packet plan-mechanics "
                         "fact is %s" % (claim["plan_based"],
                                         facts["plan_mechanics"]))
    if "disc_shares" in claim:
        got = float(claim["disc_shares"])
        want = facts["disc_shares"]
        if abs(got - want) > max(1.0, 0.01 * want):
            fails.append("disc_shares: claimed %s, packet sums to %s"
                         % (got, want))
    if "clustered" in claim:
        if bool(claim["clustered"]) != facts["clustered"]:
            fails.append("clustered: claimed %s, packet shows %s"
                         % (claim["clustered"], facts["clustered"]))
    return fails


def main():
    import argparse
    ap = argparse.ArgumentParser()
    ap.add_argument("--packets-dir", required=True)
    ap.add_argument("--accessions", required=True,
                    help="jsonl with an accession per line")
    ap.add_argument("--out", required=True)
    args = ap.parse_args()
    n = 0
    with open(args.out, "w") as out:
        for line in open(args.accessions):
            acc = json.loads(line)["accession"]
            with open("%s/%s.md" % (args.packets_dir, acc),
                      encoding="utf-8", errors="replace") as f:
                facts = parse_packet(f.read())
            verdict, why = rule_verdict(facts)
            out.write(json.dumps({
                "accession": acc, "oracle_verdict": verdict,
                "oracle_why": why,
                "codes": facts["codes"], "disc_pct": facts["disc_pct"],
                "disc_shares": facts["disc_shares"],
                "plan_10b5_1": facts["plan_10b5_1"],
                "clustered": facts["clustered"],
                "parse_ok": facts["parse_ok"],
                "n_txns": facts["n_txns"],
            }) + "\n")
            n += 1
    print("wrote %d rows to %s" % (n, args.out))


if __name__ == "__main__":
    main()
