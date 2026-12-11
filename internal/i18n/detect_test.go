package i18n

import "testing"

// DetectLanguage — подсказка языка текста по преобладающему алфавиту
// (D14): кириллица → ru, латиница → en. Язык не определён («»): букв
// меньше detectMinLetters (короткая нотация, цифры), алфавиты смешаны
// поровну либо буквы вне двух алфавитов (греческие символы).
func TestDetectLanguage(t *testing.T) {
	cases := []struct {
		text string
		want Language
	}{
		{"низкочастотный мощный", Ru},
		{"мостовая выпрямительная сборка (однофазный мост)", Ru},
		{"одноразрядный семисегментный индикатор, высота знака 7,5 мм", Ru},
		{"MOSFET-транзистор", Ru},
		{"n-канал", Ru},
		{"low-frequency power", En},
		{"conductive polymer hybrid aluminum solid electrolytic", En},
		{"Darlington pair", En},
		// Нотация и короткие значения — язык не определён; порог — три
		// буквы, поэтому «npn» и длинная кириллическая нотация определяются.
		{"", ""},
		{"TO-92", ""},
		{"КТ-13", ""},
		{"npn", En},
		{"ОЖ0.467.173ТУ", Ru},
		{"±10 %", ""},
		{"1П", ""},
		// Поровну букв двух алфавитов и буквы вне алфавитов реестра.
		{"abc абв", ""},
		{"αβγ", ""},
	}
	for _, c := range cases {
		if got := DetectLanguage(c.text); got != c.want {
			t.Errorf("DetectLanguage(%q) = %q, want %q", c.text, got, c.want)
		}
	}
}
