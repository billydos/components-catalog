package catalog_test

import (
	"slices"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

func nameKey(entity catalog.NameEntity, code, value, field string) catalog.NameKey {
	return catalog.NameKey{Entity: entity, Code: code, Value: value, Field: field}
}

func paramNames(code string, lv catalog.Localized) map[catalog.NameKey]catalog.Localized {
	return map[catalog.NameKey]catalog.Localized{nameKey(catalog.NameParameters, code, "", catalog.NameField): lv}
}

// Хранимые названия (D14): строка входа с названиями вводит код вместе
// с ними; повторное применение ничего не меняет; отсутствие ключа у
// существующего кода сохраняет названия; группа заменяется по языкам
// целиком; пустой объект снимает группу.
func TestApplyNamesLifecycle(t *testing.T) {
	base := seedSnapshot(t)
	newParam := catalog.ParameterDef{
		Code: "hfe_bias", Group: "electrical", ValueType: catalog.ValueRange,
	}
	in := catalog.Input{
		Parameters: []catalog.ParameterDef{newParam},
		Names:      paramNames("hfe_bias", catalog.Localized{"en": " hFE at bias ", "ru": "h21э при смещении"}),
	}
	out, probs := catalog.ApplyCatalog(base, in)
	if len(probs) != 0 {
		t.Fatalf("проблемы: %v", probs)
	}
	got := out.NamesOf(catalog.NameParameters, "hfe_bias", "", catalog.NameField)
	if got["en"] != "hFE at bias" || got["ru"] != "h21э при смещении" {
		t.Fatalf("названия параметра: %v (текст обрезается по trim)", got)
	}
	if again, probs := catalog.ApplyCatalog(out, in); len(probs) != 0 || !catalog.RowsEqual(out, again) {
		t.Fatalf("повторное применение меняет снимок: %v", probs)
	}

	// Строка без ключа названий — названия сохраняются (FillDefaults).
	kept, probs := catalog.ApplyCatalog(out, catalog.Input{Parameters: []catalog.ParameterDef{newParam}})
	if len(probs) != 0 || !catalog.RowsEqual(out, kept) {
		t.Fatalf("строка без названий сбросила их: %v", probs)
	}
	// Группа заменяется по языкам целиком: только ru — en уходит.
	out, probs = catalog.ApplyCatalog(out, catalog.Input{
		Parameters: []catalog.ParameterDef{newParam},
		Names:      paramNames("hfe_bias", catalog.Localized{"ru": "h21э"}),
	})
	if len(probs) != 0 {
		t.Fatalf("проблемы замены: %v", probs)
	}
	got = out.NamesOf(catalog.NameParameters, "hfe_bias", "", catalog.NameField)
	if len(got) != 1 || got["ru"] != "h21э" {
		t.Fatalf("замена группы: %v", got)
	}
	// Пустой объект снимает названия.
	cleared, probs := catalog.ApplyCatalog(out, catalog.Input{
		Parameters: []catalog.ParameterDef{newParam},
		Names:      paramNames("hfe_bias", catalog.Localized{}),
	})
	if len(probs) != 0 || cleared.NamesOf(catalog.NameParameters, "hfe_bias", "", catalog.NameField) != nil {
		t.Fatalf("пустой объект не снял названия: %v %v", cleared.Names, probs)
	}

	// Хранимое название кода сида перекрывает бандл (слой поверх бандлов).
	hfe, ok := base.Parameter("hfe")
	if !ok {
		t.Fatal("hfe отсутствует в сиде")
	}
	over, probs := catalog.ApplyCatalog(base, catalog.Input{
		Parameters: []catalog.ParameterDef{*hfe},
		Names:      paramNames("hfe", catalog.Localized{"en": "Stored name"}),
	})
	if len(probs) != 0 {
		t.Fatalf("проблемы перекрытия: %v", probs)
	}
	if got := over.NamesOf(catalog.NameParameters, "hfe", "", catalog.NameField); got["en"] != "Stored name" {
		t.Fatalf("название кода сида не сохранено: %v", got)
	}
	if catalog.RowsEqual(base, over) {
		t.Fatal("хранимое название не попало в сравнение снимков")
	}
}

// Группа, заданная входом, не перезаписывается группами снимка при
// доопределении соседних групп (FillDefaults): у единицы с хранимыми
// name и symbol вход с одним name заменяет только name.
func TestApplyNamesKeepsInputGroup(t *testing.T) {
	base := seedSnapshot(t)
	kv := catalog.UnitDef{Code: "kV"}
	withNames := func(name, symbol catalog.Localized) catalog.Input {
		return catalog.Input{
			Units: []catalog.UnitDef{kv},
			Names: map[catalog.NameKey]catalog.Localized{
				nameKey(catalog.NameUnits, "kV", "", catalog.NameField):   name,
				nameKey(catalog.NameUnits, "kV", "", catalog.SymbolField): symbol,
			},
		}
	}
	out, probs := catalog.ApplyCatalog(base, withNames(
		catalog.Localized{"en": "kilovolt", "ru": "киловольт"},
		catalog.Localized{"en": "kV", "ru": "кВ"},
	))
	if len(probs) != 0 {
		t.Fatalf("проблемы: %v", probs)
	}
	// Вход задаёт только name (одним языком): symbol переносится из снимка
	// (и не затирает name), name — ровно как во входе.
	renamed := catalog.Input{
		Units: []catalog.UnitDef{kv},
		Names: map[catalog.NameKey]catalog.Localized{
			nameKey(catalog.NameUnits, "kV", "", catalog.NameField): {"en": "kilovolt (stored)"},
		},
	}
	out, probs = catalog.ApplyCatalog(out, renamed)
	if len(probs) != 0 {
		t.Fatalf("проблемы переименования: %v", probs)
	}
	if got := out.NamesOf(catalog.NameUnits, "kV", "", catalog.NameField); len(got) != 1 || got["en"] != "kilovolt (stored)" {
		t.Fatalf("группа входа перезаписана снимком: %v", got)
	}
	if got := out.NamesOf(catalog.NameUnits, "kV", "", catalog.SymbolField); len(got) != 2 || got["ru"] != "кВ" {
		t.Fatalf("соседняя группа не перенесена: %v", got)
	}
}

// Названия enum-значений приходят с enum-значениями и уходят вместе с
// выбывшими значениями.
func TestApplyNamesEnumValues(t *testing.T) {
	base := seedSnapshot(t)
	coating := func(values ...string) []catalog.AttributeDef {
		return []catalog.AttributeDef{{
			Code: "coating", Type: catalog.AttrEnum, Kinds: []domain.Kind{domain.KindResistor},
			EnumValues: values, Active: true,
		}}
	}
	in := catalog.Input{Attributes: coating("lacquer", "enamel")}
	in.Names = map[catalog.NameKey]catalog.Localized{
		nameKey(catalog.NameAttributes, "coating", "", catalog.NameField):        {"en": "coating", "ru": "покрытие"},
		nameKey(catalog.NameAttributes, "coating", "lacquer", catalog.NameField): {"en": "lacquer", "ru": "лак"},
		nameKey(catalog.NameAttributes, "coating", "enamel", catalog.NameField):  {"en": "enamel", "ru": "эмаль"},
	}
	out, probs := catalog.ApplyCatalog(base, in)
	if len(probs) != 0 {
		t.Fatalf("проблемы: %v", probs)
	}
	if got := out.NamesOf(catalog.NameAttributes, "coating", "lacquer", catalog.NameField); got["ru"] != "лак" {
		t.Fatalf("название enum-значения: %v", got)
	}
	// Список значений замещён — название выбывшего значения уходит, прочие
	// названия сохраняются без ключей во входе.
	out2, probs := catalog.ApplyCatalog(out, catalog.Input{Attributes: coating("enamel")})
	if len(probs) != 0 {
		t.Fatalf("проблемы замены enum: %v", probs)
	}
	if out2.NamesOf(catalog.NameAttributes, "coating", "lacquer", catalog.NameField) != nil {
		t.Error("название выбывшего enum-значения осталось")
	}
	if out2.NamesOf(catalog.NameAttributes, "coating", "enamel", catalog.NameField) == nil ||
		out2.NamesOf(catalog.NameAttributes, "coating", "", catalog.NameField) == nil {
		t.Error("замена enum-значений сбросила сохранившиеся названия")
	}
}

// Нарушения названий входа — дословные сообщения: название без строки
// входа, недопустимое поле, enum-значение вне списка, неизвестный язык,
// пустой текст.
func TestValidateNamesProblems(t *testing.T) {
	cases := []struct {
		name  string
		names map[catalog.NameKey]catalog.Localized
		want  domain.MsgID
	}{
		{"нет строки входа", map[catalog.NameKey]catalog.Localized{
			nameKey(catalog.NameUnits, "MV", "", catalog.NameField): {"en": "megavolt"},
		}, domain.MsgMetaNameNoRow},
		{"поле вне подраздела", map[catalog.NameKey]catalog.Localized{
			nameKey(catalog.NameUnits, "kV", "", catalog.DescriptionField): {"en": "x"},
		}, domain.MsgMetaNameField},
		{"enum-значение у подраздела без enum", map[catalog.NameKey]catalog.Localized{
			nameKey(catalog.NameUnits, "kV", "x", catalog.NameField): {"en": "x"},
		}, domain.MsgMetaNameField},
		{"неизвестный язык", map[catalog.NameKey]catalog.Localized{
			nameKey(catalog.NameUnits, "kV", "", catalog.SymbolField): {"de": "kV"},
		}, domain.MsgMetaNameLanguage},
		{"пустой текст", map[catalog.NameKey]catalog.Localized{
			nameKey(catalog.NameUnits, "kV", "", catalog.SymbolField): {"en": "  "},
		}, domain.MsgMetaNameEmpty},
	}
	for _, c := range cases {
		in := catalog.Input{Units: []catalog.UnitDef{{Code: "kV"}}, Names: c.names}
		_, probs := catalog.ApplyCatalog(nil, in)
		if len(probs) != 1 || probs[0].MsgID != c.want {
			t.Errorf("%s: got %v, want %s", c.name, probs, c.want)
		}
	}
	// Название enum-значения, которого нет в списке атрибута.
	in := catalog.Input{
		Attributes: []catalog.AttributeDef{{Code: "coating", Type: catalog.AttrEnum, EnumValues: []string{"lacquer"}}},
		Names: map[catalog.NameKey]catalog.Localized{
			nameKey(catalog.NameAttributes, "coating", "enamel", catalog.NameField): {"en": "enamel"},
		},
	}
	if _, probs := catalog.ApplyCatalog(nil, in); len(probs) != 1 || probs[0].MsgID != domain.MsgMetaNameEnumValue {
		t.Errorf("enum-значение вне списка: got %v", probs)
	}
}

// Правило импорта: новый код обязан нести name.en; код, уже введённый
// данными (есть в снимке), — без названия во входе. Освобождение known —
// коды сида модуля (название — в бандлах): так каталог существующей базы
// обновляют полным экспортом свежей базы после обновления модуля.
func TestCheckImportNames(t *testing.T) {
	base := seedSnapshot(t)
	hfe, _ := base.Parameter("hfe")
	newParam := catalog.ParameterDef{Code: "hfe_bias", Group: "electrical", ValueType: catalog.ValueRange}
	in := catalog.Input{
		Parameters: []catalog.ParameterDef{newParam, *hfe},
		Names:      paramNames("hfe", catalog.Localized{"ru": "без английского"}),
	}
	probs := catalog.CheckImportNames(base, in, nil)
	if len(probs) != 1 || probs[0].MsgID != domain.MsgMetaNameEnRequired || probs[0].Args[1] != "hfe_bias" {
		t.Fatalf("правило импорта: %v", probs)
	}
	in.Names[nameKey(catalog.NameParameters, "hfe_bias", "", catalog.NameField)] = catalog.Localized{"en": "hFE at bias"}
	if probs := catalog.CheckImportNames(base, in, nil); len(probs) != 0 {
		t.Fatalf("с name.en правило ещё нарушено: %v", probs)
	}
	// Код, уже введённый данными, правилу не подлежит.
	introduced, probs := catalog.ApplyCatalog(base, catalog.Input{
		Parameters: []catalog.ParameterDef{newParam}, Names: paramNames("hfe_bias", catalog.Localized{"en": "hFE at bias"}),
	})
	if len(probs) != 0 {
		t.Fatalf("проблемы: %v", probs)
	}
	in2 := catalog.Input{Parameters: []catalog.ParameterDef{newParam}, Names: paramNames("hfe_bias", nil)}
	if probs := catalog.CheckImportNames(introduced, in2, nil); len(probs) != 0 {
		t.Fatalf("введённый код без названий во входе: %v", probs)
	}
	// Код сида, отсутствующий в «старой базе»: без освобождения — проблема,
	// с known — применяется (название кода несёт бандл).
	old := base.Clone()
	old.Parameters = slices.DeleteFunc(old.Parameters, func(p catalog.ParameterDef) bool {
		return p.Code == "hfe"
	})
	upgrade := catalog.Input{Parameters: []catalog.ParameterDef{*hfe}}
	if probs := catalog.CheckImportNames(old, upgrade, nil); len(probs) != 1 {
		t.Fatalf("код сида без освобождения: %v", probs)
	}
	seedCode := func(entity catalog.NameEntity, code string) bool {
		return entity == catalog.NameParameters && code == "hfe"
	}
	if probs := catalog.CheckImportNames(old, upgrade, seedCode); len(probs) != 0 {
		t.Fatalf("код сида с освобождением: %v", probs)
	}
}

// Усечение enum-списка атрибута с хранимыми названиями значений — один
// шаг и по сервисному пути (FillDefaults → ApplyCatalog → запись):
// названия выбывшего значения уходят из снимка и из строк записи.
func TestApplyNamesEnumTrimOneStep(t *testing.T) {
	base := seedSnapshot(t)
	coating := func(values ...string) catalog.AttributeDef {
		return catalog.AttributeDef{
			Code: "coating", Type: catalog.AttrEnum, Kinds: []domain.Kind{domain.KindResistor},
			EnumValues: values, Active: true,
		}
	}
	introduce := catalog.Input{Attributes: []catalog.AttributeDef{coating("lacquer", "enamel")}}
	introduce.Names = map[catalog.NameKey]catalog.Localized{
		nameKey(catalog.NameAttributes, "coating", "lacquer", catalog.NameField): {"en": "lacquer", "ru": "лак"},
		nameKey(catalog.NameAttributes, "coating", "enamel", catalog.NameField):  {"en": "enamel", "ru": "эмаль"},
	}
	out, probs := catalog.ApplyCatalog(base, introduce)
	if len(probs) != 0 {
		t.Fatalf("проблемы: %v", probs)
	}
	trim := catalog.Input{Attributes: []catalog.AttributeDef{coating("enamel")}}
	filled := catalog.FillDefaults(out, trim)
	next, probs := catalog.ApplyCatalog(out, filled)
	if len(probs) != 0 {
		t.Fatalf("усечение с названиями значений отвергнуто: %v", messages(probs))
	}
	if next.NamesOf(catalog.NameAttributes, "coating", "lacquer", catalog.NameField) != nil {
		t.Error("название выбывшего enum-значения осталось в снимке")
	}
	if next.NamesOf(catalog.NameAttributes, "coating", "enamel", catalog.NameField) == nil {
		t.Error("название сохранившегося значения потеряно")
	}
	// Строки записи: название выбывшего значения в них не попадает.
	for _, row := range filled.NameRows() {
		if row.Value == "lacquer" {
			t.Errorf("название выбывшего значения в строках записи: %+v", row)
		}
	}
	if again, probs := catalog.ApplyCatalog(next, trim); len(probs) != 0 || !catalog.RowsEqual(next, again) {
		t.Errorf("повторное усечение меняет снимок: %v", messages(probs))
	}
	// Импорт с опечаткой в enum_names (название значения, которого нет в
	// списке) отвергается.
	typo := catalog.Input{Attributes: []catalog.AttributeDef{coating("enamel")}}
	typo.Names = map[catalog.NameKey]catalog.Localized{
		nameKey(catalog.NameAttributes, "coating", "enamell", catalog.NameField): {"en": "x"},
	}
	if _, probs := catalog.ApplyCatalog(next, typo); len(probs) != 1 || probs[0].MsgID != domain.MsgMetaNameEnumValue {
		t.Errorf("опечатка в enum_names: %v", messages(probs))
	}
}

// Смена типа атрибута с локализуемого на нелокализуемый запрещена
// (значения по языкам стали бы нечитаемы); text → ltext свободен.
func TestValidateTypeChanges(t *testing.T) {
	base := seedSnapshot(t)
	ltext, _ := base.Attribute("description")
	downgraded := *ltext
	downgraded.Type = catalog.AttrText
	_, probs := catalog.ApplyCatalog(base, catalog.Input{Attributes: []catalog.AttributeDef{downgraded}})
	if len(probs) != 1 || probs[0].MsgID != domain.MsgMetaAttrLocalizedType ||
		probs[0].Message != domain.Msgf(domain.MsgMetaAttrLocalizedType, "description", "ltext", "text") {
		t.Fatalf("смена ltext → text: %v", messages(probs))
	}
	text, _ := base.Attribute("caseVariant")
	upgraded := *text
	upgraded.Type = catalog.AttrLText
	if _, probs := catalog.ApplyCatalog(base, catalog.Input{Attributes: []catalog.AttributeDef{upgraded}}); len(probs) != 0 {
		t.Fatalf("смена text → ltext отвергнута: %v", messages(probs))
	}
	// Локализуемый в локализуемый — свободно.
	list, _ := base.Attribute("notes")
	toScalar := *list
	toScalar.Type = catalog.AttrLText
	if _, probs := catalog.ApplyCatalog(base, catalog.Input{Attributes: []catalog.AttributeDef{toScalar}}); len(probs) != 0 {
		t.Fatalf("смена ltext_list → ltext отвергнута: %v", messages(probs))
	}
}

// Дословный текст нарушения названия: язык называется языком, а не полем.
func TestValidateNamesEmptyMessage(t *testing.T) {
	in := catalog.Input{
		Units: []catalog.UnitDef{{Code: "kV"}},
		Names: map[catalog.NameKey]catalog.Localized{
			nameKey(catalog.NameUnits, "kV", "", catalog.SymbolField): {"ru": "  "},
		},
	}
	_, probs := catalog.ApplyCatalog(nil, in)
	if len(probs) != 1 || probs[0].Message !=
		domain.Msgf(domain.MsgMetaNameEmpty, "units", "kV", "ru") {
		t.Fatalf("meta_name_empty: %v", messages(probs))
	}
}

// EachName отдаёт строки слоя снимка в форме Overlay.Add internal/i18n.
func TestEachNameFeedsOverlay(t *testing.T) {
	snap := seedSnapshot(t)
	snap.Names = []catalog.NameRow{
		{Entity: catalog.NameUnits, Code: "kV", Field: catalog.SymbolField, Lang: "ru", Text: "кВ"},
	}
	var rows [][6]string
	snap.EachName(func(entity, code, value, field, lang, text string) {
		rows = append(rows, [6]string{entity, code, value, field, lang, text})
	})
	if len(rows) != 1 || rows[0] != [6]string{"units", "kV", "", "symbol", "ru", "кВ"} {
		t.Fatalf("EachName: %v", rows)
	}
}

func TestPickLocalized(t *testing.T) {
	variants := []catalog.LocalizedText{{Lang: "ru", Text: s("текст")}}
	if v, ok := catalog.PickLocalized(variants, "ru"); !ok || *v.Text != "текст" {
		t.Fatalf("запрошенный язык: %v %v", v, ok)
	}
	// Нет перевода — первый доступный по реестру (непереведённый лучше пустого).
	if v, ok := catalog.PickLocalized(variants, "en"); !ok || v.Lang != "ru" {
		t.Fatalf("откат: %v %v", v, ok)
	}
	variants = append(variants, catalog.LocalizedText{Lang: "en", Text: s("text")})
	if v, _ := catalog.PickLocalized(variants, "en"); *v.Text != "text" {
		t.Fatalf("en: %v", v)
	}
	// Пустой want — первый по реестру (en), а не по порядку записи.
	if v, _ := catalog.PickLocalized(variants, ""); v.Lang != "en" {
		t.Fatalf("пустой want: %v", v)
	}
	if _, ok := catalog.PickLocalized(nil, "ru"); ok {
		t.Fatal("без вариантов успех")
	}
}

// Локализуемые значения: простая форма и форма по языкам; нарушения —
// дословные сообщения.
func TestLocalizedAttributeValues(t *testing.T) {
	snap, probs := catalog.ApplyCatalog(seedSnapshot(t), catalog.Input{
		Attributes: []catalog.AttributeDef{
			{Code: "ldesc", Type: catalog.AttrLText, Active: true},
			{Code: "lnotes", Type: catalog.AttrLTextList, Active: true},
		},
	})
	if len(probs) != 0 {
		t.Fatalf("проблемы: %v", probs)
	}
	e := catalog.NewEngine(snap)
	ok := []catalog.AttributeValue{
		{Attribute: "ldesc", Text: s("простая строка без языка")},
		{Attribute: "ldesc", Localized: []catalog.LocalizedText{
			{Lang: "ru", Text: s("текст")}, {Lang: "en", Text: s("text")},
		}},
		{Attribute: "lnotes", Texts: []string{"заметка"}},
		{Attribute: "lnotes", Localized: []catalog.LocalizedText{
			{Lang: "ru", Texts: []string{"заметка", "вторая"}},
		}},
		// Длины списков по языкам не связаны.
		{Attribute: "lnotes", Localized: []catalog.LocalizedText{
			{Lang: "ru", Texts: []string{"заметка", "вторая"}}, {Lang: "en", Texts: []string{"note"}},
		}},
	}
	for _, av := range ok {
		if probs := e.ValidateDevice(&catalog.Device{
			Kind: domain.KindTransistor, System: domain.SystemGost, Attributes: []catalog.AttributeValue{av},
		}); len(probs) != 0 {
			t.Errorf("%s: корректное значение отвергнуто: %v", av.Attribute, messages(probs))
		}
	}
	bad := []struct {
		name string
		av   catalog.AttributeValue
		want domain.MsgID
	}{
		{"обе формы сразу", catalog.AttributeValue{Attribute: "ldesc", Text: s("x"),
			Localized: []catalog.LocalizedText{{Lang: "ru", Text: s("y")}}}, domain.MsgEngineAttrLocalizedExpected},
		{"ни той, ни другой", catalog.AttributeValue{Attribute: "ldesc"}, domain.MsgEngineAttrLocalizedExpected},
		{"неизвестный язык", catalog.AttributeValue{Attribute: "ldesc",
			Localized: []catalog.LocalizedText{{Lang: "de", Text: s("x")}}}, domain.MsgEngineAttrLangUnknown},
		{"повтор языка", catalog.AttributeValue{Attribute: "ldesc", Localized: []catalog.LocalizedText{
			{Lang: "ru", Text: s("x")}, {Lang: "ru", Text: s("y")},
		}}, domain.MsgEngineAttrLangDuplicate},
		{"список вместо текста", catalog.AttributeValue{Attribute: "ldesc",
			Localized: []catalog.LocalizedText{{Lang: "ru", Texts: []string{"x"}}}}, domain.MsgEngineAttrLangTextExpected},
		{"текст вместо списка", catalog.AttributeValue{Attribute: "lnotes",
			Localized: []catalog.LocalizedText{{Lang: "ru", Text: s("x")}}}, domain.MsgEngineAttrLangTextsExpected},
		{"пустой текст языка", catalog.AttributeValue{Attribute: "ldesc",
			Localized: []catalog.LocalizedText{{Lang: "ru", Text: s("  ")}}}, domain.MsgEngineAttrLangEmpty},
		{"пустой список языка", catalog.AttributeValue{Attribute: "lnotes",
			Localized: []catalog.LocalizedText{{Lang: "ru", Texts: []string{}}}}, domain.MsgEngineAttrTextsEmpty},
		{"пустой элемент списка языка", catalog.AttributeValue{Attribute: "lnotes", Localized: []catalog.LocalizedText{
			{Lang: "ru", Texts: []string{"x", " "}},
		}}, domain.MsgEngineAttrTextsElementEmpty},
		{"повтор элемента списка языка", catalog.AttributeValue{Attribute: "lnotes", Localized: []catalog.LocalizedText{
			{Lang: "ru", Texts: []string{"x", "x"}},
		}}, domain.MsgEngineAttrTextsDuplicate},
	}
	for _, c := range bad {
		probs := e.ValidateDevice(&catalog.Device{
			Kind: domain.KindTransistor, System: domain.SystemGost, Attributes: []catalog.AttributeValue{c.av},
		})
		if len(probs) != 1 || probs[0].MsgID != c.want {
			t.Errorf("%s: got %v, want %s", c.name, messages(probs), c.want)
		}
	}
	// Локализуемый атрибут с единицей не проходит метасхему — как text.
	_, probs = catalog.ApplyCatalog(snap, catalog.Input{Attributes: []catalog.AttributeDef{
		{Code: "ldesc", Type: catalog.AttrLText, Unit: "V"},
	}})
	if len(probs) != 1 || probs[0].MsgID != domain.MsgMetaAttrUnitForbidden {
		t.Errorf("единица у ltext: %v", messages(probs))
	}
}

// Клон снимка не разделяет срез названий с оригиналом.
func TestCloneNames(t *testing.T) {
	snap := seedSnapshot(t)
	snap.Names = []catalog.NameRow{{Entity: catalog.NameUnits, Code: "kV", Field: catalog.NameField, Lang: "en", Text: "kilovolt"}}
	clone := snap.Clone()
	clone.Names[0].Text = "changed"
	if snap.Names[0].Text != "kilovolt" {
		t.Fatal("Clone разделил срез названий")
	}
}
