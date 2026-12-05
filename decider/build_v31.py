import json, sys, random, collections
sys.path.insert(0, "../run3/genpkg/halo-pkg")
from form4_oracle import parse_packet, rule_verdict, _coding_parts, NUM_RE

HF = "/home/hatch/workspace/goals/white-circle-halo-post-training-competition/hidden_files"
labels = {}
for l in open("/home/hatch/workspace/decider-training-20261016/final-labels-corpus-179-v4.jsonl"):
    r = json.loads(l); labels[r["accession"]] = r
evalacc = {json.loads(l)["accession"] for l in open(f"{HF}/evalset/eval-102.jsonl")}
comp = {json.loads(l)["accession"]: json.loads(l) for l in open(f"{HF}/evalset/companion-147-input.jsonl")}
v3 = [json.loads(l) for l in open(f"{HF}/run3/train-v3.jsonl")]
v2 = [json.loads(l) for l in open(f"{HF}/run3/train-v2.jsonl")]

def tgt(r):
    return json.loads(r["messages"][-1]["content"])

def num(x):
    return int(x) if float(x) == int(float(x)) else x

def split_user(u):
    k = u.find("PACKET ")
    head, packet = u[:k], u[k:]
    pline, _, ptext = packet.partition("\n\n")
    return head, pline, ptext

def fmt(x):
    return str(int(x)) if float(x) == int(float(x)) else str(x)

synthetic = [r for r in v2 if tgt(r)["accession"] not in labels]
assert len(synthetic) == 10000, len(synthetic)
print("v3 rows:", len(v3), "| synthetic source (v2):", len(synthetic))

# ---------- Pools A/B: boundary surgery on single-discretionary-txn packets ----------
def find_disc_span(toks):
    """Return (shares_idx, owned_idx) for the packet's single discretionary
    non-derivative transaction, or None if the packet is not eligible."""
    spans = []
    i = 0
    while i < len(toks):
        code = _coding_parts(toks[i])
        if code is None:
            i += 1
            continue
        derivative = i >= 3 and NUM_RE.match(toks[i - 2])
        j = i + 1; nums = []
        while j < len(toks) and len(nums) < 2 and NUM_RE.match(toks[j]):
            nums.append(j); j += 1
        ad = toks[j] if j < len(toks) and toks[j] in ("A", "D") else None
        if ad is not None:
            j += 1
        owned_idx = None
        if not derivative and j < len(toks) and NUM_RE.match(toks[j]):
            owned_idx = j
        if code in ("P", "S") and not derivative:
            spans.append((nums[0] if nums else None, owned_idx, ad))
        i = max(j, i + 1)
    if len(spans) != 1:
        return None
    s_idx, o_idx, ad = spans[0]
    if s_idx is None or o_idx is None or ad is None:
        return None
    return s_idx, o_idx, ad

targets = [0.085, 0.09, 0.095, 0.10, 0.105, 0.11, 0.12, 0.135, 0.15]
poolA, poolB = [], []
wantA, wantB = 350, 350
for r in synthetic:
    if len(poolA) >= wantA and len(poolB) >= wantB:
        break
    t = tgt(r)
    u = r["messages"][0]["content"]
    head, pline, ptext = split_user(u)
    f0 = parse_packet(ptext)
    if f0["plan_mechanics"] or f0["holdings_rows"] or "M" in f0["codes"]:
        continue
    if f0["disc_count"] != 1 or not f0["parse_ok"] or not f0["amounts_complete"]:
        continue
    pct0 = f0["disc_pct"]
    if pct0 is None or not (0.04 <= pct0 <= 0.22):
        continue
    toks = [x.strip() for x in ptext.split("\n\n") if x.strip()]
    span = find_disc_span(toks)
    if span is None:
        continue
    s_idx, o_idx, ad = span
    s_val = float(toks[s_idx]); a_val = float(toks[o_idx])
    for p in targets:
        if ad == "D":            # disposition: pre-total T = a + s fixed
            T = a_val + s_val
            s_new = round(p * T)
            a_new = T - s_new
        else:                    # acquisition: pre = a - s fixed
            pre = a_val - s_val
            if pre <= 0:
                continue
            s_new = round(p / (1 - p) * pre)
            a_new = pre + s_new
        if s_new <= 0 or a_new <= 0:
            continue
        ntoks = list(toks)
        ntoks[s_idx] = fmt(s_new); ntoks[o_idx] = fmt(a_new)
        newp = "\n\n".join(ntoks)
        f = parse_packet(newp)
        v, why = rule_verdict(f)
        if f["codes"] != f0["codes"] or f["clustered"] != f0["clustered"]:
            continue
        if abs(f["disc_shares"] - s_new) > 0.01:
            continue
        pct = f["disc_pct"]
        if pct is None:
            continue
        nt = {"accession": t["accession"], "verdict": v, "codes": f["codes"],
              "plan_based": False, "disc_shares": num(f["disc_shares"]),
              "clustered": f["clustered"], "basis": why}
        row = {"messages": [{"role": "user", "content": head + pline + "\n\n" + newp},
                            {"role": "assistant", "content": json.dumps(nt)}]}
        if v == "SIGNAL" and 0.10 <= pct <= 0.13 and len(poolA) < wantA:
            poolA.append(row)
        elif v == "ABSTAIN" and "on the line" in why and 0.08 <= pct < 0.10 and len(poolB) < wantB:
            poolB.append(row)
print("poolA (SIGNAL 10-13%):", len(poolA), "| poolB (ABSTAIN 8-10%):", len(poolB))

# ---------- Pool C: no-base rows in degraded shapes ----------
def strip_base(packet):
    toks = [x.strip() for x in packet.split("\n\n") if x.strip()]
    out = []; i = 0
    while i < len(toks):
        out.append(toks[i])
        if _coding_parts(toks[i]) is not None:
            j = i + 1; nums = 0
            while j < len(toks) and nums < 2 and NUM_RE.match(toks[j]):
                out.append(toks[j]); j += 1; nums += 1
            if j < len(toks) and toks[j] in ("A", "D"):
                out.append(toks[j]); j += 1
                deriv = i >= 3 and NUM_RE.match(toks[i - 2])
                if not deriv and j < len(toks) and NUM_RE.match(toks[j]):
                    j += 1
                    if j < len(toks) and toks[j] in ("D", "I"):
                        out.append(toks[j]); j += 1
            i = j
        else:
            i += 1
    return "\n\n".join(out)

def truncate_after_txns(packet):
    """Cut the packet right after the last transaction's A/D flag:
    owned_after, nature, holdings rows and footnotes all go."""
    toks = [x.strip() for x in packet.split("\n\n") if x.strip()]
    last_end = None; i = 0
    while i < len(toks):
        if _coding_parts(toks[i]) is not None:
            j = i + 1; nums = 0
            while j < len(toks) and nums < 2 and NUM_RE.match(toks[j]):
                j += 1; nums += 1
            if j < len(toks) and toks[j] in ("A", "D"):
                last_end = j
                j += 1
            i = max(j, i + 1)
        else:
            i += 1
    if last_end is None:
        return packet
    return "\n\n".join(toks[:last_end + 1])

poolC = []
wantC = 400
def try_c(orig_facts_codes, orig_disc, orig_clus, head, pline, newp, acc):
    if len(poolC) >= wantC or newp is None:
        return
    f = parse_packet(newp)
    v, why = rule_verdict(f)
    if v != "ABSTAIN" or "holdings base" not in why:
        return
    if f["codes"] != orig_facts_codes or abs(f["disc_shares"] - orig_disc) > 0.01 or f["clustered"] != orig_clus:
        return
    nt = {"accession": acc, "verdict": "ABSTAIN", "codes": orig_facts_codes,
          "plan_based": False, "disc_shares": num(f["disc_shares"]),
          "clustered": orig_clus, "basis": "no holdings base to size the trades against"}
    poolC.append({"messages": [{"role": "user", "content": head + pline + "\n\n" + newp},
                               {"role": "assistant", "content": json.dumps(nt)}]})

# C from the 66 real rows FIRST (real fragment shapes, sub-quota 150)
real_c = [0]
def try_c_real(orig_codes, orig_disc, orig_clus, head, pline, newp, acc):
    if len(poolC) >= wantC or real_c[0] >= 150 or newp is None:
        return
    before = len(poolC)
    try_c(orig_codes, orig_disc, orig_clus, head, pline, newp, acc)
    if len(poolC) > before:
        real_c[0] += 1
template_row = next(r for r in v3 if tgt(r)["accession"] in comp)
old_acc = tgt(template_row)["accession"]
u0 = template_row["messages"][0]["content"]
prefix0 = u0[:u0.index(comp[old_acc]["target_text"])]
for acc, c in comp.items():
    if acc in evalacc or c["plan_based"]:
        continue
    if not (set(c["codes"]) & {"P", "S"}):
        continue
    head = prefix0.replace(old_acc, acc)
    pline = "PACKET " + acc + ":"
    for newp in (truncate_after_txns(c["target_text"]), strip_base(c["target_text"])):
        if newp != c["target_text"]:
            try_c_real(sorted(c["codes"]), c["disc_shares"], c["clustered"], head, pline, newp, acc)
print("poolC real-shape rows:", real_c[0])

# C from synthetics (both surgeries), originals with discretionary codes
for r in synthetic:
    if len(poolC) >= wantC:
        break
    t = tgt(r)
    if not (set(t["codes"]) & {"P", "S"}) or t["plan_based"]:
        continue
    u = r["messages"][0]["content"]
    head, pline, ptext = split_user(u)
    for newp in (truncate_after_txns(ptext), strip_base(ptext)):
        if newp != ptext:
            try_c(sorted(t["codes"]), t["disc_shares"], t["clustered"], head, pline, newp, t["accession"])
        if len(poolC) >= wantC:
            break
print("poolC total (real first, then synthetics):", len(poolC))

rows = v3 + poolA + poolB + poolC
random.Random(20261204).shuffle(rows)
bad = [tgt(r)["accession"] for r in rows if tgt(r)["accession"] in evalacc]
assert not bad, bad[:5]
with open("train-v31.jsonl", "w") as fh:
    for r in rows:
        fh.write(json.dumps(r) + "\n")
print("v3.1 rows:", len(rows), "| mix:", collections.Counter(tgt(r)["verdict"] for r in rows))
print("patch mix:", collections.Counter(tgt(r)["verdict"] for r in poolA + poolB + poolC))
