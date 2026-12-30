package value

import "testing"

func TestResolveNumbers(t *testing.T) {
	units := &Units{
		Length: func(unit string) (float64, bool) { return RelativeLength(unit, 20, 16, 800, 600) },
		Sibling: func(count bool) int {
			if count {
				return 5
			}
			return 2
		},
	}
	for _, tc := range []struct {
		value, want string
		how         Numeric
	}{
		{"sign(1em)", "sign(1em)", Numeric{Specified: true}},
		{"progress(abs(5%), hypot(3%, 4%), 10%)", "0", Numeric{Kinds: []int{KindNumber}}},
		{"calc(1px + 2em)", "41px", Numeric{}},
		{"1in 2EM 3Q", "96px 40px 2.8346456692913384px", Numeric{}},
		{"calc(10% + 1em) auto", "calc(10% + 20px) auto", Numeric{}},
		{"calc(2.5 / 2)", "1", Numeric{Integer: true}},
		{"calc(-1.5)", "-1", Numeric{Integer: true}},
		{"calc(1px - 5px)", "0px", Numeric{Positive: true}},
		{"calc(100px * 0 / 0)", "0px", Numeric{}},
		{"calc(1em + 5px)0 max(1px, 2px)-1px", "25px 0 2px -1px", Numeric{}},
		{"rotate(calc(-infinity * 1turn))", "rotate(0deg)", Numeric{}},
		{"scale(calc(infinity * 100%))", "scale(3355440000%)", Numeric{}},
		{"calc(0px - 1 * (min(20%, 20px) - 10px))", "calc(0px - (1 * (-10px + min(20%, 20px))))", Numeric{Specified: true}},
		{"calc(infinity * 1px)", "33554400px", Numeric{}},
		{"calc(5px * 10em / 1px)", "1000px", Numeric{}},
		{"rotate(acos(-1)) scale(max(1, 2))", "rotate(180deg) scale(2)", Numeric{}},
		{"calc(sibling-index() * 10px / sibling-count())", "4px", Numeric{}},
		{"round(23px, 10px) mod(-18px, 5px) rem(-18px, 5px)", "20px 2px -3px", Numeric{}},
		{"clamp(none, 5px, 3px) hypot(3px, 4px)", "3px 5px", Numeric{}},
		{"rgb(calc(5% * 4) 0 0)", "rgb(20% 0 0)", Numeric{}},
		{"url(calc(1px)) \"1em\" #1em h1", "url(calc(1px)) \"1em\" #1em h1", Numeric{}},
		{"calc(1vh + 2px + 3%)", "calc(3% + 2px + 1vh)", Numeric{Specified: true}},
		{"min(180px, calc(80vw - 24px))", "min(180px, -24px + 80vw)", Numeric{Specified: true}},
		{"calc(1px * NaN)", "calc(NaN * 1px)", Numeric{Specified: true}},
		{"calc(20px + calc(80px))", "calc(100px)", Numeric{Specified: true}},
	} {
		if got, ok := ResolveNumbers(tc.value, units, tc.how); !ok || got != tc.want {
			t.Errorf("%s: got %q %t, want %q", tc.value, got, ok, tc.want)
		}
	}
	for _, value := range []string{"min()", "min(1px,)", "calc(1px+2px)", "calc(1px + 2)", "calc(1px * 1px)", "sin(1px)", "round(1px)", "clamp(1px, none, 2px)", "calc(1py)", "calc(1 / 1px)"} {
		if got, ok := ResolveNumbers(value, units, Numeric{}); ok {
			t.Errorf("accepted %s as %s", value, got)
		}
	}
}

func TestComputedPercentageSum(t *testing.T) {
	for src, want := range map[string]string{"calc(10% + 0px)": "10%", "calc(0px + 10%)": "10%", "calc(0% + 10px)": "calc(0% + 10px)"} {
		if l, ok := ParseLength(src, 16, 16, 800); !ok || l.CSS() != want {
			t.Errorf("%s computed to %q, want %q", src, l.CSS(), want)
		}
	}
}

func TestResolveDimension(t *testing.T) {
	units := &Units{Length: func(unit string) (float64, bool) { return 20, unit == "em" }}
	for _, tc := range []struct {
		s    string
		want float64
		kind int
	}{
		{"-1.5", -1.5, KindNumber}, {"1e2px", 100, KindLength}, {"2in", 192, KindLength},
		{"min(2em, 50px)", 40, KindLength}, {"192dpi", 2, KindResolution},
		{"max(25%, 50%)", 50, KindPercent}, {"calc(5em / 2px)", 50, KindNumber},
	} {
		if got, kind, ok := ResolveDimension(tc.s, units); !ok || got != tc.want || kind != tc.kind {
			t.Errorf("%s: got %g, kind %d, valid %t", tc.s, got, kind, ok)
		}
	}
	for _, s := range []string{"", "infinity", "3qu", "1em", "calc(2em + 1px)", "min(10px, 3s)", "calc(3) 4", "1px 2px"} {
		if _, _, ok := ResolveDimension(s, nil); ok {
			t.Errorf("resolved %q", s)
		}
	}
}
