package service

import (
	"context"
	"slices"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

// suiteCatalogEnumNames — хранимые названия enum-значений по сервисному
// пути: ввод с названиями, усечение списка одним шагом (название выбывшего
// значения уходит из хранилища), идемпотентность; код не из сида без
// name.en не вводится.
func suiteCatalogEnumNames(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	cat := app.Services().Catalog
	coating := func(values ...string) catalog.AttributeDef {
		return catalog.AttributeDef{
			Code: "coating", Type: catalog.AttrEnum, Kinds: []domain.Kind{domain.KindResistor},
			EnumValues: values, Active: true,
		}
	}
	nameKey := catalog.NameKey{Entity: catalog.NameAttributes, Code: "coating", Field: catalog.NameField}
	lacquer := catalog.NameKey{Entity: catalog.NameAttributes, Code: "coating", Value: "lacquer", Field: catalog.NameField}
	enamel := catalog.NameKey{Entity: catalog.NameAttributes, Code: "coating", Value: "enamel", Field: catalog.NameField}

	changed, err := cat.Import(ctx, catalog.Input{
		Attributes: []catalog.AttributeDef{coating("lacquer", "enamel")},
		Names: map[catalog.NameKey]catalog.Localized{
			nameKey: {"en": "coating", "ru": "покрытие"},
			lacquer: {"en": "lacquer", "ru": "лак"},
			enamel:  {"en": "enamel", "ru": "эмаль"},
		},
	})
	if err != nil || !changed {
		t.Fatalf("введение: changed=%v err=%v", changed, err)
	}
	snap, err := cat.Snapshot(ctx)
	if err != nil || snap.NamesOf(catalog.EnumValueName(catalog.NameAttributes, "coating", "lacquer"))["ru"] != "лак" {
		t.Fatalf("названия после введения: %v", err)
	}
	// Усечение списка одним шагом.
	changed, err = cat.Import(ctx, catalog.Input{Attributes: []catalog.AttributeDef{coating("enamel")}})
	if err != nil || !changed {
		t.Fatalf("усечение: changed=%v err=%v", changed, err)
	}
	snap, err = cat.Snapshot(ctx)
	if err != nil {
		t.Fatalf("снимок: %v", err)
	}
	if snap.NamesOf(catalog.EnumValueName(catalog.NameAttributes, "coating", "lacquer")) != nil {
		t.Error("название выбывшего enum-значения осталось в хранилище")
	}
	if snap.NamesOf(catalog.EnumValueName(catalog.NameAttributes, "coating", "enamel"))["ru"] != "эмаль" ||
		snap.NamesOf(catalog.DefinitionName(catalog.NameAttributes, "coating", catalog.NameField))["ru"] != "покрытие" {
		t.Error("усечение сбросило названия сохранившихся значений")
	}
	if changed, err = cat.Import(ctx, catalog.Input{Attributes: []catalog.AttributeDef{coating("enamel")}}); err != nil || changed {
		t.Fatalf("повторное усечение: changed=%v err=%v", changed, err)
	}
	// Прямой вызов Go API проходит ту же проверку, что и импорт файла.
	changed, err = cat.Import(ctx, catalog.Input{
		Attributes: []catalog.AttributeDef{coating("enamel")},
		Names:      map[catalog.NameKey]catalog.Localized{nameKey: {"ru": "эмаль"}},
	})
	if de, ok := domain.AsError(err); changed || !ok || de.MsgID != domain.MsgMetaNameEnMissing {
		t.Fatalf("замена названия без name.en: changed=%v err=%v", changed, err)
	}
	// Код не из сида без name.en не вводится.
	_, err = cat.Import(ctx, catalog.Input{
		Attributes: []catalog.AttributeDef{{Code: "finish", Type: catalog.AttrText, Active: true}},
	})
	if de, ok := domain.AsError(err); !ok || de.MsgID != domain.MsgMetaNameEnRequired {
		t.Fatalf("новый код без name.en: %v", err)
	}
	// Смена типа локализуемого атрибута на нелокализуемый запрещена.
	_, err = cat.Import(ctx, catalog.Input{Attributes: []catalog.AttributeDef{
		{Code: "description", Type: catalog.AttrText, Active: true, SortOrder: 10},
	}})
	if de, ok := domain.AsError(err); !ok || de.MsgID != domain.MsgMetaAttrLocalizedType {
		t.Fatalf("смена ltext → text: %v", err)
	}
}

// Названия стартового каталога — данные (D15): пустая база при открытии
// получает названия всех кодов сида на обоих языках (бандлов названий
// каталога нет); правило импорта освобождений не знает — код, которого
// нет в снимке, вводится только с name.en, даже если это код сида.
func TestSeedNamesStored(t *testing.T) {
	ctx := context.Background()
	app := openSuiteApp(t, memoryConfig)
	snap, err := app.Snapshot(ctx)
	if err != nil {
		t.Fatalf("снимок: %v", err)
	}
	seedSnap, err := SeedSnapshot()
	if err != nil {
		t.Fatalf("снимок сида: %v", err)
	}
	if len(seedSnap.Names) == 0 {
		t.Fatal("сид без названий определений")
	}
	for _, r := range seedSnap.Names {
		if got := snap.NamesOf(r.Key()); got == nil || got[r.Lang] != r.Text {
			t.Errorf("%+v %s: название сида не перенесено: %v", r.Key(), r.Lang, got)
		}
	}
	if len(snap.Names) != len(seedSnap.Names) {
		t.Errorf("строк названий %d, в сиде %d", len(snap.Names), len(seedSnap.Names))
	}
	// Импорт строки сида без названия в базу, где кода нет, отвергается.
	old := snap.Clone()
	old.Kinds = slices.DeleteFunc(old.Kinds, func(k catalog.KindDef) bool { return k.Code == domain.KindRelay })
	relay := catalog.Input{Kinds: []catalog.KindDef{{Code: domain.KindRelay}}}
	if probs := catalog.CheckImportNames(old, relay); len(probs) != 1 || probs[0].MsgID != domain.MsgMetaNameEnRequired {
		t.Fatalf("код сида без name.en: %v", probs)
	}
	relay.Names = map[catalog.NameKey]catalog.Localized{
		{Entity: catalog.NameKinds, Code: string(domain.KindRelay), Field: catalog.NameField}: {"en": "relay"},
	}
	if probs := catalog.CheckImportNames(old, relay); len(probs) != 0 {
		t.Fatalf("код сида с name.en: %v", probs)
	}
}

// suiteLocalizedAttributes — локализуемые атрибуты (D14): значение без
// языка (простая строка — файлы прежнего формата) и варианты по языкам;
// карточка отдаёт варианты по языкам (запись и исполнение); повторный
// upsert с иным порядком языков — Skipped; замена простой формой снимает
// варианты; фильтр атрибута совпадает с текстом любого языка; колонка
// поиска отдаёт варианты по языкам; нарушения формы — дословные сообщения.
func suiteLocalizedAttributes(t *testing.T, factory configFactory) {
	ctx := context.Background()
	app := openSuiteApp(t, factory)
	svc := app.Services().Devices

	attrOf := func(attributes []CardAttribute, code string) CardAttribute {
		t.Helper()
		for _, a := range attributes {
			if a.Code == code {
				return a
			}
		}
		t.Fatalf("атрибут %s отсутствует", code)
		return CardAttribute{}
	}
	base := []catalog.AttributeValue{
		attrText("structure", "pnp"),
		attrText("description", "низкочастотный"),
		attrTexts("notes", "заметка один", "заметка два"),
	}
	plain := DeviceInput{
		Name:       "МП39",
		System:     domain.SystemOther,
		Kind:       domain.KindTransistor,
		Attributes: base,
		Sections: []SectionInput{
			section("parameters", pvRange("hfe", 20, 50, cond("Vce", 5), cond("Ic", 5))),
			section("ratings", pvExact("VceoMax", 15), pvExact("PcMax", 150)),
		},
	}
	if out := mustUpsert(t, svc, plain); out != OutcomeAdded {
		t.Fatalf("исход: %s, ожидался Added", out)
	}
	card, ok, err := svc.Get(ctx, "transistor", "МП39")
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if a := attrOf(card.Attributes, "description"); a.Text == nil || *a.Text != "низкочастотный" || a.Localized != nil {
		t.Fatalf("простая форма: %+v", a)
	}

	// Варианты по языкам: длины списков по языкам не связаны.
	localized := plain
	localized.Attributes = []catalog.AttributeValue{
		attrText("structure", "pnp"),
		{Attribute: "description", Localized: []catalog.LocalizedText{
			{Lang: "ru", Text: ptr("низкочастотный")},
			{Lang: "en", Text: ptr("low-frequency")},
		}},
		{Attribute: "notes", Localized: []catalog.LocalizedText{
			{Lang: "ru", Texts: []string{"заметка один", "заметка два"}},
			{Lang: "en", Texts: []string{"note one"}},
		}},
	}
	if out := mustUpsert(t, svc, localized); out != OutcomeUpdatedExisting {
		t.Fatalf("исход: %s, ожидался Updated", out)
	}
	card, ok, err = svc.Get(ctx, "transistor", "МП39")
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if a := attrOf(card.Attributes, "description"); a.Text != nil || len(a.Localized) != 2 ||
		a.Localized[0].Lang != "en" || *a.Localized[0].Text != "low-frequency" ||
		a.Localized[1].Lang != "ru" || *a.Localized[1].Text != "низкочастотный" {
		t.Fatalf("варианты description: %+v", a)
	}
	if a := attrOf(card.Attributes, "notes"); len(a.Localized) != 2 ||
		!slices.Equal(a.Localized[0].Texts, []string{"note one"}) ||
		!slices.Equal(a.Localized[1].Texts, []string{"заметка один", "заметка два"}) {
		t.Fatalf("варианты notes: %+v", a)
	}

	// Порядок языков во входе значимостью не обладает — Skipped.
	permuted := localized
	permuted.Attributes = slices.Clone(localized.Attributes)
	permuted.Attributes[1].Localized = []catalog.LocalizedText{
		{Lang: "en", Text: ptr("low-frequency")},
		{Lang: "ru", Text: ptr("низкочастотный")},
	}
	if out := mustUpsert(t, svc, permuted); out != OutcomeSkipped {
		t.Fatalf("исход при ином порядке языков: %s, ожидался Skipped", out)
	}

	// Совпадение текста со старым значением не должно обходить проверку
	// формы через Skipped.
	malformed := localized
	malformed.Attributes = slices.Clone(localized.Attributes)
	malformed.Attributes[1].Localized = slices.Clone(localized.Attributes[1].Localized)
	malformed.Attributes[1].Localized[0].Texts = []string{"низкочастотный"}
	_, err = svc.Upsert(ctx, malformed)
	wantDomainError(t, err, domain.CodeValidationFailed, domain.Msgf(domain.MsgEngineAttrLangTextExpected, "description", "ru"))

	// Фильтр атрибута совпадает с текстом любого языка.
	total := func(attribute, text string) int {
		t.Helper()
		page, err := svc.Search(ctx, SearchQuery{
			Kind:       domain.KindTransistor,
			Attributes: []AttributeFilter{{Attribute: attribute, Text: text}},
		})
		if err != nil {
			t.Fatalf("фильтр %s=%q: %v", attribute, text, err)
		}
		return page.Total
	}
	for _, c := range []struct{ attribute, text string }{
		{"description", "low-frequency"}, {"description", "низкочастотный"},
		{"notes", "note one"}, {"notes", "заметка два"},
	} {
		if n := total(c.attribute, c.text); n != 1 {
			t.Errorf("фильтр %s=%q: total %d, ожидался 1", c.attribute, c.text, n)
		}
	}
	for _, c := range []struct{ attribute, text string }{
		{"description", "high-frequency"}, {"notes", "note two"},
	} {
		if n := total(c.attribute, c.text); n != 0 {
			t.Errorf("фильтр %s=%q: total %d, ожидался 0", c.attribute, c.text, n)
		}
	}

	// Колонка поиска — варианты по языкам (списки одной строкой на язык).
	page, err := svc.Search(ctx, SearchQuery{
		Kind:   domain.KindTransistor,
		Values: []ValueColumn{{Code: "description", Attr: true}, {Code: "notes", Attr: true}},
	})
	if err != nil || page.Total != 1 || len(page.Items[0].Values) != 2 {
		t.Fatalf("колонки значений: %+v %v", page, err)
	}
	if v := page.Items[0].Values[0].Value; v.Text != nil || len(v.Localized) != 2 ||
		*v.Localized[0].Text != "low-frequency" || *v.Localized[1].Text != "низкочастотный" {
		t.Fatalf("колонка description: %+v", v)
	}
	if v := page.Items[0].Values[1].Value; v.Text != nil || len(v.Localized) != 2 ||
		*v.Localized[0].Text != "note one" || *v.Localized[1].Text != "заметка один; заметка два" {
		t.Fatalf("колонка notes: %+v", v)
	}

	// Атрибут исполнения с вариантами по языкам читается карточкой.
	caseRu, caseEn := "прямоугольный керамический корпус", "rectangular ceramic case"
	mustUpsert(t, svc, DeviceInput{
		Name:       "К50-35",
		Attributes: []catalog.AttributeValue{{Attribute: "polarized", Bool: ptr(true)}},
		Variants: &[]VariantInput{{
			Label: "25 В",
			Sections: []SectionInput{
				section("parameters", pvExact("Vnom", 25), pvRange("Cnom", 47000000, 470000000)),
			},
			Attributes: []catalog.AttributeValue{{Attribute: "package", Localized: []catalog.LocalizedText{
				{Lang: "en", Text: ptr(caseEn)},
				{Lang: "ru", Text: ptr(caseRu)},
			}}},
		}},
	})
	card, ok, err = svc.Get(ctx, "capacitor", "К50-35")
	if err != nil || !ok || len(card.Variants) != 1 {
		t.Fatalf("К50-35: ok=%v err=%v вариантов %d", ok, err, len(card.Variants))
	}
	if a := attrOf(card.Variants[0].Attributes, "package"); len(a.Localized) != 2 ||
		*a.Localized[0].Text != caseEn || *a.Localized[1].Text != caseRu {
		t.Fatalf("варианты атрибута исполнения: %+v", a)
	}

	// Замена простой формой снимает варианты.
	if out := mustUpsert(t, svc, plain); out != OutcomeUpdatedExisting {
		t.Fatalf("исход: %s, ожидался Updated", out)
	}
	card, _, _ = svc.Get(ctx, "transistor", "МП39")
	if a := attrOf(card.Attributes, "description"); a.Localized != nil || *a.Text != "низкочастотный" {
		t.Fatalf("после замены простой формой: %+v", a)
	}

	// Нарушения формы — дословные сообщения движка.
	for _, c := range []struct {
		name string
		av   catalog.AttributeValue
		want string
	}{
		{"скаляр и пустой список языка", catalog.AttributeValue{Attribute: "description",
			Localized: []catalog.LocalizedText{{Lang: "en", Text: ptr("visible"), Texts: []string{}}}},
			domain.Msgf(domain.MsgEngineAttrLangTextExpected, "description", "en")},
		{"скаляр и список языка", catalog.AttributeValue{Attribute: "notes",
			Localized: []catalog.LocalizedText{{Lang: "en", Text: ptr("ignored"), Texts: []string{"item"}}}},
			domain.Msgf(domain.MsgEngineAttrLangTextsExpected, "notes", "en")},
		{"нотация с переводом", catalog.AttributeValue{Attribute: "spec", Texts: []string{"spec"},
			Localized: []catalog.LocalizedText{{Lang: "en", Text: ptr("wrong")}}},
			domain.Msgf(domain.MsgEngineAttrConflictingValues, "spec")},
		{"обе формы сразу", catalog.AttributeValue{Attribute: "description", Text: ptr("x"),
			Localized: []catalog.LocalizedText{{Lang: "ru", Text: ptr("y")}}},
			domain.Msgf(domain.MsgEngineAttrLocalizedExpected, "description")},
		{"неизвестный язык", catalog.AttributeValue{Attribute: "description",
			Localized: []catalog.LocalizedText{{Lang: "de", Text: ptr("x")}}},
			domain.Msgf(domain.MsgEngineAttrLangUnknown, "description", "de")},
		{"повтор языка", catalog.AttributeValue{Attribute: "description", Localized: []catalog.LocalizedText{
			{Lang: "ru", Text: ptr("x")}, {Lang: "ru", Text: ptr("y")},
		}}, domain.Msgf(domain.MsgEngineAttrLangDuplicate, "description", "ru")},
		{"текст вместо списка", catalog.AttributeValue{Attribute: "notes",
			Localized: []catalog.LocalizedText{{Lang: "ru", Text: ptr("x")}}},
			domain.Msgf(domain.MsgEngineAttrLangTextsExpected, "notes", "ru")},
	} {
		bad := plain
		bad.Attributes = []catalog.AttributeValue{attrText("structure", "pnp"), c.av}
		_, err := svc.Upsert(ctx, bad)
		wantDomainError(t, err, domain.CodeValidationFailed, c.want)
	}
	if out := mustUpsert(t, svc, plain); out != OutcomeSkipped {
		t.Fatalf("отклонённые формы изменили запись: %s", out)
	}
}

// Одновременная замена названия и символа одной единицы сохраняет обе
// независимые правки. У каждого импорта своя группа и своя ревизия.
func suiteConcurrentNames(t *testing.T, factory configFactory) {
	app := openSuiteApp(t, factory)
	ctx := t.Context()
	before, err := app.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	name := catalog.DefinitionName(catalog.NameUnits, "V", catalog.NameField)
	symbol := catalog.DefinitionName(catalog.NameUnits, "V", catalog.SymbolField)
	changes := map[catalog.NameKey]string{name: "updated name", symbol: "updated symbol"}
	start := make(chan struct{})
	done := make(chan error, len(changes))
	for key, text := range changes {
		go func() {
			<-start
			_, err := app.Services().Catalog.Import(ctx, catalog.Input{
				Units: []catalog.UnitDef{{Code: "V"}},
				Names: map[catalog.NameKey]catalog.Localized{key: {"en": text}},
			})
			done <- err
		}()
	}
	close(start)
	for range changes {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	after, err := app.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision+2 {
		t.Fatalf("ревизии %d → %d", before.Revision, after.Revision)
	}
	for key, want := range changes {
		if got := after.NameIn(key, "en"); got != want {
			t.Errorf("%s: %q, ожидалось %q", key.Field, got, want)
		}
	}
	// Проверяем конфликт независимо от того, в каком порядке планировщик
	// запустил писателей.
	stale := catalog.FillDefaults(before, catalog.Input{Units: []catalog.UnitDef{{Code: "V"}}})
	if changed, err := app.Services().Catalog.writeCatalog(ctx, before, before, stale, CatalogImportOptions{}); err != nil || changed {
		t.Fatalf("запись по старому снимку: changed=%v err=%v", changed, err)
	}
}
