package i18n_test

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/seed"
)

// Полнота каталога сообщений (этап 8.3, D9): каждый MsgID реестра domain
// имеет непустой формат в en (канонический) и ru; ru-каталог не содержит
// ключей вне en. Расширение реестра — форматами обоих языков тем же
// изменением.
func TestMessageCatalogCompleteness(t *testing.T) {
	ids := domain.MsgIDs()
	if len(ids) < 200 {
		t.Fatalf("реестр сообщений подозрительно мал: %d", len(ids))
	}
	for _, id := range ids {
		if !i18n.HasMessage(i18n.En, string(id)) {
			t.Errorf("en-каталог: нет формата для %q", string(id))
		}
		if !i18n.HasMessage(i18n.Ru, string(id)) {
			t.Errorf("ru-каталог: нет формата для %q", string(id))
		}
	}
	enIDs := i18n.MessageIDs()
	for _, id := range enIDs {
		if !slices.ContainsFunc(ids, func(x domain.MsgID) bool { return string(x) == id }) {
			t.Errorf("en-каталог содержит ключ %q вне реестра domain", id)
		}
		if !i18n.HasMessage(i18n.Ru, id) {
			t.Errorf("ru-каталог: нет формата для %q", id)
		}
	}
}

// formatVerbs разбирает последовательность fmt-глаголов формата: флаги,
// ширина, точность и позиционные индексы %[1]s пропускаются, %% не
// считается глаголом.
func formatVerbs(format string) []string {
	var out []string
	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			continue
		}
		if i+1 < len(format) && format[i+1] == '%' {
			i++
			continue
		}
		j := i + 1
		for j < len(format) && strings.IndexByte("+-# []0123456789.", format[j]) >= 0 {
			j++
		}
		if j < len(format) {
			out = append(out, string(format[j]))
			i = j
		}
	}
	return out
}

// Паритет форматов en/ru: последовательность fmt-глаголов совпадает —
// рассинхрон не падает, а рендерится артефактами %!s(MISSING)/
// %!d(EXTRA …) при локализованном выводе.
func TestMessageVerbParity(t *testing.T) {
	for _, id := range domain.MsgIDs() {
		en := i18n.Message(i18n.En, string(id))
		ru := i18n.Message(i18n.Ru, string(id))
		ve, vr := formatVerbs(en), formatVerbs(ru)
		if !slices.Equal(ve, vr) {
			t.Errorf("MsgID %s: глаголы en %v ≠ ru %v\n  en: %s\n  ru: %s", string(id), ve, vr, en, ru)
		}
	}
}

// positionalVerbs — позиционные спецификаторы формата %[n]s/%[n]d…
// (полное вхождение с флагами и глаголом — как ключ множества).
var positionalVerbs = regexp.MustCompile(`%\[(\d+)\][+\-# 0-9.]*[a-zA-Z]`)

// Паритет позиционных аргументов en/ru: для каждого MsgID совпадает
// множество и число позиционных спецификаторов — перевод может менять
// порядок слов (%[2]s … %[1]s), но не индексы и не их состав; рассинхрон
// индексов не ловится тестом глаголов и рендерится не теми аргументами.
func TestMessagePositionalArgParity(t *testing.T) {
	counts := func(format string) map[string]int {
		out := map[string]int{}
		for _, m := range positionalVerbs.FindAllString(format, -1) {
			out[m]++
		}
		return out
	}
	for _, id := range domain.MsgIDs() {
		en := i18n.Message(i18n.En, string(id))
		ru := i18n.Message(i18n.Ru, string(id))
		ce, cru := counts(en), counts(ru)
		if !maps.Equal(ce, cru) {
			t.Errorf("MsgID %s: позиционные спецификаторы en %v ≠ ru %v\n  en: %s\n  ru: %s",
				string(id), ce, cru, en, ru)
		}
	}
}

// Канонический рендер и локализация: подстановка аргументов, вложенные
// аргументы-сообщения, fallbackи.
func TestMessageRender(t *testing.T) {
	got := i18n.Message(i18n.En, "scanner_expected", "КТ315Б", 3, i18n.Arg("expect_hyphen"), "-")
	want := "designation «КТ315Б»: position 3: expected: hyphen, got «-»"
	if got != want {
		t.Errorf("en: %q", got)
	}
	got = i18n.Message(i18n.Ru, "scanner_expected", "КТ315Б", 3, i18n.Arg("expect_hyphen"), "-")
	want = "обозначение «КТ315Б»: позиция 3: ожидалось: дефис, получено «-»"
	if got != want {
		t.Errorf("ru: %q", got)
	}
	// Неизвестный MsgID — защитный fallback на идентификатор.
	if got := i18n.Canonical("no_such_msg", "x"); got != "no_such_msg" {
		t.Errorf("fallback: %q", got)
	}
	// Порядок слов локали: value_key_required.
	if got := i18n.Message(i18n.En, "value_key_required", "Cnom", "range", "min"); got == "" {
		t.Error("пустой рендер")
	}
}

// Инженерное форматирование значений (этап 8.4): производные единицы
// отображения и разделитель локали.
func TestFormatValue(t *testing.T) {
	cases := []struct {
		lang i18n.Language
		unit string
		v    float64
		want string
	}{
		{i18n.En, "pF", 2200000, "2.2 µF"},
		{i18n.Ru, "pF", 2200000, "2,2 мкФ"},
		{i18n.En, "ohm", 4700, "4.7 kΩ"},
		{i18n.Ru, "ohm", 4700, "4,7 кОм"},
		{i18n.En, "ohm", 100, "100 Ω"},
		{i18n.Ru, "ohm", 100, "100 Ом"},
		{i18n.En, "Hz", 1000, "1 kHz"},
		{i18n.Ru, "Hz", 1000, "1 кГц"},
		{i18n.En, "Hz", 300000000, "300 MHz"},
		{i18n.Ru, "Hz", 150000, "150 кГц"},
		{i18n.En, "mA", 0.5, "500 µA"},
		{i18n.Ru, "mA", 0.5, "500 мкА"},
		{i18n.En, "degC", 125, "125 °C"},
		{i18n.Ru, "degC", 125, "125 °C"},
		{i18n.En, "W", 0.125, "125 mW"},
		{i18n.Ru, "W", 0.125, "125 мВт"},
		{i18n.En, "", 42, "42"},
		{i18n.En, "pF", 0, "0 pF"},
		// Границы декад: округление шума мантиссы до 1000 переводит
		// значение в следующую декаду («1000 мВт» → «1 Вт»).
		{i18n.En, "mW", 999.9999996, "1 W"},
		{i18n.Ru, "mW", 999.9999996, "1 Вт"},
		{i18n.En, "ohm", 999.9999999999999, "1 kΩ"},
		{i18n.Ru, "ohm", 999.9999999999999, "1 кОм"},
		{i18n.En, "mA", 0.9999999999999999, "1 mA"},
		{i18n.Ru, "mA", 0.9999999999999999, "1 мА"},
		// Мантисса ниже порога округления вверх — декада не меняется.
		{i18n.En, "ohm", 999.9995, "999.9995 Ω"},
		{i18n.En, "ohm", 999.9, "999.9 Ω"},
		{i18n.En, "ohm", 1000, "1 kΩ"},
		// 1eN-экспоненты: порядок из shortest-представления точен.
		{i18n.En, "Hz", 999.9999, "999.9999 Hz"},
		{i18n.En, "pF", 0.0009999999, "0.001 pF"},
		{i18n.En, "pF", 1e-6, "0.000001 pF"},
	}
	// Символы единиц — данные каталога (D15): снимок сида в памяти.
	snap, probs := catalog.ApplyCatalog(nil, seed.Catalog())
	if len(probs) != 0 {
		t.Fatalf("проблемы применения сидов: %v", probs)
	}
	symbols := func(lang i18n.Language) func(unit string) string {
		return func(unit string) string {
			key := catalog.DefinitionName(catalog.NameUnits, unit, catalog.SymbolField)
			return snap.NameIn(key, string(lang))
		}
	}
	for _, c := range cases {
		if got := i18n.FormatValue(c.lang, c.unit, c.v, symbols(c.lang)); got != c.want {
			t.Errorf("FormatValue(%s, %s, %v) = %q; want %q", c.lang, c.unit, c.v, got, c.want)
		}
	}
}

// FormatValue выводит именно поданный символ — там, где единица идёт без
// приставки (нулевой порядок, ноль, единица без таблицы приставок);
// значения с приставками собирают таблицы кода.
func TestFormatValueUsesSymbol(t *testing.T) {
	symbol := func(unit string) string {
		if unit == "V" {
			return "Вольт"
		}
		return "[" + unit + "]"
	}
	cases := []struct {
		unit string
		v    float64
		want string
	}{
		{"V", 5, "5 Вольт"},
		{"V", 0, "0 Вольт"},
		{"V", 4700, "4.7 kV"}, // приставка — таблицами кода, не символом
		{"degC", 125, "125 [degC]"},
		{"", 42, "42"},
	}
	for _, c := range cases {
		if got := i18n.FormatValue(i18n.En, c.unit, c.v, symbol); got != c.want {
			t.Errorf("FormatValue(en, %s, %v) = %q; want %q", c.unit, c.v, got, c.want)
		}
	}
	// Ниль-символ не паникует: единица выводится своим кодом.
	if got := i18n.FormatValue(i18n.En, "degC", 1, nil); got != "1 degC" {
		t.Errorf("FormatValue с ниль-символом = %q", got)
	}
}

// Пин-тест синхронизации констант и реестра по исходнику messages.go:
// константа без записи в реестре рендерится сырым ключом через fallback,
// а тесты полноты бандлов этого не видят (реестр⇄бандлы проверяются,
// константа⇄реестр — нет). Новый MsgID падает здесь сразу.
func TestMessageConstantsRegistered(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "domain", "messages.go"))
	if err != nil {
		t.Fatalf("чтение исходника реестра: %v", err)
	}
	re := regexp.MustCompile(`Msg\w+\s+MsgID = "([a-z0-9_]+)"`)
	registered := make(map[string]bool, len(domain.MsgIDs()))
	for _, id := range domain.MsgIDs() {
		registered[string(id)] = true
	}
	constants := map[string]bool{}
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		id := m[1]
		constants[id] = true
		if !registered[id] {
			t.Errorf("константа %q отсутствует в реестре messagesRegistry", id)
		}
	}
	for id := range registered {
		if !constants[string(id)] {
			t.Errorf("реестр содержит %q без константы в messages.go", string(id))
		}
	}
}
