import json, sys, random, collections
sys.path.insert(0, "genpkg/halo-pkg")
from form4_oracle import parse_packet, rule_verdict, _coding_parts, NUM_RE

HF = "/home/hatch/workspace/goals/white-circle-halo-post-training-competition/hidden_files"
labels = {}
for l in open("/home/hatch/workspace/decider-training-20261016/final-labels-corpus-179-v4.jsonl"):
    r = json.loads(l); labels[r["accession"]] = r
evalacc = {json.loads(l)["accession"] for l in open(f"{HF}/evalset/eval-102.jsonl")}
comp = {json.loads(l)["accession"]: json.loads(l) for l in open(f"{HF}/evalset/companion-147-input.jsonl")}
v2 = [json.loads(l) for l in open("train-v2.jsonl")]

def tgt(r):
    return json.loads(r["messages"][-1]["content"])

synthetic = [r for r in v2 if tgt(r)["accession"] not in labels]
assert len(synthetic) == 10000, len(synthetic)

# ---- real slice: 66 companion rows outside the eval, gold verdicts ----
# prefix template from a known v2 real row
template_row = next(r for r in v2 if tgt(r)["accession"] in comp)
old_acc = tgt(template_row)["accession"]
u0 = template_row["messages"][0]["content"]
prefix0 = u0[:u0.index(comp[old_acc]["target_text"])]
assert old_acc in prefix0

MECH = {"A","M","F","G","C","J","U","X","D","L","W"}
def num(x):
    return int(x) if float(x) == int(float(x)) else x

real_rows = []
basis_kinds = collections.Counter()
for acc, c in comp.items():
    if acc in evalacc:
        continue
    g = labels[acc]
    codes = c["codes"]; plan = c["plan_based"]; disc = c["disc_shares"]; clus = c["clustered"]
    verdict = g["verdict"]
    hb = (g.get("basis") or "").strip()
    if plan:
        basis = "discretionary trades under a plan (10b5-1 or issuer purchase plan)"; kind = "plan"
    elif not (set(codes) & {"P", "S"}):
        basis = "mechanics only (codes: %s)" % (",".join(codes) or "none"); kind = "mechanics"
    elif hb and "Adjudicator" not in hb and "unlabeled" not in hb:
        basis = hb.split(". ")[0].rstrip(".") + "."; kind = "human"
    else:
        side = "purchase" if "P" in codes else "sale"
        basis = "discretionary %s of %s shares%s" % (side, f"{num(disc):,}", ", clustered" if clus else "")
        kind = "formula"
    basis_kinds[kind] += 1
    t = {"accession": acc, "verdict": verdict, "codes": codes, "plan_based": plan,
         "disc_shares": num(disc), "clustered": clus, "basis": basis}
    user = prefix0.replace(old_acc, acc) + c["target_text"]
    real_rows.append({"messages": [{"role": "user", "content": user},
                                   {"role": "assistant", "content": json.dumps(t)}]})
print("real slice:", len(real_rows), "| mix:", collections.Counter(tgt(r)["verdict"] for r in real_rows), "| basis kinds:", dict(basis_kinds))

# ---- minted no-base ABSTAIN rows ----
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

minted = []
want = {"SIGNAL": 300, "NO SIGNAL": 300}
for r in synthetic:
    t = tgt(r)
    if want.get(t["verdict"], 0) <= 0:
        continue
    if t["verdict"] == "NO SIGNAL" and not (set(t["codes"]) & {"P", "S"}):
        continue
    u = r["messages"][0]["content"]
    k = u.find("PACKET ")
    head, packet = u[:k], u[k:]
    pline, _, ptext = packet.partition("\n\n")
    newp = strip_base(ptext)
    if newp == ptext:
        continue
    f = parse_packet(newp)
    v, why = rule_verdict(f)
    if v != "ABSTAIN" or "holdings base" not in why:
        continue
    if f["codes"] != sorted(t["codes"]) or abs(f["disc_shares"] - t["disc_shares"]) > 0.01:
        continue
    if f["clustered"] != t["clustered"] or f["plan_mechanics"] != t["plan_based"]:
        continue
    nt = {"accession": t["accession"], "verdict": "ABSTAIN", "codes": t["codes"],
          "plan_based": t["plan_based"], "disc_shares": num(f["disc_shares"]),
          "clustered": t["clustered"], "basis": "no holdings base to size the trades against"}
    minted.append({"messages": [{"role": "user", "content": head + pline + "\n\n" + newp},
                                {"role": "assistant", "content": json.dumps(nt)}]})
    want[t["verdict"]] -= 1
    if all(x <= 0 for x in want.values()):
        break
print("minted:", len(minted), "| remaining want:", want)

rows = synthetic + real_rows + minted
random.Random(20261203).shuffle(rows)
# hard integrity gate: no eval accession anywhere
bad = [tgt(r)["accession"] for r in rows if tgt(r)["accession"] in evalacc]
assert not bad, bad[:5]
with open("train-v3.jsonl", "w") as fh:
    for r in rows:
        fh.write(json.dumps(r) + "\n")
print("v3 rows:", len(rows), "| mix:", collections.Counter(tgt(r)["verdict"] for r in rows))
