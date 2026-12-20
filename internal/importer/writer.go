package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/service"
)

// Экспорт — round-trip формат наполнения (docs/plan/04 §4): тот же вид файла,
// что читает importer, во всех форматах реестра. Порядок детерминирован:
// классы — по снимку каталога, записи — по (kind, designation), источники —
// по коду реестра, секции групп — по группам каталога, значения — по
// sort_order, условия — по коду, атрибуты — по каталогу; повторный экспорт
// даёт байтово тот же файл.

// formatExportNum — канонический текст числа: без экспоненты и потери
// точности (кратчайшая десятичная запись, round-trip точен для float64).
func formatExportNum(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// Export выгружает записи устройств (все классы либо один) в формате
// наполнения: jsonc/yaml — документ с секциями классов, ndjson — по
// строке-обёртке на запись.
func (m *Importer) Export(ctx context.Context, w io.Writer, format Format, kind *domain.Kind) error {
	if !format.Known() {
		return domain.NewErrorf(domain.CodeInvalidImportFile,
			domain.MsgImportFormatUnknown, string(format))
	}
	// Пакеты читаются разными транзакциями. Смена обозначения между
	// ними может оставить в файле ссылку на прежнее имя аналога.
	beforeCatalog, beforeData, err := m.app.Revisions(ctx)
	if err != nil {
		return err
	}
	checkRevisions := func() error {
		catalogRev, dataRev, err := m.app.Revisions(ctx)
		if err != nil {
			return err
		}
		if catalogRev != beforeCatalog || dataRev != beforeData {
			return domain.NewErrorf(domain.CodeRecordConflict, domain.MsgImportExportChanged)
		}
		return nil
	}
	snap, err := m.app.Snapshot(ctx)
	if err != nil {
		return err
	}
	if kind != nil {
		if _, ok := snap.Kind(*kind); !ok {
			return domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgKindUnknown, string(*kind))
		}
	}

	// Корневая секция sources — полный реестр (порядок — по коду):
	// восстановление базы из экспортов не теряет источники, на которые
	// не ссылается ни одна запись.
	srcDefs, err := m.app.Services().Sources.ListSources(ctx)
	if err != nil {
		return err
	}
	srcTree := sourcesTree(srcDefs)

	switch format {
	case FormatNDJSON:
		// Построчный поток для больших объёмов: записи пишутся по мере
		// чтения батчами, дерево всего файла в памяти не собирается.
		// Определения источников пишутся раньше записей (корневая
		// секция sources предшествует использованию).
		if srcTree.kind == kindArray {
			if err := writeNDJSONLine(w, object(pair("sources", srcTree))); err != nil {
				return err
			}
		}
		for _, k := range snap.Kinds {
			if kind != nil && k.Code != *kind {
				continue
			}
			if err := m.exportKindNDJSON(ctx, w, k.Code); err != nil {
				return err
			}
		}
		return checkRevisions()
	}

	root := value{kind: kindObject}
	if srcTree.kind == kindArray {
		root.members = append(root.members, member{name: "sources", value: srcTree})
	}
	for _, k := range snap.Kinds {
		if kind != nil && k.Code != *kind {
			continue
		}
		records, err := m.exportKindRecords(ctx, k.Code)
		if err != nil {
			return err
		}
		if len(records) == 0 {
			continue
		}
		root.members = append(root.members, member{name: catalog.KindSection(k.Code), value: array(records...)})
	}

	if err := checkRevisions(); err != nil {
		return err
	}
	if format == FormatYAML {
		return writeYAMLTree(w, root)
	}
	return writeJSONTree(w, root)
}

// ExportCatalog выгружает каталог (снимок определений) в формате
// наполнения: секция catalog со всеми подразделами.
func (m *Importer) ExportCatalog(ctx context.Context, w io.Writer, format Format) error {
	if !format.Known() {
		return domain.NewErrorf(domain.CodeInvalidImportFile,
			domain.MsgImportFormatUnknown, string(format))
	}
	snap, err := m.app.Snapshot(ctx)
	if err != nil {
		return err
	}
	cat := catalogTree(snap)
	switch format {
	case FormatNDJSON:
		return writeNDJSONCatalog(w, cat)
	case FormatYAML:
		return writeYAMLTree(w, object(pair("catalog", cat)))
	default:
		return writeJSONTree(w, object(pair("catalog", cat)))
	}
}

// exportKindRecords собирает деревья записей класса (документные
// форматы): обход батчами карточек, дерево — целиком в памяти.
func (m *Importer) exportKindRecords(ctx context.Context, kind domain.Kind) ([]value, error) {
	var out []value
	err := m.eachKindCard(ctx, kind, func(card *service.Card) error {
		// Разбор обозначения над реестром семейств каталога — как при
		// импорте: явные классификационные поля = хранимые минус
		// продукты парсера (round-trip секции fields). Эволюция
		// каталога/грамматики может сделать хранимое обозначение
		// неразбираемым — запись выгружается без секции fields,
		// экспорт продолжается; жёсткий отказ — только ошибки чтения.
		p, err := m.app.Services().Designations.ParseForSystem(ctx,
			card.Designation, card.System, card.Kind)
		if err != nil {
			out = append(out, recordTree(card, nil))
			return nil
		}
		out = append(out, recordTree(card, &p))
		return nil
	})
	return out, err
}

// exportKindNDJSON пишет записи класса строками-обёртками по мере
// чтения: одна строка на запись, без накопления дерева класса.
func (m *Importer) exportKindNDJSON(ctx context.Context, w io.Writer, kind domain.Kind) error {
	return m.eachKindCard(ctx, kind, func(card *service.Card) error {
		rec := recordTree(card, nil)
		if p, err := m.app.Services().Designations.ParseForSystem(ctx,
			card.Designation, card.System, card.Kind); err == nil {
			rec = recordTree(card, &p)
		}
		return writeNDJSONLine(w, object(pair(catalog.KindSection(kind), rec)))
	})
}

// eachKindCard обходит карточки записей класса батчами фиксированного
// списка id: единый список id в порядке (designation) одним запросом +
// пакетная загрузка карточек — одно чтение на дочернюю таблицу, без
// обращений на каждую запись. Последовательный обход зафиксированного
// списка id не даёт дубли и пропусков при конкурентных вставках/
// удалениях между батчами; параллельно удалённые записи пропускаются.
func (m *Importer) eachKindCard(ctx context.Context, kind domain.Kind, fn func(*service.Card) error) error {
	ids, err := m.app.Services().Devices.ListIDsByKind(ctx, kind)
	if err != nil {
		return err
	}
	const batchSize = 200
	for start := 0; start < len(ids); start += batchSize {
		end := min(start+batchSize, len(ids))
		cards, err := m.app.Services().Devices.GetByIDs(ctx, ids[start:end])
		if err != nil {
			return err
		}
		for _, card := range cards {
			if err := fn(card); err != nil {
				return err
			}
		}
	}
	return nil
}

// recordTree строит дерево записи наполнения из карточки. Поля разбора
// записей восстанавливает разбор обозначения; секция fields содержит
// только явные классификационные поля (хранимые минус продукты парсера).
func recordTree(c *service.Card, parsed *domain.ParsedDesignation) value {
	members := []member{
		pair("name", str(c.Designation)),
		pair("system", str(string(c.System))),
	}
	if parsed != nil {
		if explicit := explicitFields(c, parsed); len(explicit) > 0 {
			fieldPairs := make([]member, 0, len(explicit))
			for _, f := range explicit {
				if f.IsNum {
					fieldPairs = append(fieldPairs, pair(f.Name, num(f.Num)))
					continue
				}
				fieldPairs = append(fieldPairs, pair(f.Name, str(f.Text)))
			}
			members = append(members, pair("fields", object(fieldPairs...)))
		}
	}
	if len(c.Attributes) > 0 {
		attrPairs := make([]member, 0, len(c.Attributes))
		for _, a := range c.Attributes {
			attrPairs = append(attrPairs, pair(a.Code, attrTreeValue(a)))
		}
		members = append(members, pair("attributes", object(attrPairs...)))
	}
	for _, g := range c.Groups {
		if len(g.Values) == 0 {
			continue
		}
		items := make([]value, 0, len(g.Values))
		for _, v := range g.Values {
			items = append(items, valueTree(v))
		}
		members = append(members, pair(g.Section, array(items...)))
	}
	if len(c.Manufacturers) > 0 {
		names := make([]value, 0, len(c.Manufacturers))
		for _, name := range c.Manufacturers {
			names = append(names, str(name))
		}
		members = append(members, pair("manufacturers", array(names...)))
	}
	if len(c.Variants) > 0 {
		variants := make([]value, 0, len(c.Variants))
		for _, v := range c.Variants {
			variantPairs := []member{}
			if v.Label != "" {
				variantPairs = append(variantPairs, pair("label", str(v.Label)))
			}
			if len(v.Attributes) > 0 {
				attrPairs := make([]member, 0, len(v.Attributes))
				for _, a := range v.Attributes {
					attrPairs = append(attrPairs, pair(a.Code, attrTreeValue(a)))
				}
				variantPairs = append(variantPairs, pair("attributes", object(attrPairs...)))
			}
			for _, g := range v.Groups {
				if len(g.Values) == 0 {
					continue
				}
				items := make([]value, 0, len(g.Values))
				for _, val := range g.Values {
					items = append(items, valueTree(val))
				}
				variantPairs = append(variantPairs, pair(g.Section, array(items...)))
			}
			variants = append(variants, object(variantPairs...))
		}
		members = append(members, pair("variants", array(variants...)))
	}
	if len(c.Analogs) > 0 {
		analogs := make([]value, 0, len(c.Analogs))
		for _, a := range c.Analogs {
			if a.Note == "" {
				analogs = append(analogs, str(a.Designation))
				continue
			}
			analogs = append(analogs, object(
				pair("name", str(a.Designation)),
				pair("note", str(a.Note)),
			))
		}
		members = append(members, pair("analogs", array(analogs...)))
	}
	if len(c.Synonyms) > 0 {
		synonyms := make([]value, 0, len(c.Synonyms))
		for _, s := range c.Synonyms {
			if s.Note == "" && s.YearFrom == nil && s.YearTo == nil {
				synonyms = append(synonyms, str(s.Designation))
				continue
			}
			pairs := []member{pair("name", str(s.Designation))}
			if s.Note != "" {
				pairs = append(pairs, pair("note", str(s.Note)))
			}
			if s.YearFrom != nil {
				pairs = append(pairs, pair("yearFrom", num(float64(*s.YearFrom))))
			}
			if s.YearTo != nil {
				pairs = append(pairs, pair("yearTo", num(float64(*s.YearTo))))
			}
			synonyms = append(synonyms, object(pairs...))
		}
		members = append(members, pair("synonyms", array(synonyms...)))
	}
	if len(c.Sources) > 0 {
		refs := make([]value, 0, len(c.Sources))
		for _, src := range c.Sources {
			if src.Note == "" {
				refs = append(refs, str(src.Code))
				continue
			}
			refs = append(refs, object(
				pair("code", str(src.Code)),
				pair("note", str(src.Note)),
			))
		}
		members = append(members, pair("sources", array(refs...)))
	}
	return object(members...)
}

// sourcesTree строит корневую секцию sources из полного реестра:
// строки в порядке кода (порядок чтения реестра), поля — как в файле
// наполнения, незаданные опускаются; пустой реестр — пустое дерево
// (секция не пишется).
func sourcesTree(defs []service.SourceInput) value {
	if len(defs) == 0 {
		return value{}
	}
	rows := make([]value, 0, len(defs))
	for _, src := range defs {
		pairs := []member{
			pair("code", str(src.Code)), pair("title", str(src.Title)),
			pair("type", str(src.Type)),
		}
		if len(src.Authors) > 0 {
			pairs = append(pairs, pair("authors", strArray(src.Authors)))
		}
		if len(src.Editors) > 0 {
			pairs = append(pairs, pair("editors", strArray(src.Editors)))
		}
		if src.Year != nil {
			pairs = append(pairs, pair("year", num(float64(*src.Year))))
		}
		if src.Publisher != "" {
			pairs = append(pairs, pair("publisher", str(src.Publisher)))
		}
		if src.Edition != "" {
			pairs = append(pairs, pair("edition", str(src.Edition)))
		}
		if src.ISBN != "" {
			pairs = append(pairs, pair("isbn", str(src.ISBN)))
		}
		if len(src.URLs) > 0 {
			pairs = append(pairs, pair("urls", strArray(src.URLs)))
		}
		rows = append(rows, object(pairs...))
	}
	return array(rows...)
}

// strArray — массив строк дерева.
func strArray(items []string) value {
	out := make([]value, 0, len(items))
	for _, s := range items {
		out = append(out, str(s))
	}
	return array(out...)
}

// explicitFields — явные классификационные поля записи: хранимые поля
// минус продукты разбора обозначения (импортёр запрещает совпадения,
// разность всегда определена) минус производное поле base (для строгих
// систем — продукт парсера, для other — вычисляется сервисом; round-trip
// его не пишет — план 03 §2.6).
func explicitFields(c *service.Card, parsed *domain.ParsedDesignation) []domain.Field {
	var out []domain.Field
	for _, f := range c.Fields {
		if f.Name == domain.FieldBase {
			continue
		}
		if _, parsed := parsed.FieldByName(f.Name); parsed {
			continue
		}
		out = append(out, f)
	}
	return out
}

// attrTreeValue — скаляр, массив строк (text_list) либо объект «код
// языка → текст» локализуемого атрибута (D14: варианты по языкам, порядок —
// по коду языка; значение без языка пишется простой формой).
func attrTreeValue(a service.CardAttribute) value {
	switch {
	case a.Localized != nil:
		members := make([]member, 0, len(a.Localized))
		for _, v := range a.Localized {
			members = append(members, pair(v.Lang, localizedTreeValue(v)))
		}
		return object(members...)
	case a.Texts != nil:
		items := make([]value, 0, len(a.Texts))
		for _, s := range a.Texts {
			items = append(items, str(s))
		}
		return array(items...)
	case a.Text != nil:
		return str(*a.Text)
	case a.Num != nil:
		return num(*a.Num)
	case a.Bool != nil:
		return boolean(*a.Bool)
	}
	return nullValue()
}

// localizedTreeValue — текст варианта по языкам: строка (ltext) либо
// массив строк (ltext_list).
func localizedTreeValue(v catalog.LocalizedText) value {
	if v.Text != nil {
		return str(*v.Text)
	}
	return strArray(v.Texts)
}

// valueTree — объект значения параметра: parameter, value|min|max|text,
// условия — соседние ключи по коду (порядок ключей — как в файле
// наполнения, docs/plan/06-examples.md).
func valueTree(v service.CardValue) value {
	members := []member{pair("parameter", str(v.Parameter))}
	if v.Exact != nil {
		members = append(members, pair("value", num(*v.Exact)))
	}
	if v.Min != nil {
		members = append(members, pair("min", num(*v.Min)))
	}
	if v.Max != nil {
		members = append(members, pair("max", num(*v.Max)))
	}
	if v.Text != nil {
		members = append(members, pair("text", str(*v.Text)))
	}
	for _, c := range v.Conditions {
		members = append(members, pair(c.Condition, num(c.Value)))
	}
	return object(members...)
}

// catalogTree строит дерево секции catalog из снимка (подразделы —
// в порядке catalogSubsections; пустые поля опускаются: чтение
// восстанавливает нулевые значения, is_active пишется всегда явно).
// Пустые группы названий пишем явно: иначе при переносе в другую базу
// останутся её переводы, в том числе названия из сида.
func catalogTree(snap *catalog.Snapshot) value {
	cat := value{kind: kindObject}
	ix := nameReader{snap: snap}

	kindRows := make([]value, 0, len(snap.Kinds))
	for _, k := range snap.Kinds {
		kindRows = append(kindRows, object(ix.namedRow(catalog.NameKinds, string(k.Code))...))
	}
	cat.members = append(cat.members, pair("kinds", array(kindRows...)))

	sysRows := make([]value, 0, len(snap.Systems))
	for _, s := range snap.Systems {
		sysRows = append(sysRows, object(ix.namedRow(catalog.NameSystems, string(s.Code))...))
	}
	if len(sysRows) > 0 {
		cat.members = append(cat.members, pair("designation_systems", array(sysRows...)))
	}

	skRows := make([]value, 0, len(snap.SystemKinds))
	for _, r := range snap.SystemKinds {
		skRows = append(skRows, object(
			pair("system", str(string(r.System))), pair("kind", str(string(r.Kind)))))
	}
	if len(skRows) > 0 {
		cat.members = append(cat.members, pair("designation_system_kinds", array(skRows...)))
	}

	unitRows := make([]value, 0, len(snap.Units))
	for _, u := range snap.Units {
		unitRows = append(unitRows, object(ix.namedRow(catalog.NameUnits, u.Code)...))
	}
	if len(unitRows) > 0 {
		cat.members = append(cat.members, pair("units", array(unitRows...)))
	}

	catRows := make([]value, 0, len(snap.Categories))
	for _, c := range snap.Categories {
		catRows = append(catRows, object(ix.namedRow(catalog.NameCategories, c.Code)...))
	}
	if len(catRows) > 0 {
		cat.members = append(cat.members, pair("categories", array(catRows...)))
	}

	stRows := make([]value, 0, len(snap.SourceTypes))
	for _, st := range snap.SourceTypes {
		stRows = append(stRows, object(ix.namedRow(catalog.NameSourceTypes, st.Code)...))
	}
	if len(stRows) > 0 {
		cat.members = append(cat.members, pair("source_types", array(stRows...)))
	}

	condRows := make([]value, 0, len(snap.Conditions))
	for _, c := range snap.Conditions {
		members := ix.namedRow(catalog.NameConditions, c.Code)
		if c.Unit != "" {
			members = append(members, pair("unit", str(c.Unit)))
		}
		if c.AllowNegative {
			members = append(members, pair("allow_negative", boolean(true)))
		}
		condRows = append(condRows, object(members...))
	}
	if len(condRows) > 0 {
		cat.members = append(cat.members, pair("conditions", array(condRows...)))
	}

	groupRows := make([]value, 0, len(snap.Groups))
	for _, g := range snap.Groups {
		members := append(ix.namedRow(catalog.NameGroups, g.Code), pair("section", str(g.SectionName)))
		if g.SortOrder != 0 {
			members = append(members, pair("sort_order", num(float64(g.SortOrder))))
		}
		groupRows = append(groupRows, object(members...))
	}
	if len(groupRows) > 0 {
		cat.members = append(cat.members, pair("parameter_groups", array(groupRows...)))
	}

	paramRows := make([]value, 0, len(snap.Parameters))
	for _, p := range snap.Parameters {
		paramRows = append(paramRows, parameterTree(&p, ix))
	}
	if len(paramRows) > 0 {
		cat.members = append(cat.members, pair("parameters", array(paramRows...)))
	}

	attrRows := make([]value, 0, len(snap.Attributes))
	for _, a := range snap.Attributes {
		attrRows = append(attrRows, attributeTree(&a, ix))
	}
	if len(attrRows) > 0 {
		cat.members = append(cat.members, pair("attributes", array(attrRows...)))
	}

	ruleRows := make([]value, 0, len(snap.Rules))
	for _, r := range snap.Rules {
		ruleRows = append(ruleRows, object(ix.namedRow(catalog.NameRules, r.Code)...))
	}
	if len(ruleRows) > 0 {
		cat.members = append(cat.members, pair("validation_rules", array(ruleRows...)))
	}

	krRows := make([]value, 0, len(snap.KindRules))
	for _, r := range snap.KindRules {
		krRows = append(krRows, object(
			pair("kind", str(string(r.Kind))), pair("rule", str(r.Rule))))
	}
	if len(krRows) > 0 {
		cat.members = append(cat.members, pair("kind_validation_rules", array(krRows...)))
	}
	return cat
}

// nameReader — хранимые названия снимка по группам (D14, D15): читает
// индекс названий снимка (NamesOf — копия «язык → текст»).
type nameReader struct {
	snap *catalog.Snapshot
}

// namedRow — начало строки подраздела: code и ключи названий определения
// (name, symbol, description), в порядке ключей чтения.
func (ix nameReader) namedRow(entity catalog.NameEntity, code string) []member {
	members := []member{pair("code", str(code))}
	for _, field := range nameKeys(string(entity)) {
		lv := ix.snap.NamesOf(catalog.DefinitionName(entity, code, field))
		members = append(members, pair(field, localizedTree(lv)))
	}
	return members
}

// enumNamesMember — ключ enum_names строки параметра либо атрибута:
// все значения в порядке enum_values. Без значений ключ не пишется.
func (ix nameReader) enumNamesMember(entity catalog.NameEntity, code string, enums []string) (member, bool) {
	var members []member
	for _, v := range enums {
		lv := ix.snap.NamesOf(catalog.EnumValueName(entity, code, v))
		members = append(members, pair(v, localizedTree(lv)))
	}
	if len(members) == 0 {
		return member{}, false
	}
	return pair("enum_names", object(members...)), true
}

// localizedTree — объект «код языка → строка», языки по коду.
func localizedTree(lv catalog.Localized) value {
	members := make([]member, 0, len(lv))
	for _, lang := range slices.Sorted(maps.Keys(lv)) {
		members = append(members, pair(lang, str(lv[lang])))
	}
	return object(members...)
}

// parameterTree — строка подраздела parameters.
func parameterTree(p *catalog.ParameterDef, ix nameReader) value {
	members := ix.namedRow(catalog.NameParameters, p.Code)
	members = append(members, pair("group", str(p.Group)))
	if p.Unit != "" {
		members = append(members, pair("unit", str(p.Unit)))
	}
	members = append(members, pair("value_type", str(string(p.ValueType))))
	if len(p.Kinds) > 0 {
		kinds := make([]value, 0, len(p.Kinds))
		for _, k := range p.Kinds {
			kinds = append(kinds, str(string(k)))
		}
		members = append(members, pair("kinds", array(kinds...)))
	}
	if len(p.EnumValues) > 0 {
		vals := make([]value, 0, len(p.EnumValues))
		for _, e := range p.EnumValues {
			vals = append(vals, str(e))
		}
		members = append(members, pair("enum_values", array(vals...)))
	}
	if m, ok := ix.enumNamesMember(catalog.NameParameters, p.Code, p.EnumValues); ok {
		members = append(members, m)
	}
	if len(p.ConditionSets) > 0 {
		sets := make([]value, 0, len(p.ConditionSets))
		for _, set := range p.ConditionSets {
			items := make([]value, 0, len(set.Items))
			for _, it := range set.Items {
				im := []member{pair("condition", str(it.Condition)), pair("mode", str(string(it.Mode)))}
				if it.FixedValue != nil {
					im = append(im, pair("fixed_value", num(*it.FixedValue)))
				}
				items = append(items, object(im...))
			}
			sets = append(sets, object(pair("items", array(items...))))
		}
		members = append(members, pair("condition_sets", array(sets...)))
	}
	if p.Ceiling != nil {
		members = append(members, pair("ceiling", num(*p.Ceiling)))
	}
	if p.AllowNegative {
		members = append(members, pair("allow_negative", boolean(true)))
	}
	if p.ValidationRule != "" {
		members = append(members, pair("rule", str(p.ValidationRule)))
	}
	if p.Priority != "" {
		members = append(members, pair("priority", str(string(p.Priority))))
	}
	if p.SortOrder != 0 {
		members = append(members, pair("sort_order", num(float64(p.SortOrder))))
	}
	members = append(members, pair("is_active", boolean(p.Active)))
	return object(members...)
}

// attributeTree — строка подраздела attributes.
func attributeTree(a *catalog.AttributeDef, ix nameReader) value {
	members := ix.namedRow(catalog.NameAttributes, a.Code)
	if a.GroupName != "" {
		members = append(members, pair("group", str(a.GroupName)))
	}
	members = append(members, pair("type", str(string(a.Type))))
	if a.Unit != "" {
		members = append(members, pair("unit", str(a.Unit)))
	}
	if len(a.Kinds) > 0 {
		kinds := make([]value, 0, len(a.Kinds))
		for _, k := range a.Kinds {
			kinds = append(kinds, str(string(k)))
		}
		members = append(members, pair("kinds", array(kinds...)))
	}
	if len(a.EnumValues) > 0 {
		vals := make([]value, 0, len(a.EnumValues))
		for _, e := range a.EnumValues {
			vals = append(vals, str(e))
		}
		members = append(members, pair("enum_values", array(vals...)))
	}
	if m, ok := ix.enumNamesMember(catalog.NameAttributes, a.Code, a.EnumValues); ok {
		members = append(members, m)
	}
	if a.ValidationRule != "" {
		members = append(members, pair("rule", str(a.ValidationRule)))
	}
	if a.SortOrder != 0 {
		members = append(members, pair("sort_order", num(float64(a.SortOrder))))
	}
	members = append(members, pair("is_active", boolean(a.Active)))
	return object(members...)
}

// Сериализаторы.

// writeJSONTree пишет дерево как JSON с отступами (2 пробела): компактный
// текст дерева переформатируется json.Indent (раскладка документированно
// совпадает с MarshalIndent: элемент на своей строке, «ключ: значение»,
// пустые контейнеры — {} / []).
func writeJSONTree(w io.Writer, v value) error {
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(jsonCompact(v)), "", "  "); err != nil {
		return err // недостижимо: jsonCompact выдаёт валидный JSON
	}
	buf.WriteByte('\n')
	_, err := w.Write(buf.Bytes())
	return err
}

// writeNDJSONLine пишет одну строку-обёртку без полной копии текста
// строки (перевод строки — отдельной записью).
func writeNDJSONLine(w io.Writer, v value) error {
	if _, err := io.WriteString(w, jsonCompact(v)); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}

// writeNDJSONCatalog пишет каталог построчно: одна строка-обёртка
// {"catalog": {"<подраздел>": [...]}} на подраздел.
func writeNDJSONCatalog(w io.Writer, cat value) error {
	for _, sub := range cat.members {
		if err := writeNDJSONLine(w, object(
			pair("catalog", object(pair(sub.name, sub.value))))); err != nil {
			return err
		}
	}
	return nil
}

// jsonCompact — компактный JSON одной строки.
func jsonCompact(v value) string {
	var b strings.Builder
	emitJSONCompact(&b, v)
	return b.String()
}

func emitJSONCompact(b *strings.Builder, v value) {
	switch v.kind {
	case kindObject:
		b.WriteByte('{')
		for i, m := range v.members {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(jsonScalar(str(m.name)))
			b.WriteByte(':')
			emitJSONCompact(b, m.value)
		}
		b.WriteByte('}')
	case kindArray:
		b.WriteByte('[')
		for i, item := range v.items {
			if i > 0 {
				b.WriteByte(',')
			}
			emitJSONCompact(b, item)
		}
		b.WriteByte(']')
	default:
		b.WriteString(jsonScalar(v))
	}
}

// writeYAMLTree пишет дерево в блочном YAML: ключи и plain-безопасные
// строки — без кавычек, прочие строки — в двойных кавычках (экранирование
// JSON-подмножества допустимо в YAML), числа/bool/null — как есть.
func writeYAMLTree(w io.Writer, v value) error {
	var b strings.Builder
	emitYAMLValue(&b, v, 0)
	_, err := io.WriteString(w, b.String())
	return err
}

func yamlPad(indent int) string { return strings.Repeat("  ", indent) }

// yamlPlain — допустимость строки как plain-скаляра YAML: без кавычек
// читается обратно строкой (не числом, не bool, не null) совместимыми
// парсерами. Первый символ — буква, цифра или подчёркивание, прочие
// символы — также точка и дефис (внутри); литералы true/false/null и
// слова YAML 1.1 yes/no/on/off/y/n (в любом регистре), записи,
// разбираемые как числа (включая 0x/0b/0o и знак), и nan/inf остаются
// в кавычках.
func yamlPlain(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_':
		case c == '.' || c == '-':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return false
	}
	if _, err := strconv.ParseInt(s, 0, 64); err == nil {
		return false
	}
	switch strings.ToLower(s) {
	case "y", "n", "yes", "no", "on", "off", "true", "false", "null":
		return false
	}
	return true
}

// yamlScalar — скаляр YAML: plain-безопасные строки — без кавычек,
// прочее — JSON-текст (допустим в YAML в двойных кавычках).
func yamlScalar(v value) string {
	if v.kind == kindString && yamlPlain(v.str) {
		return v.str
	}
	return jsonScalar(v)
}

// emitYAMLValue — значение на своих строках с отступом indent
// (объект/массив), скаляр — «значение» без перевода строки.
func emitYAMLValue(b *strings.Builder, v value, indent int) {
	switch v.kind {
	case kindObject:
		for _, m := range v.members {
			b.WriteString(yamlPad(indent))
			emitYAMLMember(b, m, indent)
		}
	case kindArray:
		for _, item := range v.items {
			switch item.kind {
			case kindObject:
				if len(item.members) == 0 {
					b.WriteString(yamlPad(indent) + "- {}\n")
					continue
				}
				for j, m := range item.members {
					if j == 0 {
						b.WriteString(yamlPad(indent) + "- ")
					} else {
						b.WriteString(yamlPad(indent + 1))
					}
					emitYAMLMember(b, m, indent+1)
				}
			case kindArray:
				b.WriteString(yamlPad(indent) + "-\n")
				emitYAMLValue(b, item, indent+1)
			default:
				b.WriteString(yamlPad(indent) + "- " + yamlScalar(item) + "\n")
			}
		}
	default:
		b.WriteString(yamlScalar(v) + "\n")
	}
}

// emitYAMLMember — «ключ:» с продолжением значения.
func emitYAMLMember(b *strings.Builder, m member, indent int) {
	b.WriteString(yamlScalar(str(m.name)))
	b.WriteByte(':')
	switch m.value.kind {
	case kindObject:
		if len(m.value.members) == 0 {
			b.WriteString(" {}\n")
			return
		}
		b.WriteByte('\n')
		emitYAMLValue(b, m.value, indent+1)
	case kindArray:
		if len(m.value.items) == 0 {
			b.WriteString(" []\n")
			return
		}
		b.WriteByte('\n')
		emitYAMLValue(b, m.value, indent+1)
	default:
		b.WriteByte(' ')
		b.WriteString(yamlScalar(m.value))
		b.WriteByte('\n')
	}
}
