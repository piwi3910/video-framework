import pytest

from words import language_code, lines_of, same


@pytest.mark.parametrize("heard, script", [
    ("I told you I would come back.", "I told you, I would come back!"),
    ("It’s 7:30, OK?", "it's seven thirty, okay"),
    ("I waited 21 days.", "I waited twenty-one days"),
    ("Since 1984.", "since nineteen eighty-four"),
    ("There were 1,250 of them.", "There were one thousand, two hundred and fifty of them"),
    ("Call 911!", "call nine one one"),
    ("The 2nd one cost $20.", "The second one cost twenty dollars"),
    ("What color is the gray one?", "What colour is the grey one?"),
    ("I realize you traveled.", "I realise you travelled"),
    ("I can't do this any more.", "I can't do this anymore."),
    ("He owes me 100 dollars.", "He owes me a hundred dollars"),
])
def test_same_words(heard, script):
    assert same(heard, script, "en")


@pytest.mark.parametrize("heard, script", [
    ("You never ask me what I wanted.", "You never asked me what I wanted."),
    ("Keep her. This is where it ends.", "This is where it ends."),
    ("We were here.", "We're here."),
    ("I can do this.", "I can't do this."),
    ("I have 12.", "I have 20."),
    ("", "Hello."),
])
def test_different_words(heard, script):
    assert not same(heard, script, "en")


def test_other_languages():
    assert same("Ich habe 21 Tage gewartet.", "ich habe einundzwanzig Tage gewartet", "de")
    assert same("J'ai 3 frères", "J’ai trois frères !", "fr")
    assert same("مرحبا", "مَرْحَبًا", "ar")
    assert not same("Du hast mich gefragt", "Du hast mich nie gefragt", "de")
    assert same("12 abc", "12 ABC", None)


def test_language_code():
    assert [language_code(x) for x in ("English", "en", "en-GB", "British English", "", "Arabic", "Klingon")] == ["en", "en", "en", "en", "en", "ar", None]


def test_words_find_their_line():
    heard = "Um I told you I would be back You never asked".split()
    got = lines_of(heard, ["I told you I would come back.", "You never asked."], "en")
    assert got == [None, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1]
