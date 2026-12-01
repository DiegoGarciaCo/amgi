# Biblical Hebrew dictionary (Yomitan format)

Builds `Biblical-Hebrew.zip`, an offline dictionary the Reader imports under
**Dictionaries** (or **Add a Dictionary** in the lookup sheet).

- One entry for every word form in the Hebrew Bible (Westminster Leningrad
  Codex), prefixes and suffixes included, with the Strong's definition,
  parsing, frequency and first occurrence.
- One entry for every Strong's lemma, so typed searches of a dictionary form
  work too.
- Keys are unpointed; readings are pointed. The engine matches either, and the
  app retries pointed text without its points.

```bash
git clone --depth 1 https://github.com/openscriptures/morphhb
git clone --depth 1 https://github.com/openscriptures/HebrewLexicon
python3 build.py morphhb HebrewLexicon out/Biblical-Hebrew.zip
```

Verified with the `hoshidicts` CLI at the pinned revision: 64,734 terms import;
`בְּרֵאשִׁית`, `ויאמר`, `לְמִינוֹ`, `הָאָרֶץ` resolve.

## License

Data: Open Scriptures Hebrew Bible and Open Scriptures HebrewLexicon,
CC BY 4.0. The Westminster Leningrad Codex and Strong's Hebrew Dictionary are
public domain. Keep the attribution in `index.json` when sharing the zip.
