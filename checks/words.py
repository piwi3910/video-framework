"""Compares what was heard with the script. Spelling may differ, words may not."""
import difflib
import re
import unicodedata

from num2words import num2words

# The languages Whisper knows best. Any other name lets the model work the language out itself.
LANGUAGES = {
    "arabic": "ar", "bengali": "bn", "bulgarian": "bg", "cantonese": "yue", "catalan": "ca", "chinese": "zh", "croatian": "hr", "czech": "cs",
    "danish": "da", "dutch": "nl", "english": "en", "estonian": "et", "filipino": "tl", "finnish": "fi", "flemish": "nl", "french": "fr", "german": "de",
    "greek": "el", "hebrew": "he", "hindi": "hi", "hungarian": "hu", "indonesian": "id", "italian": "it", "japanese": "ja", "korean": "ko",
    "latvian": "lv", "lithuanian": "lt", "malay": "ms", "malayalam": "ml", "mandarin": "zh", "marathi": "mr", "nepali": "ne", "norwegian": "no",
    "persian": "fa", "polish": "pl", "portuguese": "pt", "punjabi": "pa", "romanian": "ro", "russian": "ru", "serbian": "sr", "slovak": "sk",
    "slovenian": "sl", "spanish": "es", "swahili": "sw", "swedish": "sv", "tagalog": "tl", "tamil": "ta", "telugu": "te", "thai": "th",
    "tibetan": "bo", "turkish": "tr", "ukrainian": "uk", "urdu": "ur", "vietnamese": "vi", "welsh": "cy",
}


def language_code(name: str) -> str | None:
    """'English', 'en', 'en-GB' and 'British English' all give 'en'."""
    parts = re.findall(r"[a-z]+", name.lower())
    if not parts:
        return "en"
    for p in parts:
        if p in LANGUAGES:
            return LANGUAGES[p]
    return parts[0] if parts[0] in LANGUAGES.values() else None


SAME = {"mr": "mister", "mrs": "missus", "dr": "doctor", "ok": "okay", "it's": "its", "grey": "gray", "jewellery": "jewelry"}
# British and American spelling sound the same. Applied to both sides, so a wrong hit does no harm.
SPELLING = [(r"our(s|ed|ing|ite|ful)?$", r"or\1"), (r"([iy])s(e|es|ed|ing|er|ation)$", r"\1z\2"), (r"tre(s?)$", r"ter\1"), (r"ll(ed|ing|er)$", r"l\1"), (r"ence$", "ense")]
MONEY = {"$": ("dollar", "dollars"), "£": ("pound", "pounds"), "€": ("euro", "euros")}


def _say(n: str, how: str, lang: str) -> str:
    if how == "digits":
        return " ".join(num2words(int(d), lang=lang) for d in n)
    if how == "year" and not (len(n) == 4 and 1100 <= int(n) <= 2099):
        how = "cardinal"
    return num2words(int(n), lang=lang, to=how)


def _numbers(t: str, how: str, lang: str) -> str:
    if lang == "en":
        t = re.sub(r"(?<=\d),(?=\d{3}\b)", "", t)
        t = re.sub(r"\b(\d{1,2}):(\d\d)\b", lambda m: m[1] + ("" if m[2] == "00" else f" oh {m[2][1]}" if m[2][0] == "0" else f" {m[2]}"), t).replace("o'clock", " ")
        t = re.sub(r"([$£€])(\d+)", lambda m: f"{m[2]} {MONEY[m[1]][m[2] != '1']}", t).replace("%", " percent")
        t = re.sub(r"\b(\d{1,12})(?:st|nd|rd|th)\b", lambda m: num2words(int(m[1]), to="ordinal"), t)
    try:
        t = re.sub(r"\d+", lambda m: f" {_say(m[0][:15], how, lang)} ", t)
    except (NotImplementedError, OverflowError, ValueError):
        pass  # no number words for this language, so digits stay digits
    return t


def tokens(text: str, lang: str | None, how: str = "cardinal") -> list[str]:
    t = unicodedata.normalize("NFKC", text).casefold().replace("’", "'").replace("‘", "'").replace("`", "'")
    t = _numbers(t, how, lang or "")
    if lang in ("ar", "fa", "ur", "he"):  # vowel marks are optional in writing
        t = "".join(c for c in t if unicodedata.category(c) != "Mn").replace("ـ", "")
    t = "".join(c if unicodedata.category(c)[0] in "LMN" or c == "'" else " " for c in t)
    out = [w for w in (x.strip("'") for x in t.split()) if w]
    if lang != "en":
        return [w.replace("'", "") for w in out]
    done = []
    for i, w in enumerate(out):
        if w == "and" and done and done[-1] in ("hundred", "thousand"):
            continue
        if w == "a" and i + 1 < len(out) and out[i + 1] in ("hundred", "thousand"):
            w = "one"
        w = SAME.get(w, w)
        for a, b in SPELLING:
            w = re.sub(a, b, w)
        done.append(w)
    return done


def same(heard: str, expected: str, lang: str | None) -> bool:
    """Ignores spaces, so 'any more' equals 'anymore'. Tries each way to say a number."""
    ways = [{"".join(tokens(t, lang, how)) for how in ("cardinal", "year", "digits")} for t in (heard, expected)]
    return bool(ways[0] & ways[1])


def lines_of(heard: list[str], lines: list[str], lang: str | None) -> list[int | None]:
    """The script line each heard word belongs to. None where that isn't clear."""
    a, where = [], []
    for i, w in enumerate(heard):
        for t in tokens(w, lang):
            a.append(t)
            where.append(i)
    b, line = [], []
    for i, text in enumerate(lines):
        for t in tokens(text, lang):
            b.append(t)
            line.append(i)
    out: list[int | None] = [None] * len(heard)
    for m in difflib.SequenceMatcher(None, a, b, autojunk=False).get_matching_blocks():
        for k in range(m.size):
            out[where[m.a + k]] = line[m.b + k]
    known = [i for i, x in enumerate(out) if x is not None]
    for i, j in zip(known, known[1:]):
        if out[i] == out[j]:
            out[i:j] = [out[i]] * (j - i)
    return out
