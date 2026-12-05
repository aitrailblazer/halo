"""Renderer: packet spec -> exact flattened Form 4 packet text.

Byte-style mirrors the locked corpus sample: header block with single
newlines, then blank-line-separated tokens (coding tokens carry single
newlines inside, exactly like the real flattening).
"""


def _num(x):
    if x is None:
        return None
    if isinstance(x, float):
        if x == int(x):
            return str(int(x))
        return ("%f" % x).rstrip("0").rstrip(".")
    return str(int(x))


def render(spec):
    toks = []
    ins = spec["insider"]
    iss = spec["issuer"]
    # Reporting-owner block (one token per blank-line unit; inner items
    # joined with single newlines exactly as the real flattening).
    toks.append("X0609")
    toks.append("4")
    toks.append(spec["filing_date"])
    toks.append("0")
    toks.append("%s\n%s\n%s" % (iss["cik"], iss["name"], iss["ticker"]))
    toks.append("%s\n%s" % (ins["cik"], ins["name"]))
    toks.append("false")
    toks.append(ins["street"])
    toks.append("%s\n%s\n%s" % (ins["city"], ins["state"], ins["zip"]))
    toks.append("1\n0\n0\n0\n%s" % ins["title"])
    toks.append("0")
    # Table I rows, then Table II rows (filing sections in order).
    for r in spec["rows"]:
        if r["table"] == "I":
            toks.append(r["title"])
            toks.append(r["date"])
            toks.append("4\n%s\n%s" % (r["code"], r["swap"]))
            toks.append(_num(r["shares"]))
            toks.append(_num(r["price"]))
            toks.append(r["ad"])
            toks.append(_num(r["owned_after"]))
            toks.append(r["nature"])
        else:
            toks.append(r["title"])
            if r["conv_price"] is not None:
                toks.append(_num(r["conv_price"]))
            toks.append(r["date"])
            toks.append("4\n%s\n%s" % (r["code"], r["swap"]))
            toks.append(_num(r["shares"]))
            if r["price"] is not None:
                toks.append(_num(r["price"]))
            toks.append(r["ad"])
    for h in spec["holdings"]:
        toks.append(h["title"])
        toks.append(_num(h["shares"]))
        toks.append(h["nature"])
    for fn in spec["footnotes"]:
        toks.append(fn)
    toks.append("Exhibit 24 - Power of Attorney")
    toks.append("/s/ %s" % ins["name"])
    toks.append(spec["filing_date"])
    body = "\n\n".join(toks) + "\n"
    fname = "syn-%s_4seq1.xml" % spec["accession"].replace("-", "")[:12]
    header = ("ACCESSION: %s\nFORM: 4\n"
              "DOCUMENTS INCLUDED: 1 (%d chars)\n"
              "  - TYPE 4 FILE %s %d chars\n"
              "DOCUMENTS EXCLUDED (data/graphics/xbrl): 1\n"
              % (spec["accession"], len(body), fname, len(body)))
    return header + "\n\n" + body
