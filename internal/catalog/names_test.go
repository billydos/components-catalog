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

func TestEditNameTrim(t *testing.T) {
	base := seedSnapshot(t)
	names := catalog.Localized{"ru": " Ряд "}
	in := catalog.Input{Edits: []catalog.DefinitionEdit{{
		Entity: catalog.NameParameters, Code: "nominalRow",
		Names: []catalog.NameEdit{{Field: catalog.NameField, Value: "E3", Add: names}},
	}}}
	out, probs := catalog.ApplyCatalog(base, in)
	if len(probs) != 0 {
		t.Fatal(probs)
	}
	key := catalog.EnumValueName(catalog.NameParameters, "nominalRow", "E3")
	if got := out.NamesOf(key)["ru"]; got != "Ряд" || names["ru"] != " Ряд " {
		t.Fatalf("входное название %q, сохранённое %q", names["ru"], got)
	}
	if again, probs := catalog.ApplyCatalog(out, in); len(probs) != 0 || !catalog.RowsEqual(out, again) {
		t.Fatalf("повторная правка: %v", probs)
	}
}

func TestEditLegacyName(t *testing.T) {
	// До миграции 19 в базе могло быть только русское название.
	base, probs := catalog.ApplyCatalog(seedSnapshot(t), catalog.Input{
		Units: []catalog.UnitDef{{Code: "legacy"}},
		Names: map[catalog.NameKey]catalog.Localized{
			catalog.DefinitionName(catalog.NameUnits, "legacy", catalog.NameField): {"ru": "Единица"},
		},
	})
	if len(probs) != 0 {
		t.Fatal(probs)
	}
	for _, step := range []struct {
		edit catalog.NameEdit
		ok   bool
	}{
		{edit: catalog.NameEdit{Field: catalog.NameField}, ok: true},
		{edit: catalog.NameEdit{Field: catalog.NameField, Add: catalog.Localized{"ru": "Единица"}}, ok: true},
		{edit: catalog.NameEdit{Field: catalog.NameField, Remove: []string{"en"}}, ok: true},
		{edit: catalog.NameEdit{Field: catalog.NameField, Remove: []string{"ru"}}, ok: false},
		{edit: catalog.NameEdit{Field: catalog.NameField, Add: catalog.Localized{"en": "Unit"}}, ok: true},
	} {
		in, probs := catalog.ResolveEdits(base, catalog.Input{Edits: []catalog.DefinitionEdit{{
			Entity: catalog.NameUnits, Code: "legacy", Names: []catalog.NameEdit{step.edit},
		}}})
		if len(probs) != 0 {
			t.Fatal(probs)
		}
		if probs := catalog.CheckImportNames(base, in); (len(probs) == 0) != step.ok {
			t.Errorf("правка %+v: %v", step.edit, probs)
		}
	}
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
	got := out.NamesOf(catalog.DefinitionName(catalog.NameParameters, "hfe_bias", catalog.NameField))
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
	got = out.NamesOf(catalog.DefinitionName(catalog.NameParameters, "hfe_bias", catalog.NameField))
	if len(got) != 1 || got["ru"] != "h21э" {
		t.Fatalf("замена группы: %v", got)
	}
	// Пустой объект снимает названия.
	cleared, probs := catalog.ApplyCatalog(out, catalog.Input{
		Parameters: []catalog.ParameterDef{newParam},
		Names:      paramNames("hfe_bias", catalog.Localized{}),
	})
	if len(probs) != 0 || cleared.NamesOf(catalog.DefinitionName(catalog.NameParameters, "hfe_bias", catalog.NameField)) != nil {
		t.Fatalf("пустой объект не снял названия: %v %v", cleared.Names, probs)
	}

	// Хранимое название кода сида замещает полученное от сида.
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
	if got := over.NamesOf(catalog.DefinitionName(catalog.NameParameters, "hfe", catalog.NameField)); got["en"] != "Stored name" {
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
	if got := out.NamesOf(catalog.DefinitionName(catalog.NameUnits, "kV", catalog.NameField)); len(got) != 1 || got["en"] != "kilovolt (stored)" {
		t.Fatalf("группа входа перезаписана снимком: %v", got)
	}
	if got := out.NamesOf(catalog.DefinitionName(catalog.NameUnits, "kV", catalog.SymbolField)); len(got) != 2 || got["ru"] != "кВ" {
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
	if got := out.NamesOf(catalog.EnumValueName(catalog.NameAttributes, "coating", "lacquer")); got["ru"] != "лак" {
		t.Fatalf("название enum-значения: %v", got)
	}
	// Список значений замещён — название выбывшего значения уходит, прочие
	// названия сохраняются без ключей во входе.
	out2, probs := catalog.ApplyCatalog(out, catalog.Input{Attributes: coating("enamel")})
	if len(probs) != 0 {
		t.Fatalf("проблемы замены enum: %v", probs)
	}
	if out2.NamesOf(catalog.EnumValueName(catalog.NameAttributes, "coating", "lacquer")) != nil {
		t.Error("название выбывшего enum-значения осталось")
	}
	if out2.NamesOf(catalog.EnumValueName(catalog.NameAttributes, "coating", "enamel")) == nil ||
		out2.NamesOf(catalog.DefinitionName(catalog.NameAttributes, "coating", catalog.NameField)) == nil {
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

// Правило импорта: код, которого нет в снимке, обязан нести name.en; код,
// уже введённый данными (есть в снимке), — без названия во входе.
// Освобождений нет (D15: названия каталога — только данные, бандлов
// названий нет): даже код сида модуля, отсутствующий в старой базе,
// вводится только с названием — его несёт строка файла (catalog export
// свежей базы пишет названия всех строк).
func TestCheckImportNames(t *testing.T) {
	base := seedSnapshot(t)
	hfe, _ := base.Parameter("hfe")
	newParam := catalog.ParameterDef{Code: "hfe_bias", Group: "electrical", ValueType: catalog.ValueRange}
	in := catalog.Input{
		Parameters: []catalog.ParameterDef{newParam, *hfe},
		Names:      paramNames("hfe", catalog.Localized{"en": "gain"}),
	}
	probs := catalog.CheckImportNames(base, in)
	if len(probs) != 1 || probs[0].MsgID != domain.MsgMetaNameEnRequired || probs[0].Args[1] != "hfe_bias" {
		t.Fatalf("правило импорта: %v", probs)
	}
	in.Names[nameKey(catalog.NameParameters, "hfe_bias", "", catalog.NameField)] = catalog.Localized{"en": "hFE at bias"}
	if probs := catalog.CheckImportNames(base, in); len(probs) != 0 {
		t.Fatalf("с name.en правило ещё нарушено: %v", probs)
	}
	// Обновление без ключа name сохраняет название введённого кода.
	introduced, probs := catalog.ApplyCatalog(base, catalog.Input{
		Parameters: []catalog.ParameterDef{newParam}, Names: paramNames("hfe_bias", catalog.Localized{"en": "hFE at bias"}),
	})
	if len(probs) != 0 {
		t.Fatalf("проблемы: %v", probs)
	}
	in2 := catalog.Input{Parameters: []catalog.ParameterDef{newParam}}
	if probs := catalog.CheckImportNames(introduced, in2); len(probs) != 0 {
		t.Fatalf("введённый код без названий во входе: %v", probs)
	}
	// Код сида в «старой базе» без названий — тоже только с названием.
	old := base.Clone()
	old.Parameters = slices.DeleteFunc(old.Parameters, func(p catalog.ParameterDef) bool {
		return p.Code == "hfe"
	})
	old.Names = slices.DeleteFunc(old.Names, func(r catalog.NameRow) bool { return r.Code == "hfe" })
	upgrade := catalog.Input{Parameters: []catalog.ParameterDef{*hfe}}
	if probs := catalog.CheckImportNames(old, upgrade); len(probs) != 1 || probs[0].Args[1] != "hfe" {
		t.Fatalf("код сида без name.en: %v", probs)
	}
	upgrade.Names = paramNames("hfe", catalog.Localized{"en": "hFE"})
	if probs := catalog.CheckImportNames(old, upgrade); len(probs) != 0 {
		t.Fatalf("код сида с name.en: %v", probs)
	}
}

// Усечение enum-списка атрибута с хранимыми названиями значений — один
// шаг и по сервисному пути (ApplyCatalog → FillDefaults → запись):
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
	next, probs := catalog.ApplyCatalog(out, trim)
	if len(probs) != 0 {
		t.Fatalf("усечение с названиями значений отвергнуто: %v", messages(probs))
	}
	if next.NamesOf(catalog.EnumValueName(catalog.NameAttributes, "coating", "lacquer")) != nil {
		t.Error("название выбывшего enum-значения осталось в снимке")
	}
	if next.NamesOf(catalog.EnumValueName(catalog.NameAttributes, "coating", "enamel")) == nil {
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
	typo.Names[catalog.EnumValueName(catalog.NameAttributes, "coating", "enamell")] = catalog.Localized{}
	if _, probs := catalog.ApplyCatalog(next, typo); len(probs) != 1 || probs[0].MsgID != domain.MsgMetaNameEnumValue {
		t.Errorf("очистка неизвестного значения: %v", messages(probs))
	}
}

// При смене типа сохраняются форма значения и его переводы.
func TestValidateTypeChanges(t *testing.T) {
	base := seedSnapshot(t)
	for _, tc := range []struct {
		code string
		to   catalog.AttrType
		want domain.MsgID
	}{
		{code: "caseVariant", to: catalog.AttrLText},
		{code: "spec", to: catalog.AttrLTextList},
		{code: "notes", to: catalog.AttrLTextList},
		{code: "description", to: catalog.AttrText, want: domain.MsgMetaAttrLocalizedType},
		{code: "description", to: catalog.AttrLTextList, want: domain.MsgMetaAttrTypeChange},
		{code: "notes", to: catalog.AttrLText, want: domain.MsgMetaAttrTypeChange},
		{code: "spec", to: catalog.AttrLText, want: domain.MsgMetaAttrTypeChange},
		{code: "spec", to: catalog.AttrText, want: domain.MsgMetaAttrTypeChange},
		{code: "caseVariant", to: catalog.AttrLTextList, want: domain.MsgMetaAttrTypeChange},
	} {
		t.Run(tc.code+"_"+string(tc.to), func(t *testing.T) {
			cur, ok := base.Attribute(tc.code)
			if !ok {
				t.Fatal("в сиде нет атрибута")
			}
			next := *cur
			next.Type = tc.to
			_, probs := catalog.ApplyCatalog(base, catalog.Input{Attributes: []catalog.AttributeDef{next}})
			if tc.want == "" && len(probs) == 0 {
				return
			}
			if len(probs) != 1 || probs[0].MsgID != tc.want ||
				probs[0].Message != domain.Msgf(tc.want, tc.code, string(cur.Type), string(tc.to)) {
				t.Fatalf("ожидалось %q, получено %v", tc.want, messages(probs))
			}
		})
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

// Поиск названий по снимку — то, чем транспорт разрешает названия на
// краю: точный язык, откат на en, последняя инстанция — код; канонизация
// названия в код; названия словарей, связанных с кодом. Названий вне
// снимка нет (бандлов отображаемых строк не существует).
func TestSnapshotNameLookups(t *testing.T) {
	snap, probs := catalog.ApplyCatalog(seedSnapshot(t), catalog.Input{
		Units: []catalog.UnitDef{{Code: "kV"}},
		Names: map[catalog.NameKey]catalog.Localized{
			catalog.DefinitionName(catalog.NameUnits, "kV", catalog.NameField):   {"en": "kilovolt"},
			catalog.DefinitionName(catalog.NameUnits, "kV", catalog.SymbolField): {"ru": "кВ"},
		},
	})
	if len(probs) != 0 {
		t.Fatalf("проблемы: %v", probs)
	}
	kvName := catalog.DefinitionName(catalog.NameUnits, "kV", catalog.NameField)
	kvSymbol := catalog.DefinitionName(catalog.NameUnits, "kV", catalog.SymbolField)
	if got, ok := snap.Name(kvName, "en"); !ok || got != "kilovolt" {
		t.Errorf("Name(en): %q %v", got, ok)
	}
	if _, ok := snap.Name(kvName, "ru"); ok {
		t.Error("Name(ru) для названия только на en")
	}
	// Откат на en; обратного отката (en → ru) нет: иначе код.
	if got := snap.NameIn(kvName, "ru"); got != "kilovolt" {
		t.Errorf("NameIn(ru) → en: %q", got)
	}
	if got := snap.NameIn(kvSymbol, "en"); got != "" {
		t.Errorf("NameIn(en) без en-текста: %q", got)
	}
	if got := snap.NameOrCode(kvSymbol, "ru"); got != "кВ" {
		t.Errorf("NameOrCode(ru, symbol): %q", got)
	}
	if got := snap.NameOrCode(kvSymbol, "en"); got != "kV" {
		t.Errorf("NameOrCode(en, symbol) → код: %q", got)
	}
	absent := catalog.DefinitionName(catalog.NameParameters, "absent", catalog.NameField)
	if got := snap.NameOrCode(absent, "ru"); got != "absent" {
		t.Errorf("NameOrCode неизвестного кода: %q", got)
	}
	// Названия сида читаются из снимка (после применения сида).
	kind := catalog.DefinitionName(catalog.NameKinds, "transistor", catalog.NameField)
	if got := snap.NameOrCode(kind, "ru"); got != "транзисторы" {
		t.Errorf("название класса сида: %q", got)
	}
	// Словари, связанные с кодом: названия несёт сид, объект — код реестра.
	material := catalog.DefinitionName(catalog.NameMaterials, "si", catalog.NameField)
	if got, ok := snap.Name(material, "en"); !ok || got != "silicon" {
		t.Errorf("название материала en: %q %v", got, ok)
	}
	if !snap.HasNameObject(material) || snap.HasNameObject(catalog.DefinitionName(catalog.NameMaterials, "nope", catalog.NameField)) {
		t.Error("HasNameObject словаря: код вне реестра признан объектом")
	}
	var empty *catalog.Snapshot
	if !empty.HasNameObject(material) || empty.HasNameObject(kind) {
		t.Error("HasNameObject на нулевом снимке")
	}
	if got, ok := empty.Name(material, "en"); ok || got != "" {
		t.Error("Name на нулевом снимке")
	}
	if got := empty.NameOrCode(kind, "ru"); got != "transistor" {
		t.Errorf("NameOrCode на нулевом снимке: %q", got)
	}
	// Канонизация названия в код: точный код, название любого хранимого
	// языка; вне допустимых кодов — отказ.
	codes := []string{"general_purpose", "power", "custom_ext"}
	for in, want := range map[string]string{
		"power": "power", "мощный": "power", "general purpose": "general_purpose", "custom_ext": "custom_ext",
	} {
		if code, ok := snap.CodeByName(catalog.NameCategories, in, codes); !ok || code != want {
			t.Errorf("CodeByName(категория, %q) = %q %v, ожидалось %q", in, code, ok, want)
		}
	}
	if _, ok := snap.CodeByName(catalog.NameCategories, "precision", codes); ok {
		t.Error("CodeByName канонизировал название кода вне допустимых")
	}
	if _, ok := snap.CodeByName(catalog.NameCategories, "", codes); ok {
		t.Error("CodeByName канонизировал пустое название")
	}
	if code, ok := snap.CodeByName(catalog.NameMaterials, "кремний", catalog.DictionaryCodes(catalog.NameMaterials)); !ok || code != "si" {
		t.Errorf("CodeByName(материал, «кремний») = %q %v", code, ok)
	}
	if _, ok := empty.CodeByName(catalog.NameMaterials, "кремний", catalog.DictionaryCodes(catalog.NameMaterials)); ok {
		t.Error("CodeByName на нулевом снимке нашёл название")
	}
	// Индекс строится по итоговому составу названий: название нового кода
	// видно после применения каталога.
	snap2, probs := catalog.ApplyCatalog(snap, catalog.Input{
		Units: []catalog.UnitDef{{Code: "MV"}},
		Names: map[catalog.NameKey]catalog.Localized{
			catalog.DefinitionName(catalog.NameUnits, "MV", catalog.NameField): {"en": "megavolt"},
		},
	})
	if len(probs) != 0 {
		t.Fatalf("проблемы добавления: %v", probs)
	}
	mv := catalog.DefinitionName(catalog.NameUnits, "MV", catalog.NameField)
	if got := snap2.NameOrCode(mv, "en"); got != "megavolt" {
		t.Errorf("название добавленного кода: %q", got)
	}
	// NamesOf — копия: изменение не затрагивает снимок.
	names := snap.NamesOf(kvName)
	names["en"] = "изменено"
	if got := snap.NameOrCode(kvName, "en"); got != "kilovolt" {
		t.Errorf("NamesOf вернул не копию: %q", got)
	}
}

// Словари, связанные с кодом, во входе каталога: названия принимаются
// только по кодам реестра (сид — единственный их носитель), замещаются
// по группам и не требуют строк входа; код вне реестра отвергается.
func TestApplyNamesDictionaries(t *testing.T) {
	base := seedSnapshot(t)
	in := catalog.Input{Names: map[catalog.NameKey]catalog.Localized{
		catalog.DefinitionName(catalog.NameMaterials, "si", catalog.NameField): {"en": "silicon (stored)"},
	}}
	out, probs := catalog.ApplyCatalog(base, in)
	if len(probs) != 0 {
		t.Fatalf("проблемы: %v", probs)
	}
	material := catalog.DefinitionName(catalog.NameMaterials, "si", catalog.NameField)
	if got := out.NamesOf(material); len(got) != 1 || got["en"] != "silicon (stored)" {
		t.Fatalf("название словаря не замещено: %v", got)
	}
	// Прочие названия словаря не затронуты.
	if got := out.NamesOf(catalog.DefinitionName(catalog.NameMaterials, "ge", catalog.NameField)); got["en"] != "germanium" {
		t.Errorf("соседнее название словаря потеряно: %v", got)
	}
	if again, probs := catalog.ApplyCatalog(out, in); len(probs) != 0 || !catalog.RowsEqual(out, again) {
		t.Fatalf("повторное применение меняет снимок: %v", probs)
	}
	// Код вне реестра отвергается отдельной проблемой.
	in.Names[catalog.DefinitionName(catalog.NameSubclasses, "nosuch", catalog.NameField)] = catalog.Localized{"en": "x"}
	if _, probs := catalog.ApplyCatalog(base, in); len(probs) != 1 || probs[0].MsgID != domain.MsgMetaNameDictionaryCode {
		t.Fatalf("код словаря вне реестра: %v", probs)
	}
	if probs := catalog.CheckImportNames(base, catalog.Input{Names: in.Names}); len(probs) != 0 {
		t.Fatalf("правило name.en затронуло словарь: %v", probs)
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

// Совпадение на двух языках одного кода однозначно. Название разных
// кодов неоднозначно даже при совпадении на разных языках.
func TestNameAmbiguity(t *testing.T) {
	snap := &catalog.Snapshot{Categories: []catalog.CategoryDef{{Code: "a"}, {Code: "b"}, {Code: "c"}}}
	for code, group := range map[string]catalog.Localized{
		"a": {"en": "Shared", "ru": "b"}, "b": {"ru": "Shared"}, "c": {"en": "Common", "ru": "Common"},
	} {
		for lang, text := range group {
			snap.Names = append(snap.Names, catalog.NameRow{Entity: catalog.NameCategories, Code: code, Field: catalog.NameField, Lang: lang, Text: text})
		}
	}
	if _, ok := snap.CodeByName(catalog.NameCategories, "Shared", snap.CategoryCodes()); ok {
		t.Fatal("неоднозначное название принято")
	}
	for input, want := range map[string]string{"b": "b", "Common": "c"} {
		if code, err := snap.CanonicalFilter("category", input); err != nil || code != want {
			t.Errorf("%s: %s, %v", input, code, err)
		}
	}
}
