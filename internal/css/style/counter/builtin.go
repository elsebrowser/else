package counter

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"
)

var predefinedStyles = predefineStyles()

func predefineStyles() map[string]*Style {
	all := map[string]*Style{}
	add := func(names string, s Style) {
		s.negative[0] = cmp.Or(s.negative[0], "-")
		s.suffix = cmp.Or(s.suffix, ". ")
		s.fallback = cmp.Or(s.fallback, "decimal")
		s.first, s.predefined = 1, true
		for name := range strings.FieldsSeq(names) {
			one := s
			all[name] = &one
		}
	}
	letters := func(s string) []string { return strings.Split(s, "") }
	run := func(first rune, count int) (out []string) {
		for i := range count {
			out = append(out, string(first+rune(i)))
		}
		return out
	}
	// Symbols that stand for 1 to 9, then 10 to 90 and so on, largest first.
	tiers := func(symbols string) (out []weighted) {
		weight := 1
		for i, symbol := range strings.Fields(symbols) {
			out = append(out, weighted{weight * (i%9 + 1), symbol})
			if i%9 == 8 {
				weight *= 10
			}
		}
		slices.Reverse(out)
		return out
	}
	const comma = "、"

	for name, zero := range map[string]rune{
		"decimal": '0', "arabic-indic": 0x660, "persian": 0x6f0, "bengali": 0x9e6, "cambodian khmer": 0x17e0, "devanagari": 0x966,
		"gujarati": 0xae6, "gurmukhi": 0xa66, "kannada": 0xce6, "lao": 0xed0, "malayalam": 0xd66, "mongolian": 0x1810,
		"myanmar": 0x1040, "oriya": 0xb66, "tamil": 0xbe6, "telugu": 0xc66, "thai": 0xe50, "tibetan": 0xf20,
	} {
		add(name, Style{symbols: run(zero, 10)})
	}
	add("decimal-leading-zero", Style{symbols: run('0', 10), pad: 2, padding: "0"})
	add("cjk-decimal", Style{symbols: letters("〇一二三四五六七八九"), ranges: [][2]int{{0, endless}}, suffix: comma})

	add("lower-alpha lower-latin", Style{system: "alphabetic", symbols: run('a', 26)})
	add("upper-alpha upper-latin", Style{system: "alphabetic", symbols: run('A', 26)})
	add("lower-greek", Style{system: "alphabetic", symbols: letters("αβγδεζηθικλμνξοπρστυφχψω")})
	add("hiragana", Style{system: "alphabetic", suffix: comma, symbols: letters("あいうえおかきくけこさしすせそたちつてとなにぬねのはひふへほまみむめもやゆよらりるれろわゐゑをん")})
	add("hiragana-iroha", Style{system: "alphabetic", suffix: comma, symbols: letters("いろはにほへとちりぬるをわかよたれそつねならむうゐのおくやまけふこえてあさきゆめみしゑひもせす")})
	for _, name := range []string{"hiragana", "hiragana-iroha"} {
		var katakana []string
		for _, s := range all[name].symbols {
			r, _ := utf8.DecodeRuneInString(s)
			katakana = append(katakana, string(r+0x60))
		}
		add(strings.Replace(name, "hira", "kata", 1), Style{system: "alphabetic", suffix: comma, symbols: katakana})
	}

	for name, symbol := range map[string]string{"disc": "•", "circle": "◦", "square": "▪", "disclosure-open": "▾", "disclosure-closed": "▸"} {
		add(name, Style{system: "cyclic", symbols: []string{symbol}, suffix: " "})
	}
	add("cjk-earthly-branch", Style{system: "fixed", symbols: letters("子丑寅卯辰巳午未申酉戌亥"), suffix: comma, fallback: "cjk-decimal"})
	add("cjk-heavenly-stem", Style{system: "fixed", symbols: letters("甲乙丙丁戊己庚辛壬癸"), suffix: comma, fallback: "cjk-decimal"})

	roman := tiers("i ii iii iv v vi vii viii ix x xx xxx xl l lx lxx lxxx xc c cc ccc cd d dc dcc dccc cm m")
	add("lower-roman", Style{system: "additive", ranges: [][2]int{{1, 3999}}, additive: roman})
	upper := slices.Clone(roman)
	for i := range upper {
		upper[i].symbol = strings.ToUpper(upper[i].symbol)
	}
	add("upper-roman", Style{system: "additive", ranges: [][2]int{{1, 3999}}, additive: upper})
	add("armenian upper-armenian", Style{system: "additive", ranges: [][2]int{{1, 9999}}, additive: tiers(strings.Join(run(0x531, 36), " "))})
	add("lower-armenian", Style{system: "additive", ranges: [][2]int{{1, 9999}}, additive: tiers(strings.Join(run(0x561, 36), " "))})
	add("georgian", Style{system: "additive", ranges: [][2]int{{1, 19999}},
		additive: tiers("ა ბ გ დ ე ვ ზ ჱ თ ი კ ლ მ ნ ჲ ო პ ჟ რ ს ტ ჳ ფ ქ ღ ყ შ ჩ ც ძ წ ჭ ხ ჴ ჯ ჰ ჵ")})
	hebrew := tiers("א ב ג ד ה ו ז ח ט י כ ל מ נ ס ע פ צ ק ר ש ת")
	at := slices.IndexFunc(hebrew, func(w weighted) bool { return w.weight == 10 })
	// Fifteen and sixteen are not written with the letters of a holy name.
	hebrew = slices.Insert(hebrew, at, weighted{19, "יט"}, weighted{18, "יח"}, weighted{17, "יז"}, weighted{16, "טז"}, weighted{15, "טו"})
	var thousands []weighted
	for i, symbol := range strings.Fields("י ט ח ז ו ה ד ג ב א") {
		thousands = append(thousands, weighted{(10 - i) * 1000, symbol + "׳"})
	}
	add("hebrew", Style{system: "additive", ranges: [][2]int{{1, 10999}}, additive: append(thousands, hebrew...)})
	add("ethiopic-numeric", Style{system: "additive", ranges: [][2]int{{1, endless}}, suffix: "/ ", write: ethiopic})

	for name, s := range map[string]struct{ digits, units, negative string }{
		"japanese-informal":     {"〇 一 二 三 四 五 六 七 八 九", " 十 百 千", "マイナス"},
		"japanese-formal":       {"零 壱 弐 参 四 伍 六 七 八 九", "1 拾 百 阡", "マイナス"},
		"korean-hangul-formal":  {"영 일 이 삼 사 오 육 칠 팔 구", "1 십 백 천", "마이너스 "},
		"korean-hanja-informal": {"零 一 二 三 四 五 六 七 八 九", " 十 百 千", "마이너스 "},
		"korean-hanja-formal":   {"零 壹 貳 參 四 五 六 七 八 九", "1 拾 百 仟", "마이너스 "},
	} {
		digits, units := strings.Fields(s.digits), strings.Split(s.units, " ")
		var additive []weighted
		weight := 1000
		for tier := 3; tier >= 0; tier, weight = tier-1, weight/10 {
			for digit := 9; digit > 0; digit-- {
				symbol := digits[digit]
				if tier > 0 {
					if symbol += units[tier]; digit == 1 && units[0] == "" {
						symbol = units[tier]
					}
				}
				additive = append(additive, weighted{digit * weight, symbol})
			}
		}
		style := Style{system: "additive", ranges: [][2]int{{-9999, 9999}}, additive: append(additive, weighted{0, digits[0]}),
			negative: [2]string{s.negative}, suffix: comma, fallback: "cjk-decimal"}
		if strings.HasPrefix(name, "korean") {
			style.suffix = ", "
		}
		add(name, style)
	}
	for names, s := range map[string][3]string{
		"simp-chinese-informal":                 {"零一二三四五六七八九", "十百千", "负"},
		"simp-chinese-formal":                   {"零壹贰叁肆伍陆柒捌玖", "拾佰仟", "负"},
		"trad-chinese-informal cjk-ideographic": {"零一二三四五六七八九", "十百千", "負"},
		"trad-chinese-formal":                   {"零壹貳參肆伍陸柒捌玖", "拾佰仟", "負"},
	} {
		digits, units := letters(s[0]), letters(s[1])
		informal := strings.Contains(names, "-informal")
		add(names, Style{system: "additive", ranges: [][2]int{{-9999, 9999}}, negative: [2]string{s[2]}, suffix: comma, fallback: "cjk-decimal",
			write: func(v int) string { return chinese(v, digits, units, informal) }})
	}
	return all
}

// chinese writes a number below ten thousand. Zeros next to each other are
// written once, and not at the end.
func chinese(v int, digits, units []string, informal bool) string {
	if v == 0 {
		return digits[0]
	}
	text := ""
	zero := false
	for place, weight := 3, 1000; place >= 0; place, weight = place-1, weight/10 {
		digit := v / weight % 10
		if digit == 0 {
			zero = text != ""
			continue
		}
		if zero {
			text += digits[0]
			zero = false
		}
		if !(informal && place == 1 && digit == 1 && v < 20) {
			text += digits[digit]
		}
		if place > 0 {
			text += units[place-1]
		}
	}
	return text
}

// ethiopic writes a number in pairs of digits, with a mark after each pair
// that says what it is multiplied by.
func ethiopic(v int) string {
	if v == 1 {
		return "፩"
	}
	text := ""
	for index := 0; v > 0; index, v = index+1, v/100 {
		pair := v % 100
		group := ""
		if pair != 0 && !(pair == 1 && (v < 100 || index%2 == 1)) {
			if pair >= 10 {
				group = string(rune(0x1372 + pair/10 - 1))
			}
			if pair%10 > 0 {
				group += string(rune(0x1369 + pair%10 - 1))
			}
		}
		if index%2 == 1 && pair != 0 {
			group += "፻"
		} else if index%2 == 0 && index > 0 {
			group += "፼"
		}
		text = group + text
	}
	return text
}
