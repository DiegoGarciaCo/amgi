"""Build a Yomitan-format (format 3) Biblical Hebrew → English dictionary.

Sources (both CC BY 4.0, Open Scriptures):
  - morphhb/wlc/*.xml   Open Scriptures Hebrew Bible: every word of the
                        Westminster Leningrad Codex with lemma + morphology.
  - HebrewLexicon/HebrewStrong.xml   Strong's Hebrew dictionary.

Entries:
  * One per inflected form that occurs in the Bible (with its prefixes and
    suffixes), keyed by the unpointed consonants, reading = pointed form.
    Glossary explains each part: prefix, lemma definition, suffix, parsing.
  * One per Strong's lemma (dictionary form), so typed searches work too.

Usage: python3 build.py MORPHHB_DIR HEBREWLEXICON_DIR OUT.zip
"""
import collections, json, os, re, sys, unicodedata, zipfile
import xml.etree.ElementTree as ET

MORPHHB, LEXICON, OUT = sys.argv[1], sys.argv[2], sys.argv[3]
NS = {"o": "http://www.bibletechnologies.net/2003/OSIS/namespace"}
LEXNS = "{http://openscriptures.github.com/morphhb/namespace}"

# ---------------------------------------------------------------- text

def strip_cantillation(s):
    """Remove accents (U+0591–U+05AF) and meteg; keep vowel points."""
    return "".join(c for c in s if not (0x0591 <= ord(c) <= 0x05AF or c in "ֽ׀׃"))

def consonants(s):
    """Unpointed form: what the app's niqqud fallback looks up."""
    out = []
    for c in s:
        o = ord(c)
        if o == 0x05BE:
            out.append(" ")
        elif 0x0591 <= o <= 0x05C7 and o not in (0x05C0, 0x05C3, 0x05C6):
            continue
        else:
            out.append(c)
    return "".join(out)

def clean(s):
    return re.sub(r"\s+", " ", s).strip()

# ---------------------------------------------------------------- Strong's

strongs = {}
for e in ET.parse(os.path.join(LEXICON, "HebrewStrong.xml")).getroot():
    sid = e.get("id")
    w = e.find(LEXNS + "w")
    if sid is None or w is None:
        continue
    def text(tag):
        el = e.find(LEXNS + tag)
        return clean("".join(el.itertext())) if el is not None else ""
    strongs[sid] = {
        "word": w.text or "",
        "pos": w.get("pos", ""),
        "xlit": w.get("xlit", ""),
        "lang": w.get("{http://www.w3.org/XML/1998/namespace}lang", ""),
        "meaning": text("meaning"),
        "usage": text("usage"),
        "source": text("source"),
    }

POS = {"n-m": "noun, masculine", "n-f": "noun, feminine", "n": "noun", "v": "verb",
       "a": "adjective", "adv": "adverb", "prep": "preposition", "conj": "conjunction",
       "inj": "interjection", "n-pr-m": "proper name, masculine", "n-pr-f": "proper name, feminine",
       "n-pr-loc": "proper name, location", "n-pr": "proper name", "pron": "pronoun",
       "x": "particle", "a-m": "adjective, masculine", "a-f": "adjective, feminine"}

def lemma_lines(sid):
    s = strongs.get(sid)
    if not s:
        return [f"{sid}"]
    pos = POS.get(s["pos"], s["pos"])
    head = f"{strip_cantillation(s['word'])} ({s['xlit']}) · {sid}" + (f" · {pos}" if pos else "")
    if s["lang"] == "arc":
        head += " · Aramaic"
    lines = [head]
    if s["meaning"]:
        lines.append("Meaning: " + s["meaning"])
    if s["usage"]:
        lines.append("KJV: " + s["usage"])
    return lines

def short_def(sid):
    s = strongs.get(sid)
    if not s:
        return sid
    m = s["usage"] or s["meaning"]
    m = m.rstrip(".")
    return (m[:140] + "…") if len(m) > 140 else m

# ---------------------------------------------------------------- morphology

PREFIX = {
    "b": "בְּ in, at, by, with", "c": "וְ and, but, then", "d": "הַ the",
    "l": "לְ to, for, toward", "m": "מִן from, out of, than", "k": "כְּ like, as, about",
    "i": "הֲ (question marker)", "s": "שֶׁ who, which, that",
}
PARTS = {"A": "adjective", "C": "conjunction", "D": "adverb", "N": "noun", "P": "pronoun",
         "R": "preposition", "S": "suffix", "T": "particle", "V": "verb"}
NOUN_T = {"c": "common", "g": "gentilic", "p": "proper name"}
ADJ_T = {"a": "", "c": "cardinal number", "g": "gentilic", "o": "ordinal number"}
PRON_T = {"d": "demonstrative", "f": "indefinite", "i": "interrogative", "p": "personal", "r": "relative"}
PART_T = {"a": "affirmation", "d": "definite article", "e": "exhortation", "i": "interrogative",
          "j": "interjection", "m": "demonstrative", "n": "negative", "o": "direct object marker",
          "r": "relative"}
SUF_T = {"d": "directional ה (toward)", "h": "paragogic ה", "n": "paragogic נ", "p": "pronoun"}
STEM_H = {"q": "Qal", "N": "Niphal", "p": "Piel", "P": "Pual", "h": "Hiphil", "H": "Hophal",
          "t": "Hithpael", "o": "Polel", "O": "Polal", "r": "Hithpolel", "m": "Poel", "M": "Poal",
          "k": "Palel", "K": "Pulal", "Q": "Qal passive", "l": "Pilpel", "L": "Polpal",
          "f": "Hithpalpel", "D": "Nithpael", "j": "Pealal", "i": "Pilel", "u": "Hothpaal",
          "c": "Tiphil", "v": "Hishtaphel", "w": "Nithpalel", "y": "Nithpoel", "z": "Hithpoel"}
STEM_A = {"q": "Peal", "Q": "Peil", "u": "Hithpeel", "p": "Pael", "P": "Ithpaal", "M": "Hithpaal",
          "a": "Aphel", "h": "Haphel", "s": "Saphel", "e": "Shaphel", "H": "Hophal", "i": "Ithpeel",
          "t": "Hishtaphel", "v": "Ishtaphel", "w": "Hithaphel", "o": "Polel", "z": "Ithpoel",
          "r": "Hithpolel", "f": "Hithpalpel", "b": "Hephal", "c": "Tiphel", "m": "Poel",
          "l": "Palpel", "L": "Ithpalpel", "O": "Ithpolel", "G": "Ittaphal"}
CONJ = {"p": "perfect", "q": "sequential perfect (weqatal)", "i": "imperfect",
        "w": "sequential imperfect (wayyiqtol)", "h": "cohortative", "j": "jussive",
        "v": "imperative", "r": "participle", "s": "passive participle",
        "a": "infinitive absolute", "c": "infinitive construct"}
PERSON = {"1": "1st", "2": "2nd", "3": "3rd"}
GENDER = {"m": "masculine", "f": "feminine", "b": "both genders", "c": "common", "l": "location", "t": "title"}
NUMBER = {"s": "singular", "p": "plural", "d": "dual"}
STATE = {"a": "absolute", "c": "construct", "d": "determined"}

def pgn(code):
    out = []
    for ch, table in zip(code, (PERSON, GENDER, NUMBER)):
        if ch in table:
            out.append(table[ch])
    return " ".join(out)

def gns(code):
    out = []
    for ch, table in zip(code, (GENDER, NUMBER, STATE)):
        if ch in table:
            out.append(table[ch])
    return " ".join(out)

def decode(seg, aramaic):
    if not seg:
        return ""
    p, rest = seg[0], seg[1:]
    if p == "V":
        stems = STEM_A if aramaic else STEM_H
        stem = stems.get(rest[:1], "")
        conj = CONJ.get(rest[1:2], "")
        tail = rest[2:]
        detail = gns(tail) if rest[1:2] in "rs" else pgn(tail)
        return clean(f"verb {stem} {conj} {detail}")
    if p == "N":
        t = NOUN_T.get(rest[:1], "")
        if rest[:1] == "p":
            return clean(f"proper name {GENDER.get(rest[1:2], '')}")
        return clean(f"noun {t} {gns(rest[1:])}")
    if p == "A":
        return clean(f"adjective {ADJ_T.get(rest[:1], '')} {gns(rest[1:])}")
    if p == "P":
        t = rest[:1]
        detail = pgn(rest[1:]) if t == "p" else gns(rest[1:])
        return clean(f"pronoun {PRON_T.get(t, '')} {detail}")
    if p == "T":
        return clean(f"particle: {PART_T.get(rest[:1], '')}")
    if p == "S":
        t = rest[:1]
        if t == "p":
            return clean(f"suffix: {pgn(rest[1:])} pronoun")
        return clean(f"suffix: {SUF_T.get(t, '')}")
    return PARTS.get(p, p)

SUFFIX_GLOSS = {  # pronominal suffix person/gender/number → English
    "1cs": "my / me", "2ms": "your (m.)", "2fs": "your (f.)", "3ms": "his / him / its",
    "3fs": "her / its", "1cp": "our / us", "2mp": "your (m. pl.)", "2fp": "your (f. pl.)",
    "3mp": "their / them (m.)", "3fp": "their / them (f.)", "1bs": "my / me",
    "3bp": "their / them", "2bp": "your (pl.)",
}

# ---------------------------------------------------------------- read the Bible

BOOKS = ["Gen", "Exod", "Lev", "Num", "Deut", "Josh", "Judg", "Ruth", "1Sam", "2Sam", "1Kgs",
         "2Kgs", "1Chr", "2Chr", "Ezra", "Neh", "Esth", "Job", "Ps", "Prov", "Eccl", "Song", "Isa",
         "Jer", "Lam", "Ezek", "Dan", "Hos", "Joel", "Amos", "Obad", "Jonah", "Mic", "Nah", "Hab",
         "Zeph", "Hag", "Zech", "Mal"]
BOOK_NAME = {"Exod": "Exod", "Ps": "Ps", "Song": "Song"}

# analysis key → data
forms = {}           # (consonants, pointed, lemma, morph) -> {"count", "first", "order"}
order = 0
for book in BOOKS:
    root = ET.parse(os.path.join(MORPHHB, "wlc", f"{book}.xml")).getroot()
    for verse in root.iter("{%s}verse" % NS["o"]):
        ref = verse.get("osisID", "").replace(".", " ", 1).replace(".", ":")
        for w in verse.iter("{%s}w" % NS["o"]):
            text = "".join(w.itertext()).strip()
            lemma, morph = w.get("lemma", ""), w.get("morph", "")
            if not text or not lemma or not morph:
                continue
            pointed = strip_cantillation(text).replace("/", "")
            pointed = unicodedata.normalize("NFC", pointed)
            key = (consonants(pointed).strip(), pointed, lemma, morph)
            if not key[0]:
                continue
            order += 1
            entry = forms.setdefault(key, {"count": 0, "first": ref, "order": order})
            entry["count"] += 1

print(f"{len(forms)} distinct analysed forms", file=sys.stderr)

def analysis_lines(pointed, lemma, morph):
    aramaic = morph.startswith("A")
    msegs = morph[1:].split("/")
    lsegs = lemma.split("/")
    lines, parse = [], []
    for i, seg in enumerate(msegs):
        parse.append(decode(seg, aramaic))
    # prefixes: leading lemma letters
    for l in lsegs:
        if l in PREFIX:
            lines.append("Prefix " + PREFIX[l])
    main = [l for l in lsegs if l not in PREFIX]
    for l in main:
        num = re.match(r"(\d+)", l)
        if num:
            lines.extend(lemma_lines("H" + num.group(1)))
    # suffixes from morph
    for seg in msegs:
        if seg.startswith("Sp"):
            g = SUFFIX_GLOSS.get(seg[2:5])
            lines.append("Suffix: " + (g if g else pgn(seg[2:])))
        elif seg[:2] == "Sd":
            lines.append("Suffix ה: toward (direction)")
    lines.append("Parsing: " + " + ".join(p for p in parse if p))
    return lines

terms = []
seq = 0
grouped = collections.defaultdict(list)
for (cons, pointed, lemma, morph), info in forms.items():
    grouped[(cons, pointed, lemma)].append((morph, info))

for (cons, pointed, lemma), items in grouped.items():
    seq += 1
    items.sort(key=lambda x: -x[1]["count"])
    total = sum(i[1]["count"] for i in items)
    first = min((i[1] for i in items), key=lambda i: i["order"])["first"]
    lines = analysis_lines(pointed, lemma, items[0][0])
    for morph, _ in items[1:4]:
        lines.append("Also parsed: " + " + ".join(decode(s, morph.startswith("A")) for s in morph[1:].split("/")))
    lines.append(f"Occurs {total}× in the Hebrew Bible (first: {first})")
    # Yomitan v3 term: [expression, reading, defTags, rules, score, glossary, sequence, termTags]
    terms.append([cons, pointed, "", "", total, lines, seq, ""])

# dictionary-form entries
lemma_count = collections.Counter()
for (cons, pointed, lemma, morph), info in forms.items():
    for l in lemma.split("/"):
        m = re.match(r"(\d+)", l)
        if m:
            lemma_count["H" + m.group(1)] += info["count"]
for sid, s in strongs.items():
    word = unicodedata.normalize("NFC", strip_cantillation(s["word"]))
    if not word:
        continue
    seq += 1
    lines = lemma_lines(sid)
    if s["source"]:
        lines.append("Origin: " + s["source"])
    n = lemma_count.get(sid, 0)
    if n:
        lines.append(f"Occurs {n}× in the Hebrew Bible")
    cons = consonants(word).strip()
    terms.append([cons, word, "", "", n, lines, seq, ""])

print(f"{len(terms)} term rows", file=sys.stderr)

index = {
    "title": "Biblical Hebrew (OSHB + Strong's)",
    "revision": "oshb-strongs-1",
    "format": 3,
    "sequenced": True,
    "author": "Open Scriptures (OSHB, HebrewLexicon); packaged for Study Together",
    "url": "https://github.com/openscriptures/morphhb",
    "description": ("Every word form in the Westminster Leningrad Codex with its prefixes, "
                    "suffixes, parsing and Strong's definition, plus every Strong's lemma. "
                    "Look up pointed or unpointed Hebrew."),
    "attribution": ("Open Scriptures Hebrew Bible (morphhb) and Open Scriptures HebrewLexicon, "
                    "CC BY 4.0. Westminster Leningrad Codex and Strong's Hebrew Dictionary are "
                    "public domain."),
    "sourceLanguage": "he",
    "targetLanguage": "en",
}

os.makedirs(os.path.dirname(os.path.abspath(OUT)), exist_ok=True)
with zipfile.ZipFile(OUT, "w", zipfile.ZIP_DEFLATED) as z:
    z.writestr("index.json", json.dumps(index, ensure_ascii=False, indent=1))
    chunk = 10000
    for i in range(0, len(terms), chunk):
        z.writestr(f"term_bank_{i // chunk + 1}.json", json.dumps(terms[i:i + chunk], ensure_ascii=False))

print(f"wrote {OUT}", file=sys.stderr)
