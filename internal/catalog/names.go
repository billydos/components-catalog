package catalog

import (
	"maps"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/domain"
)

// Хранимые названия определений каталога (D14). Коды сида получают
// названия из бандлов internal/i18n; коды, введённые данными, — из секции
// catalog файла наполнения: названия хранятся строкой на язык (таблица
// catalog_names), приходят с той же строкой, что вводит код, и замещаются
// по группе целиком. Группа названий — объект (подраздел, код определения,
// код enum-значения, поле): во входе ключ группы отсутствует — группа не
// меняется, ключ задан — группа заменяется по языкам (пустая карта —
// названия группы снимаются).

// NameEntity — подраздел каталога, которому принадлежит название; значения
// совпадают с ключами подразделов секции catalog файла наполнения.
type NameEntity string

// Подразделы с хранимыми названиями (все именуемые подразделы каталога;
// привязки систем и правил к классам имён не имеют).
const (
	NameKinds       NameEntity = "kinds"
	NameSystems     NameEntity = "designation_systems"
	NameUnits       NameEntity = "units"
	NameCategories  NameEntity = "categories"
	NameSourceTypes NameEntity = "source_types"
	NameConditions  NameEntity = "conditions"
	NameGroups      NameEntity = "parameter_groups"
	NameParameters  NameEntity = "parameters"
	NameAttributes  NameEntity = "attributes"
	NameRules       NameEntity = "validation_rules"
)

// Поля названия: name — у любого именуемого подраздела, symbol — только
// units, description — только designation_systems.
const (
	NameField        = "name"
	SymbolField      = "symbol"
	DescriptionField = "description"
)

// nameEntities — именуемые подразделы в стабильном порядке (порядок
// обхода и сообщений об ошибках).
var nameEntities = []NameEntity{
	NameKinds, NameSystems, NameUnits, NameCategories, NameSourceTypes,
	NameConditions, NameGroups, NameParameters, NameAttributes, NameRules,
}

// Localized — текст по языкам: код языка (реестр domain.Languages) →
// непустая строка.
type Localized map[string]string

// NameKey — группа названий одного объекта: подраздел, код определения,
// код enum-значения ("" — само определение) и поле. Для enum-значения
// поле всегда name.
type NameKey struct {
	Entity NameEntity
	Code   string
	Value  string
	Field  string
}

// NameRow — строка таблицы catalog_names: пара «язык → текст» группы
// названий.
type NameRow struct {
	Entity NameEntity
	Code   string
	Value  string
	Field  string
	Lang   string
	Text   string
}

// Key — группа названий строки.
func (row NameRow) Key() NameKey {
	return NameKey{Entity: row.Entity, Code: row.Code, Value: row.Value, Field: row.Field}
}

// object — объект названий строки: именуемая строка входа либо снимка.
func (row NameRow) object() NameObject {
	return NameObject{Entity: row.Entity, Code: row.Code}
}

// CompareNameKeys — канонический порядок групп названий (подраздел по
// порядку nameEntities, затем код, enum-значение, поле).
func CompareNameKeys(a, b NameKey) int {
	if c := slices.Index(nameEntities, a.Entity) - slices.Index(nameEntities, b.Entity); c != 0 {
		return c
	}
	if c := strings.Compare(a.Code, b.Code); c != 0 {
		return c
	}
	if c := strings.Compare(a.Value, b.Value); c != 0 {
		return c
	}
	return strings.Compare(a.Field, b.Field)
}

// SortNames упорядочивает строки названий в каноническом порядке: группа
// (CompareNameKeys), внутри группы — код языка. Порядок одинаков у чтения
// из БД и применения каталога.
func SortNames(rows []NameRow) {
	slices.SortFunc(rows, func(a, b NameRow) int {
		if c := CompareNameKeys(a.Key(), b.Key()); c != 0 {
			return c
		}
		return strings.Compare(a.Lang, b.Lang)
	})
}

// NameObject — объект названий: именуемая строка каталога (подраздел,
// код определения).
type NameObject struct {
	Entity NameEntity
	Code   string
}

// nameRow — именуемая строка входа: объект и enum-значения (у параметра
// либо атрибута).
type nameRow struct {
	NameObject
	enums []string
}

// nameObjects перечисляет именуемые строки входа в порядке подразделов
// и строк.
func nameObjects(in *Input) []nameRow {
	var out []nameRow
	add := func(entity NameEntity, code string, enums []string) {
		out = append(out, nameRow{
			NameObject: NameObject{Entity: entity, Code: code},
			enums:      enums,
		})
	}
	for _, entity := range nameEntities {
		switch entity {
		case NameKinds:
			for _, r := range in.Kinds {
				add(entity, string(r.Code), nil)
			}
		case NameSystems:
			for _, r := range in.Systems {
				add(entity, string(r.Code), nil)
			}
		case NameUnits:
			for _, r := range in.Units {
				add(entity, r.Code, nil)
			}
		case NameCategories:
			for _, r := range in.Categories {
				add(entity, r.Code, nil)
			}
		case NameSourceTypes:
			for _, r := range in.SourceTypes {
				add(entity, r.Code, nil)
			}
		case NameConditions:
			for _, r := range in.Conditions {
				add(entity, r.Code, nil)
			}
		case NameGroups:
			for _, r := range in.Groups {
				add(entity, r.Code, nil)
			}
		case NameParameters:
			for _, r := range in.Parameters {
				add(entity, r.Code, r.EnumValues)
			}
		case NameAttributes:
			for _, r := range in.Attributes {
				add(entity, r.Code, r.EnumValues)
			}
		case NameRules:
			for _, r := range in.Rules {
				add(entity, r.Code, nil)
			}
		}
	}
	return out
}

// NameTargets — объекты входа с непустым кодом: записи каталога замещают
// хранимые названия по объекту.
func (in Input) NameTargets() []NameObject {
	var out []NameObject
	for _, r := range nameObjects(&in) {
		if r.Code != "" {
			out = append(out, r.NameObject)
		}
	}
	return out
}

// indexNameRows — строки названий по объектам.
func indexNameRows(rows []NameRow) map[NameObject][]NameRow {
	out := make(map[NameObject][]NameRow)
	for _, row := range rows {
		object := row.object()
		out[object] = append(out[object], row)
	}
	return out
}

// indexNameKeys — ключи групп названий по объектам.
func indexNameKeys(names map[NameKey]Localized) map[NameObject][]NameKey {
	out := make(map[NameObject][]NameKey, len(names))
	for key := range names {
		object := NameObject{Entity: key.Entity, Code: key.Code}
		out[object] = append(out[object], key)
	}
	return out
}

// NameRows — строки хранимых названий входа в каноническом порядке: по
// группам карты Names; nil и пустая карта — строк нет. Названия
// enum-значений, выбывших из списка строки, не попадают.
func (in Input) NameRows() []NameRow {
	if len(in.Names) == 0 {
		return nil
	}
	byObject := indexNameKeys(in.Names)
	var out []NameRow
	for _, r := range nameObjects(&in) {
		for _, key := range byObject[r.NameObject] {
			if key.Value != "" && !slices.Contains(r.enums, key.Value) {
				continue
			}
			for lang, text := range in.Names[key] {
				if text = strings.TrimSpace(text); text != "" {
					out = append(out, NameRow{
						Entity: key.Entity, Code: key.Code, Value: key.Value,
						Field: key.Field, Lang: lang, Text: text,
					})
				}
			}
		}
	}
	SortNames(out)
	return out
}

// validateNames — внутренняя согласованность названий входа: ключ
// ссылается на строку входа того же подраздела, поле и enum-значение
// допустимы для объекта, языки входят в реестр, тексты непусты.
func validateNames(in Input) []Problem {
	rows := make(map[NameObject]nameRow, len(in.Names))
	for _, r := range nameObjects(&in) {
		rows[r.NameObject] = r
	}
	var probs []Problem
	for _, key := range slices.SortedFunc(maps.Keys(in.Names), CompareNameKeys) {
		row, ok := rows[NameObject{Entity: key.Entity, Code: key.Code}]
		if !ok {
			probs = append(probs, metaProblem(domain.MsgMetaNameNoRow,
				string(key.Entity), key.Code))
			continue
		}
		if !nameFieldValid(key.Entity, key.Value, key.Field) {
			probs = append(probs, metaProblem(domain.MsgMetaNameField,
				string(key.Entity), key.Code, key.Field))
			continue
		}
		if key.Value != "" && len(in.Names[key]) > 0 && !slices.Contains(row.enums, key.Value) {
			probs = append(probs, metaProblem(domain.MsgMetaNameEnumValue,
				key.Code, key.Value))
			continue
		}
		for _, lang := range slices.Sorted(maps.Keys(in.Names[key])) {
			if !domain.Language(lang).IsValid() {
				probs = append(probs, metaProblem(domain.MsgMetaNameLanguage,
					string(key.Entity), key.Code, lang))
				continue
			}
			if strings.TrimSpace(in.Names[key][lang]) == "" {
				probs = append(probs, metaProblem(domain.MsgMetaNameEmpty,
					string(key.Entity), key.Code, lang))
			}
		}
	}
	return probs
}

// nameFieldValid — допустимость поля названия для объекта: name — у любого
// именуемого подраздела, symbol — только units, description — только
// designation_systems; enum-значение — только у параметров и атрибутов
// и только с полем name.
func nameFieldValid(entity NameEntity, value, field string) bool {
	if value != "" {
		return field == NameField && (entity == NameParameters || entity == NameAttributes)
	}
	switch field {
	case NameField:
		return slices.Contains(nameEntities, entity)
	case SymbolField:
		return entity == NameUnits
	case DescriptionField:
		return entity == NameSystems
	}
	return false
}

// validateTypeChanges — смена типа атрибута с локализуемого на
// нелокализуемый запрещена: хранимые варианты по языкам перестали бы
// читаться и экспортироваться в форме, которую принимает новый тип.
// Обратный переход (text → ltext) свободен: значения без языка остаются
// корректными.
func validateTypeChanges(base *Snapshot, in Input) []Problem {
	if base == nil {
		return nil
	}
	var probs []Problem
	for _, a := range in.Attributes {
		cur, ok := base.Attribute(a.Code)
		if !ok || !cur.Type.Localizable() || a.Type.Localizable() {
			continue
		}
		probs = append(probs, metaProblem(domain.MsgMetaAttrLocalizedType,
			a.Code, string(cur.Type), string(a.Type)))
	}
	return probs
}

// CheckImportNames — правило импорта каталога: код, которого нет в снимке
// base, обязан нести название на каноническом en (name.en) — каждый
// отображаемый код каталога имеет английское название: данные — в
// хранилище. Исключение — коды, чьё английское название обеспечено вне
// хранилища: known сообщает, что код входит в сид модуля (название — в
// бандлах, тест полноты); nil — таких кодов нет. К сидированию правило не
// применяется. Проблемы — в порядке подразделов и строк входа.
func CheckImportNames(base *Snapshot, in Input, known func(entity NameEntity, code string) bool) []Problem {
	if known == nil {
		known = func(NameEntity, string) bool { return false }
	}
	var probs []Problem
	for _, r := range nameObjects(&in) {
		if r.Code == "" || snapshotHasCode(base, r.Entity, r.Code) {
			continue
		}
		name := in.Names[NameKey{Entity: r.Entity, Code: r.Code, Field: NameField}][string(domain.LanguageEn)]
		if strings.TrimSpace(name) == "" && !known(r.Entity, r.Code) {
			probs = append(probs, metaProblem(domain.MsgMetaNameEnRequired,
				string(r.Entity), r.Code))
		}
	}
	return probs
}

// snapshotHasCode — есть ли в снимке определение с кодом подраздела.
func snapshotHasCode(s *Snapshot, entity NameEntity, code string) bool {
	if s == nil {
		return false
	}
	switch entity {
	case NameKinds:
		_, ok := s.Kind(domain.Kind(code))
		return ok
	case NameSystems:
		_, ok := s.System(domain.System(code))
		return ok
	case NameUnits:
		_, ok := s.Unit(code)
		return ok
	case NameCategories:
		_, ok := s.Category(code)
		return ok
	case NameSourceTypes:
		_, ok := s.SourceType(code)
		return ok
	case NameConditions:
		_, ok := s.Condition(code)
		return ok
	case NameGroups:
		_, ok := s.Group(code)
		return ok
	case NameParameters:
		_, ok := s.Parameter(code)
		return ok
	case NameAttributes:
		_, ok := s.Attribute(code)
		return ok
	case NameRules:
		return slices.ContainsFunc(s.Rules, func(r RuleDef) bool { return r.Code == code })
	}
	return false
}

// NamesOf возвращает хранимые названия группы снимка: копия «язык →
// текст», nil — названий нет.
func (s *Snapshot) NamesOf(entity NameEntity, code, value, field string) Localized {
	if s == nil {
		return nil
	}
	var out Localized
	for _, r := range s.Names {
		if r.Entity == entity && r.Code == code && r.Value == value && r.Field == field {
			if out == nil {
				out = make(Localized, 1)
			}
			out[r.Lang] = r.Text
		}
	}
	return out
}

// EachName перебирает строки хранимых названий снимка в каноническом
// порядке групп; сигнатура callback — форма Overlay.Add internal/i18n.
func (s *Snapshot) EachName(yield func(entity, code, value, field, lang, text string)) {
	if s == nil {
		return
	}
	for _, r := range s.Names {
		yield(string(r.Entity), r.Code, r.Value, r.Field, r.Lang, r.Text)
	}
}

// fillNameDefaults дополняет названия строк входа группами снимка base:
// для кода, уже существующего в base, группы без ключа во входе
// переписываются из base — записываются те же названия, что
// валидировались (как sort_order и градация priority). Группы, заданные
// входом, не трогаются. Названия enum-значений, выбывших из списка
// строки, переносятся пустой группой: запись каталога снимет их вместе
// со значениями. Вход не мутирует: копируется карта названий.
func fillNameDefaults(base *Snapshot, in Input) Input {
	if base == nil || len(base.Names) == 0 {
		return in
	}
	byObject := indexNameRows(base.Names)
	var names map[NameKey]Localized
	for _, r := range nameObjects(&in) {
		for _, row := range byObject[r.NameObject] {
			key := row.Key()
			if _, set := in.Names[key]; set {
				continue
			}
			if names == nil {
				names = make(map[NameKey]Localized, len(in.Names)+len(byObject[r.NameObject]))
				maps.Copy(names, in.Names)
			}
			if key.Value != "" && !slices.Contains(r.enums, key.Value) {
				if _, set := names[key]; !set {
					names[key] = Localized{}
				}
				continue
			}
			if group, set := names[key]; set {
				group[row.Lang] = row.Text
				continue
			}
			names[key] = Localized{row.Lang: row.Text}
		}
	}
	if names != nil {
		in.Names = names
	}
	return in
}

// applyNames переносит названия входа в снимок: для каждой именуемой
// строки входа названия её объекта замещаются строками NameRows входа —
// FillDefaults дополнил вход группами снимка, поэтому набор полон (группы
// снимка, перекрытые группами входа); названия enum-значений, выбывших из
// списка строки, уходят вместе со значениями. Прочие объекты не
// затрагиваются.
func applyNames(out *Snapshot, in Input) {
	if len(in.Names) == 0 {
		return
	}
	touched := make(map[NameObject]bool)
	for _, r := range nameObjects(&in) {
		if r.Code != "" {
			touched[r.NameObject] = true
		}
	}
	out.Names = slices.DeleteFunc(out.Names, func(row NameRow) bool {
		return touched[row.object()]
	})
	out.Names = append(out.Names, in.NameRows()...)
	SortNames(out.Names)
}
