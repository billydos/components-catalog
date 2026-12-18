package catalog_test

import (
	"slices"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

// Состав стартового каталога (03 §3–§10, §13): количества строк по разделам.
func TestSeedSnapshotCounts(t *testing.T) {
	snap := seedSnapshot(t)
	want := struct {
		units, categories, sourceTypes, conditions, groups, params, attrs, rules int
	}{40, 12, 7, 22, 3, 246, 22, 5}
	if got := len(snap.Units); got != want.units {
		t.Errorf("единиц: %d, ожидалось %d", got, want.units)
	}
	if got := len(snap.Categories); got != want.categories {
		t.Errorf("категорий: %d, ожидалось %d", got, want.categories)
	}
	if got := len(snap.SourceTypes); got != want.sourceTypes {
		t.Errorf("типов источников: %d, ожидалось %d", got, want.sourceTypes)
	}
	if got := len(snap.Conditions); got != want.conditions {
		t.Errorf("условий: %d, ожидалось %d", got, want.conditions)
	}
	if got := len(snap.Groups); got != want.groups {
		t.Errorf("групп: %d, ожидалось %d", got, want.groups)
	}
	if got := len(snap.Parameters); got != want.params {
		t.Errorf("параметров: %d, ожидалось %d", got, want.params)
	}
	if got := len(snap.Attributes); got != want.attrs {
		t.Errorf("атрибутов: %d, ожидалось %d", got, want.attrs)
	}
	if got := len(snap.Rules); got != want.rules {
		t.Errorf("правил: %d, ожидалось %d", got, want.rules)
	}
}

// Словарь категорий: расширение каталога секцией categories — upsert
// по коду, дубликаты кода отвергаются.
func TestCategoriesApply(t *testing.T) {
	base := seedSnapshot(t)
	in := catalog.Input{Categories: []catalog.CategoryDef{{Code: "automotive"}}}
	out, probs := catalog.ApplyCatalog(base, in)
	if len(probs) != 0 {
		t.Fatalf("проблемы: %v", probs)
	}
	if _, ok := out.Category("automotive"); !ok {
		t.Fatal("категория automotive не добавлена")
	}
	if _, ok := out.Category("power"); !ok {
		t.Fatal("стартовые категории потеряны")
	}
	in = catalog.Input{Categories: []catalog.CategoryDef{
		{Code: "x"}, {Code: "x"},
	}}
	if _, probs := catalog.ApplyCatalog(base, in); len(probs) != 1 {
		t.Fatalf("дубликат кода категории: %v", probs)
	}
}

// Нарушения метасхемы (03 §12) — каждая проверка даёт дословное сообщение.
func TestMetaschemaViolations(t *testing.T) {
	p := func(mutate func(*catalog.ParameterDef)) catalog.ParameterDef {
		base, ok := seedSnapshot(t).Parameter("Eta")
		if !ok {
			t.Fatal("Eta отсутствует")
		}
		row := *base
		mutate(&row)
		return row
	}
	cases := []struct {
		name string
		in   catalog.Input
		want string
	}{
		{"несуществующая единица", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) { r.Unit = "кОм" }),
		}}, "catalog: parameter «Eta»: unit «кОм» does not exist"},
		{"несуществующая группа", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) { r.Group = "no_such_group" }),
		}}, "catalog: parameter «Eta»: group «no_such_group» does not exist"},
		{"enum без значений", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) { r.ValueType = catalog.ValueEnum; r.Unit = ""; r.EnumValues = nil }),
		}}, "catalog: parameter «Eta»: type enum requires a non-empty list of values"},
		{"единица у enum", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) {
				r.ValueType = catalog.ValueEnum
				r.EnumValues = []string{"x"}
			}),
		}}, "catalog: parameter «Eta» of type enum must not have a unit"},
		{"enum-значения у численного типа", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) { r.EnumValues = []string{"x"} }),
		}}, "catalog: parameter «Eta»: enum values are allowed only for type enum"},
		{"неположительный потолок", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) { r.Ceiling = f(0) }),
		}}, "catalog: parameter «Eta»: ceiling must be positive"},
		{"отрицательный порядок", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) { r.SortOrder = -1 }),
		}}, "catalog: parameter «Eta»: sort order must be non-negative"},
		{"неизвестная градация значимости", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) { r.Priority = "critical" }),
		}}, "catalog: parameter «Eta»: priority «critical» is unknown"},
		{"неизвестный класс применимости", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) { r.Kinds = []domain.Kind{"thyristor"} }),
		}}, "catalog: parameter «Eta»: applicability kind «thyristor» does not exist"},
		{"правило атрибутов у параметра", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) { r.ValidationRule = "year_range" }),
		}}, "catalog: parameter «Eta»: rule «year_range» does not apply to parameters"},
		{"пустой набор условий", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) { r.ConditionSets = []catalog.ConditionSet{{No: 1}} }),
		}}, "catalog: parameter «Eta»: condition set 1 is empty"},
		{"несуществующее условие набора", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) {
				r.ConditionSets = []catalog.ConditionSet{{No: 1, Items: []catalog.ConditionSetItem{{Condition: "no_such", Mode: catalog.ModeRequired}}}}
			}),
		}}, "catalog: parameter «Eta»: condition set 1: condition «no_such» does not exist"},
		{"fixed_value у optional", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) {
				r.ConditionSets = []catalog.ConditionSet{{No: 1, Items: []catalog.ConditionSetItem{{Condition: "freq", Mode: catalog.ModeOptional, FixedValue: f(1)}}}}
			}),
		}}, "catalog: parameter «Eta»: condition set 1, condition «freq»: fixed_value is allowed only for a required condition"},
		{"дубликат условия в наборе", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) {
				r.ConditionSets = []catalog.ConditionSet{{No: 1, Items: []catalog.ConditionSetItem{
					{Condition: "freq", Mode: catalog.ModeOptional},
					{Condition: "freq", Mode: catalog.ModeRequired},
				}}}
			}),
		}}, "catalog: parameter «Eta»: condition set 1: duplicate condition «freq»"},
		{"дубликат номера набора условий", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) {
				r.ConditionSets = []catalog.ConditionSet{
					{No: 1, Items: []catalog.ConditionSetItem{{Condition: "freq", Mode: catalog.ModeRequired}}},
					{No: 1, Items: []catalog.ConditionSetItem{{Condition: "temp", Mode: catalog.ModeOptional}}},
				}
			}),
		}}, "catalog: parameter «Eta»: duplicate condition set number 1"},
		{"пустое enum-значение параметра", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) {
				r.ValueType = catalog.ValueEnum
				r.Unit = ""
				r.EnumValues = []string{"A", ""}
			}),
		}}, "catalog: «Eta»: enum value «» must be non-empty without leading or trailing whitespace"},
		{"дубликат enum-значения параметра", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) {
				r.ValueType = catalog.ValueEnum
				r.Unit = ""
				r.EnumValues = []string{"A", "A"}
			}),
		}}, "catalog: parameter «Eta»: duplicate enum value «A»"},
		{"дубликат класса применимости параметра", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(r *catalog.ParameterDef) {
				r.Kinds = []domain.Kind{domain.KindTransistor, domain.KindTransistor}
			}),
		}}, "catalog: parameter «Eta»: duplicate applicability kind «transistor»"},
		{"дубликат кода параметра", catalog.Input{Parameters: []catalog.ParameterDef{
			p(func(*catalog.ParameterDef) {}), p(func(*catalog.ParameterDef) {}),
		}}, "catalog: section parameters: duplicate code «Eta»"},
		{"неизвестное правило входа", catalog.Input{Rules: []catalog.RuleDef{
			{Code: "no_such_rule"},
		}}, "catalog: section validation_rules: unknown rule «no_such_rule»"},
		{"несуществующая единица условия", catalog.Input{Conditions: []catalog.ConditionDef{
			{Code: "Unew", Unit: "мкВ"},
		}}, "catalog: condition «Unew»: unit «мкВ» does not exist"},
		{"конфликт имени секции", catalog.Input{Groups: []catalog.GroupDef{
			{Code: "extra", SectionName: "ratings", SortOrder: 40},
		}}, "catalog: group «extra»: section name «ratings» is already used by group «limiting»"},
		{"код условия — зарезервированный ключ значения", catalog.Input{Conditions: []catalog.ConditionDef{
			{Code: "value"},
		}}, "catalog: condition «value»: the code is reserved by the fill format"},
		{"имя секции — служебный ключ записи", catalog.Input{Groups: []catalog.GroupDef{
			{Code: "extra", SectionName: "attributes", SortOrder: 40},
		}}, "catalog: group «extra»: section name «attributes» is reserved by the fill format"},
		{"имя секции — метка исполнения", catalog.Input{Groups: []catalog.GroupDef{
			{Code: "extra", SectionName: "label", SortOrder: 40},
		}}, "catalog: group «extra»: section name «label» is reserved by the fill format"},
		{"имя секции — секция класса корня", catalog.Input{Groups: []catalog.GroupDef{
			{Code: "extra", SectionName: "transistors", SortOrder: 40},
		}}, "catalog: group «extra»: section name «transistors» is reserved by the fill format"},
		{"класс с секцией существующей группы", catalog.Input{Kinds: []catalog.KindDef{
			{Code: "parameter"},
		}}, "catalog: group «electrical»: section name «parameters» is reserved by the fill format"},
		{"класс с секцией корневого ключа sources", catalog.Input{Kinds: []catalog.KindDef{
			{Code: "source"},
		}}, "catalog: kind «source»: section name «sources» is reserved by the fill format"},
		{"несуществующая system применимости", catalog.Input{SystemKinds: []catalog.SystemKindRef{
			{System: "din", Kind: domain.KindResistor},
		}}, "catalog: system applicability: system «din» does not exist"},
		{"несуществующий класс привязки правила", catalog.Input{KindRules: []catalog.KindRuleRef{
			{Kind: "thyristor", Rule: "cap_variant_matrix"},
		}}, "catalog: device-kind rule: kind «thyristor» does not exist"},
		{"правило параметров у класса", catalog.Input{KindRules: []catalog.KindRuleRef{
			{Kind: domain.KindDiode, Rule: "cap_dimensions_form"},
		}}, "catalog: device-kind rule (diode): rule «cap_dimensions_form» does not apply to device records"},
	}
	base := seedSnapshot(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, probs := catalog.ApplyCatalog(base, tc.in)
			hasProblem(t, probs, tc.want)
		})
	}
}

// Привязка правила класса обязана ссылаться на строку validation_rules:
// мини-каталог с классом, но без строк правил.
func TestMetaschemaKindRuleWithoutRow(t *testing.T) {
	in := catalog.Input{
		Kinds:     []catalog.KindDef{{Code: domain.KindDiode}},
		KindRules: []catalog.KindRuleRef{{Kind: domain.KindDiode, Rule: "cap_variant_matrix"}},
	}
	_, probs := catalog.ApplyCatalog(nil, in)
	hasProblem(t, probs,
		"catalog: device-kind rule (diode): rule row «cap_variant_matrix» is missing from section validation_rules")
}

// Attributes: нарушения метасхемы по типам значений и привязкам правил.
func TestMetaschemaAttributeViolations(t *testing.T) {
	base, ok := seedSnapshot(t).Attribute("description")
	if !ok {
		t.Fatal("description отсутствует")
	}
	textListWithUnit := withAttrType(yearFrom(t), catalog.AttrTextList)
	textListWithUnit.Unit = "degC"
	cases := []struct {
		name string
		in   catalog.Input
		want string
	}{
		{"unknown type атрибута", catalog.Input{Attributes: []catalog.AttributeDef{
			withAttrType(base, "string"),
		}}, "catalog: attribute «description»: unknown value type «string»"},
		{"несуществующая единица атрибута", catalog.Input{Attributes: []catalog.AttributeDef{
			withAttrUnit(yearFrom(t), "мкВ"),
		}}, "catalog: attribute «yearFrom»: unit «мкВ» does not exist"},
		{"enum атрибута без значений", catalog.Input{Attributes: []catalog.AttributeDef{
			withAttrType(base, catalog.AttrEnum),
		}}, "catalog: attribute «description»: type enum requires a non-empty list of values"},
		{"единица у text_list", catalog.Input{Attributes: []catalog.AttributeDef{
			textListWithUnit,
		}}, "catalog: attribute «yearFrom» of type text_list must not have a unit"},
		{"правило параметров у атрибута", catalog.Input{Attributes: []catalog.AttributeDef{
			withAttrRule(base, "cap_dimensions_form"),
		}}, "catalog: attribute «description»: rule «cap_dimensions_form» does not apply to attributes"},
		{"неизвестный класс применимости атрибута", catalog.Input{Attributes: []catalog.AttributeDef{
			withAttrKinds(base, domain.Kind("thyristor")),
		}}, "catalog: attribute «description»: applicability kind «thyristor» does not exist"},
		{"пробелы по краям enum-значения атрибута", catalog.Input{Attributes: []catalog.AttributeDef{
			withAttrEnumValues(base, "x", " x "),
		}}, "catalog: «description»: enum value « x » must be non-empty without leading or trailing whitespace"},
		{"дубликат enum-значения атрибута", catalog.Input{Attributes: []catalog.AttributeDef{
			withAttrEnumValues(base, "x", "x"),
		}}, "catalog: attribute «description»: duplicate enum value «x»"},
		{"дубликат класса применимости атрибута", catalog.Input{Attributes: []catalog.AttributeDef{
			withAttrKinds(base, domain.KindTransistor, domain.KindTransistor),
		}}, "catalog: attribute «description»: duplicate applicability kind «transistor»"},
	}
	snap := seedSnapshot(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, probs := catalog.ApplyCatalog(snap, tc.in)
			hasProblem(t, probs, tc.want)
		})
	}
}

func yearFrom(t *testing.T) *catalog.AttributeDef {
	t.Helper()
	base, ok := seedSnapshot(t).Attribute("yearFrom")
	if !ok {
		t.Fatal("yearFrom отсутствует")
	}
	return base
}

func withAttrType(base *catalog.AttributeDef, t catalog.AttrType) catalog.AttributeDef {
	row := *base
	row.Type = t
	return row
}

func withAttrEnumValues(base *catalog.AttributeDef, values ...string) catalog.AttributeDef {
	row := withAttrType(base, catalog.AttrEnum)
	row.EnumValues = values
	return row
}

func withAttrUnit(base *catalog.AttributeDef, unit string) catalog.AttributeDef {
	row := *base
	row.Unit = unit
	return row
}

func withAttrRule(base *catalog.AttributeDef, rule string) catalog.AttributeDef {
	row := *base
	row.ValidationRule = rule
	return row
}

func withAttrKinds(base *catalog.AttributeDef, kinds ...domain.Kind) catalog.AttributeDef {
	row := *base
	row.Kinds = kinds
	return row
}

// Применение каталога — upsert по коду (02 §5.4): обновление полей,
// замещение enum-значений/наборов условий/применимости целиком,
// добавление новых строк, деактивация вместо удаления.
func TestApplyCatalogUpsert(t *testing.T) {
	snap := seedSnapshot(t)

	t.Run("обновление потолка", func(t *testing.T) {
		row, _ := snap.Parameter("Eta")
		updated := *row
		updated.Ceiling = f(90)
		out, probs := catalog.ApplyCatalog(snap, catalog.Input{Parameters: []catalog.ParameterDef{updated}})
		if len(probs) != 0 {
			t.Fatalf(" got: %v", messages(probs))
		}
		got, _ := out.Parameter("Eta")
		if got.Ceiling == nil || *got.Ceiling != 90 {
			t.Fatalf("потолок не обновлён: %v", got.Ceiling)
		}
	})

	t.Run("применимость замещается целиком", func(t *testing.T) {
		row, _ := snap.Parameter("Tolerance")
		updated := *row
		updated.Kinds = []domain.Kind{domain.KindResistor}
		out, probs := catalog.ApplyCatalog(snap, catalog.Input{Parameters: []catalog.ParameterDef{updated}})
		if len(probs) != 0 {
			t.Fatalf(" got: %v", messages(probs))
		}
		got, _ := out.Parameter("Tolerance")
		if got.AppliesTo(domain.KindCapacitor) {
			t.Fatal("применимость Tolerance к конденсаторам должна быть снята замещением")
		}
		if !got.AppliesTo(domain.KindResistor) {
			t.Fatal("применимость Tolerance к резисторам потеряна")
		}
	})

	t.Run("enum замещается целиком", func(t *testing.T) {
		row, _ := snap.Parameter("TCC")
		updated := *row
		updated.EnumValues = []string{"МП0", "Н90"}
		out, probs := catalog.ApplyCatalog(snap, catalog.Input{Parameters: []catalog.ParameterDef{updated}})
		if len(probs) != 0 {
			t.Fatalf(" got: %v", messages(probs))
		}
		got, _ := out.Parameter("TCC")
		if !slices.Equal(got.EnumValues, []string{"МП0", "Н90"}) {
			t.Fatalf("enum не замещён: %v", got.EnumValues)
		}
	})

	t.Run("незаданный sort_order параметра сохраняется", func(t *testing.T) {
		row, ok := snap.Parameter("hfe")
		if !ok || row.SortOrder == 0 {
			t.Fatal("сид hfe без sort_order — проверка стала бы вакуантной")
		}
		updated := *row
		updated.SortOrder = 0
		out, probs := catalog.ApplyCatalog(snap, catalog.Input{Parameters: []catalog.ParameterDef{updated}})
		if len(probs) != 0 {
			t.Fatalf(" got: %v", messages(probs))
		}
		got, _ := out.Parameter("hfe")
		if got.SortOrder != row.SortOrder {
			t.Fatalf("sort_order hfe: %d, ожидался сохранённый %d", got.SortOrder, row.SortOrder)
		}
	})

	t.Run("незаданный sort_order атрибута сохраняется", func(t *testing.T) {
		row, ok := snap.Attribute("notes")
		if !ok || row.SortOrder == 0 {
			t.Fatal("сид notes без sort_order — проверка стала бы вакуантной")
		}
		updated := *row
		updated.SortOrder = 0
		out, probs := catalog.ApplyCatalog(snap, catalog.Input{Attributes: []catalog.AttributeDef{updated}})
		if len(probs) != 0 {
			t.Fatalf(" got: %v", messages(probs))
		}
		got, _ := out.Attribute("notes")
		if got.SortOrder != row.SortOrder {
			t.Fatalf("sort_order notes: %d, ожидался сохранённый %d", got.SortOrder, row.SortOrder)
		}
	})

	t.Run("незаданный sort_order группы сохраняется", func(t *testing.T) {
		cur, ok := snap.Group("electrical")
		if !ok || cur.SortOrder == 0 {
			t.Fatal("сид группы electrical без sort_order — проверка стала бы вакуантной")
		}
		out, probs := catalog.ApplyCatalog(snap, catalog.Input{Groups: []catalog.GroupDef{
			{Code: "electrical", SectionName: cur.SectionName},
		}})
		if len(probs) != 0 {
			t.Fatalf(" got: %v", messages(probs))
		}
		got, _ := out.Group("electrical")
		if got.SortOrder != cur.SortOrder {
			t.Fatalf("sort_order electrical: %d, ожидался сохранённый %d", got.SortOrder, cur.SortOrder)
		}
	})

	t.Run("явный sort_order применяется", func(t *testing.T) {
		row, ok := snap.Parameter("hfe")
		if !ok {
			t.Fatal("сид hfe потерян — переопределять нечего")
		}
		updated := *row
		updated.SortOrder = 999
		out, probs := catalog.ApplyCatalog(snap, catalog.Input{Parameters: []catalog.ParameterDef{updated}})
		if len(probs) != 0 {
			t.Fatalf(" got: %v", messages(probs))
		}
		got, _ := out.Parameter("hfe")
		if got.SortOrder != 999 {
			t.Fatalf("sort_order hfe: %d, ожидался явный 999", got.SortOrder)
		}
	})

	t.Run("применимость систем — только добавление", func(t *testing.T) {
		out, probs := catalog.ApplyCatalog(snap, catalog.Input{SystemKinds: []catalog.SystemKindRef{
			{System: domain.SystemGost, Kind: domain.KindDiode},
		}})
		if len(probs) != 0 {
			t.Fatalf(" got: %v", messages(probs))
		}
		if len(out.SystemKinds) != len(snap.SystemKinds) {
			t.Fatal("повторная привязка не должна дублировать строку")
		}
	})

	t.Run("исходный снимок не мутирует", func(t *testing.T) {
		row, _ := snap.Parameter("TCC")
		updated := *row
		updated.EnumValues = []string{"МП0"}
		catalog.ApplyCatalog(snap, catalog.Input{Parameters: []catalog.ParameterDef{updated}})
		got, _ := snap.Parameter("TCC")
		if len(got.EnumValues) != 37 {
			t.Fatalf("исходный снимок изменён: %d значений", len(got.EnumValues))
		}
	})
}

// Ранний выход: при проблемах самопроверки вход не переносится в снимок
// вовсе — итоговый вердикт (непустой список проблем, отказ целиком)
// не меняется, «частичное применение запрещено» выполняется дословно.
func TestApplyCatalogSelfProblemsSkipApply(t *testing.T) {
	snap := seedSnapshot(t)
	in := catalog.Input{
		Parameters: []catalog.ParameterDef{
			{Code: "NewP", Group: "electrical", Unit: "no_such_unit",
				ValueType: catalog.ValueAtMost, SortOrder: 480, Active: true},
			{Code: "NewP", Group: "electrical", Unit: "V",
				ValueType: catalog.ValueAtMost, SortOrder: 480, Active: true},
		},
	}
	out, probs := catalog.ApplyCatalog(snap, in)
	hasProblem(t, probs, "catalog: section parameters: duplicate code «NewP»")
	if _, ok := out.Parameter("NewP"); ok {
		t.Fatal("вход с проблемами самопроверки перенесён в снимок")
	}
	if _, ok := snap.Parameter("NewP"); ok {
		t.Fatal("исходный снимок изменён")
	}
	// Тот же вход без дубликата доходит до метасхемы: вердикт по-прежнему
	// непустой список проблем — поведение отказа не зависит от пути.
	_, probs = catalog.ApplyCatalog(snap, catalog.Input{Parameters: in.Parameters[:1]})
	hasProblem(t, probs, "catalog: parameter «NewP»: unit «no_such_unit» does not exist")
}

// Инвариант «провалидировано = записано»: батч-вставки каталога пишут
// строки с уникальными ключами (ON CONFLICT молча отбрасывает вторую
// строку повтора), поэтому повторы в подсписках строки входа — условия
// одного набора, enum-значения, классы применимости — отвергаются
// применением целиком, а не урезаются при записи.
func TestApplyCatalogRejectsSublistDuplicates(t *testing.T) {
	snap := seedSnapshot(t)
	in := catalog.Input{Parameters: []catalog.ParameterDef{
		{Code: "DupP", Group: "electrical", ValueType: catalog.ValueEnum,
			SortOrder: 490, Active: true,
			EnumValues: []string{"A", "A"},
			Kinds:      []domain.Kind{domain.KindTransistor, domain.KindTransistor},
			ConditionSets: []catalog.ConditionSet{
				{No: 1, Items: []catalog.ConditionSetItem{
					{Condition: "freq", Mode: catalog.ModeRequired},
					{Condition: "freq", Mode: catalog.ModeOptional},
				}},
				{No: 1, Items: []catalog.ConditionSetItem{
					{Condition: "temp", Mode: catalog.ModeOptional},
				}},
			}},
	}}
	out, probs := catalog.ApplyCatalog(snap, in)
	hasProblem(t, probs, "catalog: parameter «DupP»: condition set 1: duplicate condition «freq»")
	hasProblem(t, probs, "catalog: parameter «DupP»: duplicate condition set number 1")
	hasProblem(t, probs, "catalog: parameter «DupP»: duplicate enum value «A»")
	hasProblem(t, probs, "catalog: parameter «DupP»: duplicate applicability kind «transistor»")
	if _, ok := out.Parameter("DupP"); ok {
		t.Fatal("вход с повторами перенесён в снимок")
	}
	if _, ok := snap.Parameter("DupP"); ok {
		t.Fatal("исходный снимок изменён")
	}
}

// Негативный контроль проверок повторов: легитимные входы не отвергаются —
// одно и то же условие в разных наборах, одно и то же enum-значение у
// разных параметров, класс без коллизии секции с ключами корня.
func TestApplyCatalogAllowsDistinctSublists(t *testing.T) {
	snap := seedSnapshot(t)
	p := func(code string, sets ...catalog.ConditionSet) catalog.ParameterDef {
		return catalog.ParameterDef{Code: code, Group: "electrical",
			ValueType: catalog.ValueEnum, SortOrder: 490, Active: true,
			EnumValues: []string{"A", "B"}, ConditionSets: sets}
	}
	cases := []struct {
		name string
		in   catalog.Input
	}{
		{"одно условие в разных наборах", catalog.Input{Parameters: []catalog.ParameterDef{
			p("NewP",
				catalog.ConditionSet{No: 1, Items: []catalog.ConditionSetItem{{Condition: "freq", Mode: catalog.ModeRequired}}},
				catalog.ConditionSet{No: 2, Items: []catalog.ConditionSetItem{{Condition: "freq", Mode: catalog.ModeOptional}}}),
		}}},
		{"одно enum-значение у разных параметров", catalog.Input{Parameters: []catalog.ParameterDef{
			p("NewP1"), p("NewP2"),
		}}},
		{"класс без коллизии секции корня", catalog.Input{Kinds: []catalog.KindDef{
			{Code: "sensor"},
		}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, probs := catalog.ApplyCatalog(snap, tc.in)
			if len(probs) != 0 {
				t.Fatalf("легитимный вход отвергнут: %v", messages(probs))
			}
		})
	}
}

// Критерий этапа 2: расширение каталога только вставкой строк — новый
// параметр с новым условием и новой единицей — проходит end-to-end
// (применение → метасхема → валидация значений) без правки кода.
func TestCatalogExtensionEndToEnd(t *testing.T) {
	snap := seedSnapshot(t)
	extension := catalog.Input{
		Units: []catalog.UnitDef{{Code: "V_per_us"}},
		Conditions: []catalog.ConditionDef{
			{Code: "Ugs", Unit: "V"},
			{Code: "Rg_ext", Unit: "ohm"},
		},
		Parameters: []catalog.ParameterDef{
			{Code: "UgsThr", Group: "electrical",
				Unit: "V", ValueType: catalog.ValueRange, SortOrder: 460, Active: true,
				Kinds: []domain.Kind{domain.KindTransistor},
				ConditionSets: []catalog.ConditionSet{
					{No: 1, Items: []catalog.ConditionSetItem{
						{Condition: "Vce", Mode: catalog.ModeRequired},
						{Condition: "Rg_ext", Mode: catalog.ModeOptional},
					}},
				}},
			{Code: "dUdt", Group: "electrical", Unit: "V_per_us",
				ValueType: catalog.ValueAtMost, SortOrder: 470, Active: true},
		},
	}
	out, probs := catalog.ApplyCatalog(snap, extension)
	if len(probs) != 0 {
		t.Fatalf("расширение каталога: %v", messages(probs))
	}
	e := catalog.NewEngine(out)
	d := catalog.Device{
		Kind: domain.KindTransistor, System: domain.SystemGost, Designation: "2П798Г",
		Values: []catalog.ParameterValue{
			{Parameter: "UgsThr", Section: "parameters", Min: f(2), Max: f(4),
				Conditions: []catalog.ConditionValue{{Condition: "Vce", Value: 10}, {Condition: "Rg_ext", Value: 100}}},
			{Parameter: "dUdt", Section: "parameters", Max: f(500)},
		},
	}
	if probs := e.ValidateDevice(&d); len(probs) != 0 {
		t.Fatalf("значения нового каталога: %v", messages(probs))
	}
	// Старые определения не пострадали.
	old := catalog.Device{
		Kind: domain.KindDiode, System: domain.SystemGost, Designation: "КД522Б",
		Values: []catalog.ParameterValue{
			{Parameter: "Vf", Section: "parameters", Max: f(1),
				Conditions: []catalog.ConditionValue{{Condition: "If", Value: 10}}},
		},
	}
	if probs := e.ValidateDevice(&old); len(probs) != 0 {
		t.Fatalf("старые значения: %v", messages(probs))
	}
	// Условия нового параметра работают: постороннее условие запрещено.
	d.Values[0].Conditions = append(d.Values[0].Conditions, catalog.ConditionValue{Condition: "Ic", Value: 1})
	if probs := e.ValidateDevice(&d); len(probs) == 0 {
		t.Fatal("постороннее условие не отвергнуто")
	}
}
