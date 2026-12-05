"""Synthetic Form 4 sampler (stdlib only).

Samples the transaction table first (this IS the ground truth), then solves
the holdings base (S0) so discretionary pct lands in the scenario's band.
Fictional issuers and insiders only.
"""
import datetime
import random

TABLE1_TITLES = ["Common Stock", "Class A Common Stock"]
OPT_TITLES = [
    "Employee Stock Option (right to buy)",
    "Restricted Stock Unit",
    "Stock Appreciation Right",
]
FORWARD_TITLES = [
    "Forward Sale Contract (obligation to sell)",
    "Prepaid Variable Share Forward (obligation to deliver)",
]

ISSUER_ADJ = ["Northwind", "Blue", "Copperline", "Fernhollow", "Skystone",
              "Redwood", "Silvercreek", "Highplain", "Lakeside", "Ironwood",
              "Cedar", "Golden", "Stonebridge", "Clearwater", "Foxglove",
              "Juniper", "Meadowlark", "Quarry", "Timberline", "Willowbend",
              "Ember", "Flinthill", "Harborlight", "Mistvale", "Onyx",
              "Peregrine", "Ridgeline", "Saltmarsh", "Thistledown",
              "Vermilion", "Westmere", "Yellowpine", "Zephyr", "Alder",
              "Birchwood", "Cliffside", "Duskwater", "Elmridge", "Frostline",
              "Granite", "Hearthside", "Ivybridge", "Kestrel", "Larkspur",
              "Maplewood", "Northgate", "Oakhaven", "Pinecrest", "Quartz",
              "Riverbend", "Summit", "Trailhead", "Umber", "Vale",
              "Winterhawk", "Ashford", "Brookfield", "Cinder", "Driftwood",
              "Everspring", "Foxridge", "Glenmore", "Hollowbrook", "Irongate"]
ISSUER_CORE = ["Photonics", "Robotics", "Dynamics", "Labs", "Systems",
               "Instruments", "Networks", "Materials", "Energy", "Foods",
               "Textiles", "Logistics", "Sensors", "Coatings", "Fabrics",
               "Ventures", "Analytics", "Bioworks", "Circuitry", "Devices",
               "Electrics", "Frameworks", "Genomics", "Hydraulics",
               "Interfaces", "Joinery", "Kilns", "Luminics", "Mechanics",
               "Nanofab", "Optics", "Polymers", "Quantics", "Renewables",
               "Semis", "Therapeutics", "Ultrasonics", "Vehicles",
               "Waveguides", "Xerographics", "Yarns", "Zincworks",
               "Aerostructures", "Bearings", "Catalysts", "Drones",
               "Enclosures", "Filtration"]
ISSUER_SUFFIX = ["Inc.", "Corp.", "Corporation", "Holdings Inc.", "Group Inc."]
# Issuer space: 64 x 48 x 5 = 15,360 unique fictional names.
MIDDLE = [""] + [chr(c) for c in range(ord("A"), ord("Z") + 1)]
# Insider space: 40 lasts x 30 firsts x 27 middle variants = 32,400.

FIRST = ["Maya", "Elias", "Priya", "Tomas", "Nadia", "Felix", "Ines",
         "Marcus", "Alba", "Ruth", "Silas", "Wren", "Otis", "Lena",
         "Hugo", "Cora", "Emmett", "Dahlia", "Jasper", "Noemi",
         "Kiran", "Sable", "Rhea", "Cassius", "Imogen", "Leif",
         "Odette", "Piers", "Sana", "Theo"]
LAST = ["Thornfield", "Quillan", "Marsh", "Vexler", "Holloway", "Bramble",
        "Corvane", "Driscoll", "Elmsworth", "Fenwick", "Galloway",
        "Harlowe", "Inkwell", "Juniper", "Kestrel", "Lockhart",
        "Merrick", "Norwood", "Osgood", "Pemberton", "Quarry",
        "Renshaw", "Stanhope", "Trellis", "Underwood", "Vanguard",
        "Whitlock", "Yardley", "Zephyr", "Ashford", "Bexley",
        "Caldwell", "Dunmore", "Ellery", "Fairbanks", "Godwin",
        "Huxley", "Ivers", "Judd", "Kemble"]
STREETS = ["123 Fictional Way, Suite 100", "45 Meridian Plaza, Floor 8",
           "900 Harbor Lights Blvd", "77 Juniper Crossing, Apt 12",
           "500 Copper Canyon Rd"]
CITIES = [("Austin", "TX", "78701"), ("Reno", "NV", "89501"),
          ("Tulsa", "OK", "74103"), ("Boise", "ID", "83702"),
          ("Mesa", "AZ", "85201")]
TITLES = ["Chief Financial Officer", "Chief Strategy Officer",
          "Executive Vice President", "Director", "Controller",
          "Chief Operating Officer"]

# Real names/tickers pulled from the 3 sample packets (format examples).
REAL_NAMES = {"chevron corporation", "chevron", "hut 8 corp.", "hut 8",
              "hut", "ho michael", "springtide creek ltd", "springtide",
              "amit r. ghai", "mark a. nelson", "eimear p. bonner",
              "jeff b. gustavson", "christine l. cavallo", "victor semah",
              "cvx", "tsmc"}
REAL_ACCESSIONS = {"0000093410-26-000186", "0000093410-26-000188",
                   "0001104659-26-112496"}
REAL_CIKS = {"0000093410", "0001964789", "0001999337", "0001104659"}

MECH_FILL = (["A"] * 25 + ["F"] * 20 + ["G"] * 10 + ["M"] * 10
             + ["C"] * 5 + ["X"] * 10 + ["L"] * 5 + ["D"] * 5
             + ["W"] * 5 + ["U"] * 5)
AD_MAP = {"P": "A", "S": "D", "A": "A", "M": "A", "F": "D", "G": "D",
          "C": "A", "X": "A", "D": "D", "L": "A", "W": "A", "U": "D",
          "J": "A"}

# scenario -> (count, pct_band or None, description)
SCENARIOS = [
    ("SIGNAL_P_CLUSTER", 15, (0.12, 0.25)),
    ("SIGNAL_S_CLUSTER", 20, (0.12, 0.25)),   # half retargeted 6-9% in code
    ("SIGNAL_SINGLE", 15, (0.12, 0.25)),
    ("SIGNAL_CLUSTER_5_10", 18, (0.055, 0.095)),
    ("PLAN_10B51", 25, (0.08, 0.20)),
    ("ESPP", 15, None),                        # half large, half small
    ("MECHANICS", 25, None),
    ("SMALL", 22, (0.005, 0.018)),
    ("J_ONLY", 15, None),
    ("ON_LINE", 20, None),                     # 4-8% unclust / 3-4.5% clust
    ("BOUNDARY", 10, None),                    # per-packet bands below
]
BOUNDARY_BANDS = [
    ("B_2_LOW_S", "S", 1, (0.0170, 0.0195)),
    ("B_2_LOW_P", "P", 1, (0.0175, 0.0195)),
    ("B_2_HIGH_S", "S", 1, (0.0205, 0.0230)),
    ("B_2_HIGH_P", "P", 1, (0.0210, 0.0240)),
    ("B_5_LOW_S", "S", 2, (0.0460, 0.0495)),
    ("B_5_LOW_P", "P", 2, (0.0470, 0.0495)),
    ("B_5_HIGH_S", "S", 2, (0.0505, 0.0540)),
    ("B_10_LOW_S", "S", 1, (0.0930, 0.0990)),
    ("B_10_HIGH_S", "S", 1, (0.1010, 0.1080)),
    ("B_2_LOW_CLUST_S", "S", 2, (0.0160, 0.0190)),
]


def scenario_list(n=None):
    base = []
    for sid, count, _band in SCENARIOS:
        base.extend([sid] * count)
    if n is None:
        return base
    out = []
    while len(out) < n:
        out.extend(base)
    return out[:n]


def scenario_count(sid):
    for s, c, _band in SCENARIOS:
        if s == sid:
            return c
    raise ValueError("unknown scenario %s" % sid)


def _pct_band_for(sid):
    for s, _c, band in SCENARIOS:
        if s == sid:
            return band
    return None


def make_ctx(seed, n_packets=400):
    rng = random.Random(seed)
    issuers = ["%s %s %s" % (a, c, s)
               for a in ISSUER_ADJ for c in ISSUER_CORE
               for s in ISSUER_SUFFIX]
    issuers = [n for n in issuers if n.lower() not in REAL_NAMES]
    insiders = [("%s %s" % (l, f)) if not m else ("%s %s %s." % (l, f, m))
                for l in LAST for f in FIRST for m in MIDDLE]
    insiders = [n for n in insiders if n.lower() not in REAL_NAMES]
    if len(issuers) < n_packets:
        raise ValueError("issuer pool %d < n_packets %d"
                         % (len(issuers), n_packets))
    if len(insiders) < n_packets:
        raise ValueError("insider pool %d < n_packets %d"
                         % (len(insiders), n_packets))
    rng.shuffle(issuers)
    rng.shuffle(insiders)
    return {"rng": rng, "issuers": issuers, "insiders": insiders,
            "used_acc": set(REAL_ACCESSIONS),
            "used_cik": set(REAL_CIKS),
            "issuer_i": 0, "insider_i": 0, "seq": 0}


def _next_issuer(ctx):
    ctx["issuer_i"] += 1
    return ctx["issuers"][ctx["issuer_i"] - 1]


def _next_insider(ctx):
    ctx["insider_i"] += 1
    return ctx["insiders"][ctx["insider_i"] - 1]


def gen_accession(ctx):
    rng = ctx["rng"]
    while True:
        acc = "0003%06d-26-%06d" % (rng.randint(0, 999999),
                                    rng.randint(0, 999999))
        if acc not in ctx["used_acc"]:
            ctx["used_acc"].add(acc)
            return acc


def gen_cik(ctx, used_extra=frozenset()):
    rng = ctx["rng"]
    used = ctx.setdefault("used_cik", set(REAL_CIKS))
    while True:
        cik = "0003%06d" % rng.randint(0, 999999)
        if cik not in used and cik not in used_extra:
            used.add(cik)
            return cik


def gen_ticker(ctx, used):
    rng = ctx["rng"]
    while True:
        t = "".join(rng.choice("ABCDEFGHJKLMNPQRSTUVWXYZ") for _ in range(4))
        if t not in ("CVX", "HUT") and t not in used:
            used.add(t)
            return t


def _swap(rng):
    return rng.choice(["0"] * 8 + ["1", "true", "false"])


def _price_for(rng, code):
    if code in ("A", "G", "W"):
        return 0.0
    if code in ("M", "X", "C"):
        return round(rng.uniform(5, 60), 2)
    return round(rng.uniform(10, 300), 2)


def _dates(rng, n, base=None):
    if base is None:
        base = datetime.date(2026, 1, 5) + datetime.timedelta(
            days=rng.randint(0, 300))
    n_distinct = min(n, rng.choice([1, 1, 2, 2, 3]))
    days = sorted(rng.randint(0, 5) for _ in range(n_distinct))
    pool = [(base + datetime.timedelta(days=d)).isoformat() for d in days]
    return [rng.choice(pool) for _ in range(n)], base


def _disc_shares(rows):
    m_acq = {}
    for r in rows:
        if r["table"] == "I" and r["code"] == "M" and r["ad"] == "A":
            m_acq[r["title"]] = m_acq.get(r["title"], 0) + r["shares"]
    total = 0
    for r in rows:
        if r["table"] == "I" and r["code"] in ("P", "S"):
            sh = r["shares"]
            if r["code"] == "S" and r["ad"] == "D":
                cover = min(sh, m_acq.get(r["title"], 0))
                m_acq[r["title"]] = m_acq.get(r["title"], 0) - cover
                sh -= cover
            total += sh
    return total


def _clustered(rows):
    counts = {}
    for r in rows:
        if r["table"] == "I" and r["code"] in ("P", "S"):
            counts[r["code"]] = counts.get(r["code"], 0) + 1
    return any(v >= 2 for v in counts.values())


def _chain_stats(rows, title):
    cum = 0
    max_cum = None
    min_cum = 0
    disposed = 0
    for r in rows:
        if r["table"] != "I" or r["title"] != title:
            continue
        if r["ad"] == "A":
            cum += r["shares"]
        else:
            cum -= r["shares"]
            disposed += r["shares"]
        max_cum = cum if max_cum is None else max(max_cum, cum)
        min_cum = min(min_cum, cum)
    return max_cum if max_cum is not None else 0, min_cum, disposed


def solve_s0(rows, title, disc, plo, phi, rng):
    """Solve integer S0 so disc/(S0+max_cum+disposed) lands in [plo,phi]."""
    max_cum, min_cum, disposed = _chain_stats(rows, title)
    s0_min = max(1, -min_cum + 1)
    if disc <= 0:
        return s0_min + rng.randint(50000, 500000)
    for _ in range(12):
        p_target = rng.uniform(plo, phi)
        s0 = int(round(disc / p_target - max_cum - disposed))
        s0 = max(s0_min, s0)
        base = s0 + max_cum + disposed
        pct = disc / base if base > 0 else 0
        if plo <= pct <= phi:
            return s0
    # Deterministic fallback: binary search on S0.
    lo, hi = s0_min, max(s0_min + 1, int(disc / plo - max_cum - disposed) + 5)
    best = None
    for _ in range(80):
        mid = (lo + hi) // 2
        base = mid + max_cum + disposed
        pct = disc / base if base > 0 else 1.0
        if plo <= pct <= phi:
            return mid
        if pct > phi:
            lo = mid + 1   # pct too big -> raise S0
            best = mid
        else:
            hi = mid - 1
        if lo > hi:
            break
    if best is not None:
        return max(s0_min, best)
    p_mid = (plo + phi) / 2
    return max(s0_min, int(round(disc / p_mid - max_cum - disposed)))


def _t1_row(rng, code, title, nature, shares=None):
    sh = shares if shares is not None else rng.randint(100, 10000)
    return {"table": "I", "code": code, "title": title,
            "shares": int(sh), "price": _price_for(rng, code),
            "ad": AD_MAP[code], "nature": nature,
            "conv_price": None, "swap": _swap(rng), "date": None,
            "owned_after": None}


def _t2_opt_row(rng, code):
    title = rng.choice(OPT_TITLES)
    ad = "A" if code in ("A", "C") else "D"
    return {"table": "II", "code": code, "title": title,
            "shares": rng.randint(1000, 20000),
            "price": _price_for(rng, code), "ad": ad,
            "nature": None,
            "conv_price": round(rng.uniform(5, 100), 2),
            "swap": _swap(rng), "date": None, "owned_after": None}


def _t2_forward_row(rng):
    return {"table": "II", "code": "J", "title": rng.choice(FORWARD_TITLES),
            "shares": rng.randint(10000, 1500000), "price": None,
            "ad": "A", "nature": None, "conv_price": None,
            "swap": _swap(rng), "date": None, "owned_after": None}


FOOT_GENERIC = [
    "Represents shares held directly following the reported transactions.",
    "The reporting person disclaims beneficial ownership except to the extent of pecuniary interest.",
    "Shares withheld by the issuer to satisfy tax withholding obligations.",
    "Represents a bona fide gift for which no consideration was received.",
    "Shares acquired upon vesting of restricted stock units.",
    "The option vests in equal annual installments over four years.",
]


def _footnotes(rng, plan_type, codes):
    notes = []
    if plan_type == "10b5-1":
        notes.append("The sales were effected pursuant to a Rule 10b5-1 "
                     "trading plan adopted by the reporting person on "
                     "March 3, 2026.")
    elif plan_type == "espp":
        notes.append("Shares acquired under the issuer's Employee Stock "
                     "Purchase Plan (ESPP) on the quarterly purchase date.")
    if "F" in codes:
        notes.append("Shares withheld by the issuer to satisfy tax "
                     "withholding obligations upon vesting.")
    if "G" in codes and len(notes) < 3:
        notes.append("Represents a bona fide gift for which no "
                     "consideration was received.")
    while len(notes) < 1 or (len(notes) < 2 and rng.random() < 0.5):
        c = rng.choice(FOOT_GENERIC)
        if c not in notes:
            notes.append(c)
    return notes[:3]


def sample_packet(sid, ctx, large=False, netting=False, boundary_idx=None,
                  tickers=None):
    rng = ctx["rng"]
    tickers = tickers if tickers is not None else set()
    issuer = _next_issuer(ctx)
    insider = _next_insider(ctx)
    cik_i = gen_cik(ctx)
    cik_o = gen_cik(ctx, {cik_i})
    ticker = gen_ticker(ctx, tickers)
    street = rng.choice(STREETS)
    city, state, zipc = rng.choice(CITIES)
    t1_title = "Common Stock" if rng.random() < 0.8 else "Class A Common Stock"
    nature = "D" if rng.random() < 0.85 else "I"
    plan_type = None
    band = _pct_band_for(sid)
    disc_dir, n_disc = None, 0

    if sid == "SIGNAL_P_CLUSTER":
        disc_dir, n_disc = "P", rng.randint(2, 6)
    elif sid == "SIGNAL_S_CLUSTER":
        disc_dir, n_disc = "S", rng.randint(2, 6)
        band = (0.06, 0.09) if rng.random() < 0.5 else band
    elif sid == "SIGNAL_SINGLE":
        disc_dir, n_disc = rng.choice(["P", "S"]), 1
    elif sid == "SIGNAL_CLUSTER_5_10":
        disc_dir, n_disc = rng.choice(["P", "S"]), rng.randint(2, 4)
    elif sid == "PLAN_10B51":
        disc_dir, n_disc, plan_type = "S", rng.randint(1, 4), "10b5-1"
    elif sid == "ESPP":
        disc_dir, n_disc, plan_type = "P", rng.randint(1, 4), "espp"
        band = (0.08, 0.15) if rng.random() < 0.5 else (0.005, 0.018)
    elif sid == "SMALL":
        disc_dir = rng.choice(["P", "S"])
        n_disc = 1 if rng.random() < 0.5 else rng.randint(2, 3)
    elif sid == "ON_LINE":
        if rng.random() < 0.5:
            disc_dir, n_disc, band = rng.choice(["P", "S"]), 1, (0.04, 0.08)
        else:
            disc_dir, n_disc = rng.choice(["P", "S"]), rng.randint(2, 3)
            band = (0.030, 0.045)
    elif sid == "BOUNDARY":
        _bid, disc_dir, n_disc, band = BOUNDARY_BANDS[boundary_idx]
        sid = _bid
    elif sid in ("MECHANICS", "J_ONLY"):
        pass
    else:
        raise ValueError("unknown scenario %s" % sid)

    if netting and sid in ("SMALL", "ON_LINE", "SIGNAL_CLUSTER_5_10",
                           "SIGNAL_SINGLE"):
        disc_dir = "S"  # M netting only bites on S sales
    rows_t1, rows_t2 = [], []

    # Discretionary rows.
    if n_disc and sid != "J_ONLY":
        lo, hi = (2000, 20000) if band and band[0] >= 0.05 else (500, 20000)
        if sid.startswith("B_"):
            lo, hi = (3000, 20000)
        for _ in range(n_disc):
            r = _t1_row(rng, disc_dir, t1_title, nature,
                        rng.randint(lo, hi))
            rows_t1.append(r)

    # Netting M rows (Table I, same title, before S rows for realism).
    if netting and disc_dir == "S" and sid != "J_ONLY":
        total_s = sum(r["shares"] for r in rows_t1 if r["code"] == "S")
        cover = int(total_s * rng.uniform(0.3, 0.9))
        cover = max(100, cover)
        n_m = rng.randint(1, 2)
        for k in range(n_m):
            sh = cover // n_m if k < n_m - 1 else cover - cover // n_m * (n_m - 1)
            rows_t1.insert(0, _t1_row(rng, "M", t1_title, nature, max(1, sh)))

    # Row-count targets.
    if sid.startswith("B_"):
        n_total, n_deriv = n_disc, 0
    elif sid == "J_ONLY":
        n_total = rng.randint(1, 6)
        n_deriv = 0  # J rows split below into T1/T2
    elif large:
        n_total = rng.randint(15, 40)
        n_deriv = rng.randint(1, 4)
    else:
        n_total = rng.randint(max(1, len(rows_t1)), 14)
        n_deriv = rng.randint(0, 2) if rng.random() < 0.4 else 0
        n_deriv = min(n_deriv, max(0, n_total - len(rows_t1)))

    if sid == "J_ONLY":
        n_j = n_total
        for _ in range(n_j):
            if rng.random() < 0.5:
                r = _t1_row(rng, "J", t1_title, nature,
                            rng.randint(1000, 100000))
                r["ad"] = rng.choice(["A", "D"])
                rows_t1.append(r)
            else:
                rows_t2.append(_t2_forward_row(rng))
        if not rows_t1 and not rows_t2:
            rows_t2.append(_t2_forward_row(rng))
    else:
        # Mechanics fill (Table I, no P/S/J; never M alongside S sales
        # because any Table I M nets S volume — netting packets get only
        # their dedicated M rows).
        need = n_total - len(rows_t1) - n_deriv
        allow_m = (disc_dir != "S")
        pool = [c for c in MECH_FILL if allow_m or c != "M"]
        for _ in range(max(0, need)):
            rows_t1.append(_t1_row(rng, rng.choice(pool), t1_title, nature))
        # Derivative options.
        for _ in range(n_deriv):
            rows_t2.append(_t2_opt_row(rng, rng.choice(["A", "M", "X", "C"])))

    # Holdings rows.
    holdings = []
    if not sid.startswith("B_") and rng.random() < 0.3:
        for _ in range(rng.randint(1, 2)):
            if band is None and rng.random() < 0.5:
                holdings.append({"title": t1_title,
                                 "shares": rng.randint(10000, 500000),
                                 "nature": rng.choice(["D", "I"])})
            else:
                holdings.append({"title": "Class B Common Stock",
                                 "shares": rng.randint(10000, 500000),
                                 "nature": rng.choice(["D", "I"])})

    # Dates: sorted within each table, filing date after max.
    all_rows_ordered = rows_t1 + rows_t2
    dates, base = _dates(rng, max(1, len(all_rows_ordered)))
    dates_sorted = sorted(dates)
    for r, d in zip(all_rows_ordered, dates_sorted):
        r["date"] = d
    filing_date = (datetime.date.fromisoformat(max(dates_sorted))
                   + datetime.timedelta(days=rng.randint(1, 2))).isoformat()

    # S0 + owned_after chain (single Table I title).
    rows = rows_t1 + rows_t2
    if band is not None:
        # Achievability: base >= disposed no matter the S0, so a large
        # mechanics fill can cap pct below the band. Scale disc volume
        # until the band floor is reachable from the smallest S0.
        for _ in range(25):
            disc = _disc_shares(rows)
            _mx, _mn, _dp = _chain_stats(rows, t1_title)
            _s0min = max(1, -_mn + 1)
            _bmin = _s0min + _mx + _dp
            if disc > 0 and disc / _bmin >= band[0]:
                break
            for r in rows_t1:
                if r["code"] in ("P", "S"):
                    r["shares"] = int(r["shares"] * 1.6) + 1
    disc = _disc_shares(rows)
    if band is not None and disc > 0:
        s0 = solve_s0(rows, t1_title, disc, band[0], band[1], rng)
    else:
        _max, _min, _disp = _chain_stats(rows, t1_title)
        s0 = max(1, -_min + 1) + rng.randint(50000, 500000)
    bal = s0
    for r in rows_t1:
        bal += r["shares"] if r["ad"] == "A" else -r["shares"]
        r["owned_after"] = int(bal)

    codes = [r["code"] for r in rows]
    footnotes = _footnotes(rng, plan_type, codes)
    knobs = []
    if disc_dir == "P" and _clustered(rows):
        knobs.append("P_cluster")
    if disc_dir == "S" and _clustered(rows):
        knobs.append("S_cluster")
    if netting:
        knobs.append("M_netting")
    if "F" in codes:
        knobs.append("F_withholding")
    if "A" in codes:
        knobs.append("A_grant")
    if "G" in codes:
        knobs.append("G_gift")
    if plan_type == "10b5-1":
        knobs.append("plan_10b5-1")
    if plan_type == "espp":
        knobs.append("ESPP")
    if rows_t2:
        knobs.append("derivative")
    if holdings:
        knobs.append("holdings_row")
    if sid == "J_ONLY":
        knobs.append("J_only")
    if sid.startswith("B_"):
        knobs.append("boundary")
    if len(rows) >= 15:
        knobs.append("large_table")
    if band == (0.005, 0.018) or (band and band[1] <= 0.02):
        knobs.append("small_pct")

    return {"accession": gen_accession(ctx), "filing_date": filing_date,
            "issuer": {"name": issuer, "cik": cik_i, "ticker": ticker},
            "insider": {"name": insider, "cik": cik_o, "street": street,
                        "city": city, "state": state, "zip": zipc,
                        "title": rng.choice(TITLES)},
            "rows": rows, "rows_t1": rows_t1, "rows_t2": rows_t2,
            "holdings": holdings, "footnotes": footnotes,
            "plan_type": plan_type, "scenario": sid, "knobs": knobs,
            "s0": s0, "t1_title": t1_title, "band": band,
            "disc_expected": disc, "clustered_expected": _clustered(rows)}
