package i18n

import "testing"

func TestParseLanguage(t *testing.T) {
	cases := []struct {
		tag  string
		want Language
		ok   bool
	}{
		{"en", En, true},
		{"EN", En, true},
		{"ru", Ru, true},
		{"ru-RU", Ru, true},
		{" en-US ", En, true},
		{"fr", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := ParseLanguage(c.tag)
		if got != c.want || ok != c.ok {
			t.Errorf("ParseLanguage(%q) = %q,%v; want %q,%v", c.tag, got, ok, c.want, c.ok)
		}
	}
}

func TestNegotiate(t *testing.T) {
	cases := []struct {
		header string
		want   Language
	}{
		{"", En},
		{"ru", Ru},
		{"ru-RU,ru;q=0.9,en;q=0.8", Ru},
		{"fr-CA,fr;q=0.9,en;q=0.8", En},
		{"fr;q=1.0, ru;q=0.5", Ru},
		{"en-GB,en;q=0.9,ru;q=0.8", En},
		{"*", En},
		{"garbage", En},
		// Пробел перед q и регистр префикса (RFC 9110 допускает «en; q=0.3»).
		{"en; q=0.3, ru", Ru},
		{"en;Q=0.3, ru", Ru},
		// q-параметр среди нескольких параметров кандидата.
		{"en; foo=bar; q=0.3, ru", Ru},
		{"en; q=0.3; foo=bar, ru", Ru},
		// q=0 — кандидат неприемлем и исключается из выбора.
		{"ru;q=0", En},
		{"ru, en; q=0", Ru},
		// Битое (не число/не конечное) и вне [0,1] q — кандидат неприемлем.
		{"en; q=nan, ru", Ru},
		{"en; q=inf, ru", Ru},
		{"en; q=2, ru", Ru},
		{"en; q=abc, ru", Ru},
		// Пробелы вокруг значения q и заголовка целиком.
		{"en; q = 0.3 , ru", Ru},
		{"  ru  ", Ru},
	}
	for _, c := range cases {
		if got := Negotiate(c.header); got != c.want {
			t.Errorf("Negotiate(%q) = %q; want %q", c.header, got, c.want)
		}
	}
}

// Невалидная локаль не паникует: публичные функции возвращают результат
// канонического en.
func TestInvalidLanguageFallback(t *testing.T) {
	bad := Language("fr")
	symbol := func(unit string) string { return unit }
	cases := []struct {
		name string
		call func(l Language) string
	}{
		{"FormatNumber", func(l Language) string { return FormatNumber(l, 1.5) }},
		{"FormatValue", func(l Language) string { return FormatValue(l, "ohm", 4700, symbol) }},
		{"Message", func(l Language) string { return Message(l, "internal_error", "x") }},
	}
	for _, c := range cases {
		want := c.call(En)
		if want == "" {
			t.Fatalf("%s: пустой en-рендер — некорректный ключ теста", c.name)
		}
		if got := c.call(bad); got != want {
			t.Errorf("%s(невалидная локаль) = %q; want en %q", c.name, got, want)
		}
	}
}
