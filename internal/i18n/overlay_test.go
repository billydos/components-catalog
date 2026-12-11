package i18n

import "testing"

func newTestOverlay() Overlay {
	var o Overlay
	o.Add(EntityParameters, "hfe", "", "name", "ru", "h21э (хранимое)")
	o.Add(EntityParameters, "newParam", "", "name", "en", "New parameter")
	o.Add(EntityParameters, "newParam", "", "name", "ru", "Новый параметр")
	o.Add(EntityAttributes, "relayType", "reed", "name", "en", "reed")
	o.Add(EntityAttributes, "relayType", "reed", "name", "ru", "герконовое")
	o.Add(EntityParameters, "nominalRow", "E24", "name", "en", "E24 series")
	o.Add(EntityUnits, "kV", "", "symbol", "en", "kV")
	o.Add(EntityUnits, "kV", "", "symbol", "ru", "кВ")
	o.Add(EntityCategories, "automotive", "", "name", "en", "automotive")
	o.Add(EntityCategories, "automotive", "", "name", "ru", "автомобильный")
	o.Add(EntitySystems, "other", "", "description", "en", "no parser")
	o.Add(EntityKinds, "sensor", "", "name", "en", "Sensor")
	o.Add(EntityConditions, "Vbias", "", "name", "en", "bias voltage")
	o.Add(EntityGroups, "thermal", "", "name", "en", "thermal")
	o.Add(EntitySourceTypes, "archive", "", "name", "en", "archive copy")
	o.Add(EntityRules, "rule_x", "", "name", "en", "Rule X")
	return o
}

// Хранимое название выигрывает у бандла; отсутствие языка в хранимом —
// откат на en слоя, затем бандл, затем код.
func TestOverlayPrecedence(t *testing.T) {
	o := newTestOverlay()
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"хранимое поверх бандла (ru)", o.ParameterName(Ru, "hfe"), "h21э (хранимое)"},
		{"нет языка в слое — бандл того же языка", o.ParameterName(En, "hfe"), ParameterName(En, "hfe")},
		{"введённый данными код — слой", o.ParameterName(Ru, "newParam"), "Новый параметр"},
		{"введённый данными код — en слоя", o.ParameterName(En, "newParam"), "New parameter"},
		{"нет ни слоя, ни бандла — код", o.ParameterName(En, "absent"), "absent"},
		{"название класса", o.KindName(Ru, "sensor"), "Sensor"},
		{"символ единицы слоя", o.UnitSymbol(Ru, "kV"), "кВ"},
		{"пояснение системы", o.SystemDescription(En, "other"), "no parser"},
		{"категория", o.CategoryName(Ru, "automotive"), "автомобильный"},
		{"условие", o.ConditionName(En, "Vbias"), "bias voltage"},
		{"группа", o.GroupName(En, "thermal"), "thermal"},
		{"тип источника", o.SourceTypeName(En, "archive"), "archive copy"},
		{"правило", o.RuleDescription(En, "rule_x"), "Rule X"},
		{"невалидная локаль — en", o.ParameterName(Language("fr"), "newParam"), "New parameter"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, c.got, c.want)
		}
	}
	if o.Len() != 16 {
		t.Errorf("Len = %d, want 16", o.Len())
	}
}

// Пустой слой (нулевое значение) ведёт себя как пакетные функции —
// только бандлы.
func TestOverlayEmptyEqualsBundles(t *testing.T) {
	var o Overlay
	for _, l := range Languages() {
		if o.ParameterName(l, "hfe") != ParameterName(l, "hfe") ||
			o.UnitSymbol(l, "ohm") != UnitSymbol(l, "ohm") ||
			o.CategoryName(l, "power") != CategoryName(l, "power") {
			t.Errorf("пустой слой разошёлся с бандлами (%s)", l)
		}
	}
	if got := o.AttributeValueName(Ru, "relayType", "reed"); got != "" {
		t.Errorf("название enum-значения в пустом слое = %q", got)
	}
	if got := o.FormatValue(Ru, "ohm", 4700); got != FormatValue(Ru, "ohm", 4700) {
		t.Errorf("FormatValue пустого слоя = %q", got)
	}
}

// Add отвергает неизвестные подраздел, поле, enum-значение вне словаря,
// язык и пустой текст.
func TestOverlayAddRejects(t *testing.T) {
	var o Overlay
	bad := []struct {
		name string
		args [6]string
	}{
		{"неизвестный подраздел", [6]string{"films", "x", "", "name", "en", "y"}},
		{"неизвестное поле", [6]string{EntityKinds, "x", "", "title", "en", "y"}},
		{"symbol вне units", [6]string{EntityKinds, "x", "", FieldSymbol, "en", "y"}},
		{"description вне систем", [6]string{EntityUnits, "x", "", FieldDescription, "en", "y"}},
		{"enum-значение вне enum-подразделов", [6]string{EntityKinds, "x", "v", "name", "en", "y"}},
		{"enum-значение с иным полем", [6]string{EntityAttributes, "x", "v", FieldSymbol, "en", "y"}},
		{"неизвестный язык", [6]string{EntityKinds, "x", "", "name", "de", "y"}},
		{"пустой текст", [6]string{EntityKinds, "x", "", "name", "en", ""}},
		{"пустой код", [6]string{EntityKinds, "", "", "name", "en", "y"}},
	}
	for _, b := range bad {
		if o.Add(b.args[0], b.args[1], b.args[2], b.args[3], b.args[4], b.args[5]) {
			t.Errorf("%s: Add вернул true", b.name)
		}
	}
	if o.Len() != 0 {
		t.Errorf("после отказов в слое %d строк", o.Len())
	}
	if !o.Add(EntityUnits, "kV", "", FieldSymbol, "en", "kV") {
		t.Fatal("Add корректной строки вернул false")
	}
	if !o.Has(En, "unit.kV.symbol") {
		t.Error("строка не найдена по ключу бандла")
	}
}

// Названия enum-значений: запрошенный язык → en → «»; в бандлах их нет,
// поэтому значение без названия отображается кодом (пустая строка —
// сигнал транспорта).
func TestOverlayEnumValueNames(t *testing.T) {
	o := newTestOverlay()
	if got := o.AttributeValueName(Ru, "relayType", "reed"); got != "герконовое" {
		t.Errorf("AttributeValueName(ru) = %q", got)
	}
	if got := o.AttributeValueName(En, "relayType", "reed"); got != "reed" {
		t.Errorf("AttributeValueName(en) = %q", got)
	}
	if got := o.ParameterValueName(Ru, "nominalRow", "E24"); got != "E24 series" {
		t.Errorf("ParameterValueName(ru) без ru — откат на en: %q", got)
	}
	if got := o.AttributeValueName(Ru, "relayType", "electromagnetic"); got != "" {
		t.Errorf("значение без названия = %q", got)
	}
}

// Канонизация категории: точный код, хранимое название любого языка,
// затем бандлы; неизвестное — отказ.
func TestOverlayCategoryCode(t *testing.T) {
	o := newTestOverlay()
	codes := []string{"power", "automotive"}
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"automotive", "automotive", true},
		{"автомобильный", "automotive", true},
		{"power", "power", true},
		{"нет такой категории", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := o.CategoryCode(c.in, codes)
		if got != c.want || ok != c.ok {
			t.Errorf("CategoryCode(%q) = %q,%v; want %q,%v", c.in, got, ok, c.want, c.ok)
		}
	}
	// Бандловое название сида по-прежнему канонизируется.
	if code, ok := o.CategoryCode(CategoryName(Ru, "power"), codes); !ok || code != "power" {
		t.Errorf("бандловое название категории: %q,%v", code, ok)
	}
}

// Единица с хранимым символом выводится без инженерных приставок;
// единица сида — как FormatValue.
func TestOverlayFormatValue(t *testing.T) {
	ov := newTestOverlay()
	if got := ov.FormatValue(Ru, "kV", 5); got != "5 кВ" {
		t.Errorf("FormatValue(ru, kV) = %q", got)
	}
	if got := ov.FormatValue(Ru, "ohm", 4700); got != FormatValue(Ru, "ohm", 4700) {
		t.Errorf("FormatValue(ru, ohm) = %q", got)
	}
	// Хранимый символ у канонической единицы не отключает инженерные
	// приставки (таблицы приставок — код): значение с приставкой выводит
	// FormatValue, без приставки — символ слоя.
	ov.Add(EntityUnits, "V", "", FieldSymbol, "ru", "Вольт")
	if got := ov.FormatValue(Ru, "V", 4700); got != FormatValue(Ru, "V", 4700) {
		t.Errorf("FormatValue(ru, V, 4700) = %q, ожидалось %q", got, FormatValue(Ru, "V", 4700))
	}
	if got := ov.FormatValue(Ru, "V", 5); got != "5 Вольт" {
		t.Errorf("FormatValue(ru, V, 5) = %q", got)
	}
	if got := ov.FormatValue(En, "V", 5); got != "5 V" {
		t.Errorf("FormatValue(en, V, 5) без en в слое — бандл: %q", got)
	}
}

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
