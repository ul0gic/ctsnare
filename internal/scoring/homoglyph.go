// Does:  Folds homoglyphs and look-alike digits onto the ASCII letters and digits they imitate.
// Holds: Every map value is a lowercase ASCII letter or digit, so a folded look-alike can match a lowercase keyword.

package scoring

import "strings"

// Why: The whole Unicode confusables table would over-fold legitimate text, so this map stays curated.
var confusableMap = map[rune]rune{
	'0': 'o',
	'1': 'l',
	'3': 'e',
	'4': 'a',
	'5': 's',
	'7': 't',
	'а': 'a',
	'е': 'e',
	'о': 'o',
	'р': 'p',
	'с': 'c',
	'х': 'x',
	'у': 'y',
	'ѕ': 's',
	'і': 'i',
	'ј': 'j',
	'ԁ': 'd',
	'ο': 'o',
	'α': 'a',
	'ρ': 'p',
	'ν': 'v',
	'τ': 't',
	// Why: UTS #39 confusables.txt maps each lowercase Cyrillic, Greek and fullwidth code point below to one a-z0-9.
	'б': '6',
	'г': 'r',
	'ѡ': 'w',
	'ѵ': 'v',
	'ү': 'y',
	'һ': 'h',
	'ҽ': 'e',
	'ӏ': 'l',
	'ԛ': 'q',
	'ԝ': 'w',
	'γ': 'y',
	'ι': 'i',
	'υ': 'u',
	'ϱ': 'p',
	'ϲ': 'c',
	'ϳ': 'j',
	'ϸ': 'p',
	'１': 'l', '２': '2', '３': '3', '４': '4', '５': '5',
	'６': '6', '７': '7', '８': '8', '９': '9',
	'ａ': 'a', 'ｂ': 'b', 'ｃ': 'c', 'ｄ': 'd', 'ｅ': 'e', 'ｆ': 'f', 'ｇ': 'g',
	'ｈ': 'h', 'ｉ': 'i', 'ｊ': 'j', 'ｋ': 'k', 'ｌ': 'l', 'ｎ': 'n', 'ｏ': 'o',
	'ｐ': 'p', 'ｑ': 'q', 'ｒ': 'r', 'ｓ': 's', 'ｔ': 't', 'ｕ': 'u', 'ｖ': 'v',
	'ｗ': 'w', 'ｘ': 'x', 'ｙ': 'y', 'ｚ': 'z',
	'à': 'a', 'á': 'a', 'â': 'a', 'ä': 'a', 'å': 'a',
	'è': 'e', 'é': 'e', 'ê': 'e', 'ë': 'e',
	'ì': 'i', 'í': 'i', 'î': 'i', 'ï': 'i',
	'ò': 'o', 'ó': 'o', 'ô': 'o', 'ö': 'o', 'ø': 'o',
	'ù': 'u', 'ú': 'u', 'û': 'u', 'ü': 'u',
	'ñ': 'n', 'ç': 'c',
}

func foldConfusables(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if folded, ok := confusableMap[r]; ok {
			b.WriteRune(folded)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
