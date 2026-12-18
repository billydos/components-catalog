package catalog

import (
	"maps"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/domain"
)

// Хранимые названия кодов (D14, D15): названия всех кодов каталога и
// словарей, связанных с кодом, — данные строкой на язык (таблица
// catalog_names). Сид несёт названия стартового каталога и словарей;
// секция catalog файла наполнения — названия вводимых кодов. Названия
// приходят с той же строкой, что вводит код, и замещаются по группе
// целиком. Группа названий — объект (подраздел, код определения, код
// enum-значения, поле): во входе ключ группы отсутствует — группа не
// меняется, ключ задан — группа заменяется по языкам (пустая карта —
// названия группы снимаются).

// NameEntity — подраздел, которому принадлежит название: подраздел
// каталога (значения совпадают с ключами секции catalog файла наполнения)
// либо словарь, связанный с кодом.
type NameEntity string

// Подразделы каталога с хранимыми названиями (все именуемые подразделы;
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

// Словари, связанные с кодом: реестры internal/domain и градации
// catalog.Priority. Расширяются только правкой кода, названия им несёт
// исключительно сид — секция catalog файла наполнения этих подразделов
// не имеет.
const (
	NameMaterials         NameEntity = "materials"
	NameSubclasses        NameEntity = "subclasses"
	NameAdjustments       NameEntity = "adjustments"
	NameDesignationFields NameEntity = "designation_fields"
	NamePriorities        NameEntity = "priorities"
)

// Поля названия: name — у любого именуемого объекта, symbol — только
// units, description — только designation_systems.
const (
	NameField        = "name"
	SymbolField      = "symbol"
	DescriptionField = "description"
)

// nameEntities — именуемые подразделы в стабильном порядке (порядок
// обхода и сообщений об ошибках): каталог, затем словари.
var nameEntities = []NameEntity{
	NameKinds, NameSystems, NameUnits, NameCategories, NameSourceTypes,
	NameConditions, NameGroups, NameParameters, NameAttributes, NameRules,
	NameMaterials, NameSubclasses, NameAdjustments, NameDesignationFields, NamePriorities,
}

// Localized — текст по языкам: код языка (реестр domain.Languages) →
// непустая строка.
type Localized map[string]string

// NameKey — группа названий одного объекта: подраздел, код определения,
// код enum-значения (пустая строка — само определение) и поле. Для
// enum-значения поле всегда name.
type NameKey struct {
	Entity NameEntity
	Code   string
	Value  string
	Field  string
}

// DefinitionName — группа названия определения (объект целиком): подраздел,
// код и поле.
func DefinitionName(entity NameEntity, code, field string) NameKey {
	return NameKey{Entity: entity, Code: code, Field: field}
}

// EnumValueName — группа названия enum-значения параметра либо атрибута.
func EnumValueName(entity NameEntity, owner, value string) NameKey {
	return NameKey{Entity: entity, Code: owner, Value: value, Field: NameField}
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

// isDictionary сообщает, что подраздел — словарь, связанный с кодом.
func isDictionary(entity NameEntity) bool {
	switch entity {
	case NameMaterials, NameSubclasses, NameAdjustments, NameDesignationFields, NamePriorities:
		return true
	}
	return false
}

// DictionaryCodes — коды словаря, связанного с кодом, в порядке реестра
// (пусто — подраздел не словарь).
func DictionaryCodes(entity NameEntity) []string {
	switch entity {
	case NameMaterials:
		out := make([]string, 0, 8)
		for _, m := range domain.Materials() {
			out = append(out, m.Code)
		}
		return out
	case NameSubclasses:
		return domain.SubclassCodes()
	case NameAdjustments:
		return domain.AdjustmentCodes()
	case NameDesignationFields:
		return domain.DesignationFieldCodes()
	case NamePriorities:
		return []string{string(PriorityPrimary), string(PrioritySecondary), string(PriorityTertiary)}
	}
	return nil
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
// и строк (словари, связанные с кодом, строк входа не имеют).
func nameObjects(in *Input) []nameRow {
	var out []nameRow
	add := func(entity NameEntity, code string, enums []string) {
		out = append(out, nameRow{
			NameObject: NameObject{Entity: entity, Code: code},
			enums:      enums,
		})
	}
	for _, k := range in.Kinds {
		add(NameKinds, string(k.Code), nil)
	}
	for _, r := range in.Systems {
		add(NameSystems, string(r.Code), nil)
	}
	for _, r := range in.Units {
		add(NameUnits, r.Code, nil)
	}
	for _, r := range in.Categories {
		add(NameCategories, r.Code, nil)
	}
	for _, r := range in.SourceTypes {
		add(NameSourceTypes, r.Code, nil)
	}
	for _, r := range in.Conditions {
		add(NameConditions, r.Code, nil)
	}
	for _, r := range in.Groups {
		add(NameGroups, r.Code, nil)
	}
	for _, r := range in.Parameters {
		add(NameParameters, r.Code, r.EnumValues)
	}
	for _, r := range in.Attributes {
		add(NameAttributes, r.Code, r.EnumValues)
	}
	for _, r := range in.Rules {
		add(NameRules, r.Code, nil)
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
// enum-значений, выбывших из списка строки, и названия кодов словарей вне
// реестра не попадают.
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
			out = appendNameRows(out, key, in.Names[key])
		}
	}
	for key, lv := range in.Names {
		if isDictionary(key.Entity) && slices.Contains(DictionaryCodes(key.Entity), key.Code) {
			out = appendNameRows(out, key, lv)
		}
	}
	SortNames(out)
	return out
}

// appendNameRows — строки группы: непустые (после trim) тексты по языкам.
func appendNameRows(out []NameRow, key NameKey, lv Localized) []NameRow {
	for lang, text := range lv {
		if text = strings.TrimSpace(text); text != "" {
			out = append(out, NameRow{
				Entity: key.Entity, Code: key.Code, Value: key.Value,
				Field: key.Field, Lang: lang, Text: text,
			})
		}
	}
	return out
}

// validateNames — внутренняя согласованность названий входа: ключ ссылается
// на строку входа того же подраздела (для словарей — на код реестра), поле
// и enum-значение допустимы для объекта, языки входят в реестр, тексты
// непусты.
func validateNames(in Input) []Problem {
	var probs []Problem
	rows := make(map[NameObject]nameRow, len(in.Names))
	for _, r := range nameObjects(&in) {
		rows[r.NameObject] = r
		// Экспорт делает каждое значение ключом enum_names. Пустой ключ
		// занят названием определения, а по краям ключей импорт убирает пробелы.
		for _, value := range r.enums {
			if value == "" || value != strings.TrimSpace(value) {
				probs = append(probs, metaProblem(domain.MsgMetaEnumValueInvalid, r.Code, value))
			}
		}
	}
	for _, key := range slices.SortedFunc(maps.Keys(in.Names), CompareNameKeys) {
		if !nameFieldValid(key.Entity, key.Value, key.Field) {
			probs = append(probs, metaProblem(domain.MsgMetaNameField,
				string(key.Entity), key.Code, key.Field))
			continue
		}
		if isDictionary(key.Entity) {
			if !slices.Contains(DictionaryCodes(key.Entity), key.Code) {
				probs = append(probs, metaProblem(domain.MsgMetaNameDictionaryCode,
					string(key.Entity), key.Code))
				continue
			}
		} else {
			row, ok := rows[key.object()]
			if !ok {
				probs = append(probs, metaProblem(domain.MsgMetaNameNoRow,
					string(key.Entity), key.Code))
				continue
			}
			if key.Value != "" && !slices.Contains(row.enums, key.Value) {
				probs = append(probs, metaProblem(domain.MsgMetaNameEnumValue,
					key.Code, key.Value))
				continue
			}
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

// object — объект названий группы (enum-значение принадлежит своему
// определению).
func (key NameKey) object() NameObject {
	return NameObject{Entity: key.Entity, Code: key.Code}
}

// nameFieldValid — допустимость поля названия для объекта: name — у любого
// именуемого объекта, symbol — только units, description — только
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

// validateTypeChanges разрешает добавить переводы без изменения формы
// значения. Остальные переходы требуют преобразования уже записанных данных.
func validateTypeChanges(base *Snapshot, in Input) []Problem {
	if base == nil {
		return nil
	}
	var probs []Problem
	for _, a := range in.Attributes {
		cur, ok := base.Attribute(a.Code)
		if !ok || cur.Type == a.Type ||
			cur.Type == AttrText && a.Type == AttrLText ||
			cur.Type == AttrTextList && a.Type == AttrLTextList {
			continue
		}
		id := domain.MsgMetaAttrTypeChange
		if cur.Type.Localizable() && !a.Type.Localizable() {
			id = domain.MsgMetaAttrLocalizedType
		}
		probs = append(probs, metaProblem(id, a.Code, string(cur.Type), string(a.Type)))
	}
	return probs
}

// CheckImportNames проверяет name.en при создании определения и замене
// его названия. Без ключа name существующая строка сохраняет все языки.
// Правило не зависит от происхождения кода и не применяется при сидировании.
func CheckImportNames(base *Snapshot, in Input) []Problem {
	var probs []Problem
	for _, r := range nameObjects(&in) {
		key := DefinitionName(r.Entity, r.Code, NameField)
		names, set := in.Names[key]
		if r.Code == "" || strings.TrimSpace(names[string(domain.LanguageEn)]) != "" {
			continue
		}
		id := domain.MsgMetaNameEnRequired
		if base.HasNameObject(key) {
			if !set {
				continue
			}
			id = domain.MsgMetaNameEnMissing
		}
		probs = append(probs, metaProblem(id, string(r.Entity), r.Code))
	}
	return probs
}

// HasNameObject сообщает, есть ли объект названий: определение с кодом
// подраздела в снимке (для enum-значения — само значение в списке
// параметра либо атрибута); код словаря, связанного с кодом, — в реестре
// (реестр не зависит от снимка).
func (s *Snapshot) HasNameObject(key NameKey) bool {
	if isDictionary(key.Entity) {
		return key.Value == "" && slices.Contains(DictionaryCodes(key.Entity), key.Code)
	}
	if s == nil {
		return false
	}
	switch key.Entity {
	case NameParameters, NameAttributes:
		var enums []string
		var ok bool
		if key.Entity == NameParameters {
			var def *ParameterDef
			if def, ok = s.Parameter(key.Code); ok {
				enums = def.EnumValues
			}
		} else {
			var def *AttributeDef
			if def, ok = s.Attribute(key.Code); ok {
				enums = def.EnumValues
			}
		}
		return ok && (key.Value == "" || slices.Contains(enums, key.Value))
	case NameKinds:
		_, ok := s.Kind(domain.Kind(key.Code))
		return ok
	case NameSystems:
		_, ok := s.System(domain.System(key.Code))
		return ok
	case NameUnits:
		_, ok := s.Unit(key.Code)
		return ok
	case NameCategories:
		_, ok := s.Category(key.Code)
		return ok
	case NameSourceTypes:
		_, ok := s.SourceType(key.Code)
		return ok
	case NameConditions:
		_, ok := s.Condition(key.Code)
		return ok
	case NameGroups:
		_, ok := s.Group(key.Code)
		return ok
	case NameRules:
		return key.Code != "" && slices.ContainsFunc(s.Rules, func(r RuleDef) bool { return r.Code == key.Code })
	}
	return false
}

// nameIndex — индекс хранимых названий по группам; строится один раз при
// первом обращении к названиям (снимок считается заполненным до чтения).
func (s *Snapshot) nameIndex() map[NameKey]Localized {
	s.namesOnce.Do(func() {
		idx := make(map[NameKey]Localized, len(s.Names))
		for _, r := range s.Names {
			key := r.Key()
			if idx[key] == nil {
				idx[key] = make(Localized, 2)
			}
			idx[key][r.Lang] = r.Text
		}
		s.nameIdx = idx
	})
	return s.nameIdx
}

// Name возвращает хранимое название группы на языке lang без отката;
// false — названия на этом языке нет.
func (s *Snapshot) Name(key NameKey, lang string) (string, bool) {
	if s == nil {
		return "", false
	}
	text, ok := s.nameIndex()[key][lang]
	return text, ok && text != ""
}

// NameIn возвращает название группы для языка want с откатом на
// канонический en; пустая строка — названия нет.
func (s *Snapshot) NameIn(key NameKey, want string) string {
	if text, ok := s.Name(key, want); ok {
		return text
	}
	if want == string(domain.LanguageEn) {
		return ""
	}
	text, _ := s.Name(key, string(domain.LanguageEn))
	return text
}

// NameOrCode — NameIn, а без названия — сам код объекта: последняя
// инстанция цепочки разрешения названия на краю (хранимое → en → код).
func (s *Snapshot) NameOrCode(key NameKey, want string) string {
	if text := s.NameIn(key, want); text != "" {
		return text
	}
	return key.Code
}

// NamesOf возвращает копию названий группы снимка «язык → текст»; nil —
// названий нет.
func (s *Snapshot) NamesOf(key NameKey) Localized {
	if s == nil {
		return nil
	}
	names := s.nameIndex()[key]
	if names == nil {
		return nil
	}
	return maps.Clone(names)
}

// CodeByName возвращает точный код либо единственный код с таким названием
// на любом языке. Пустое, неизвестное или неоднозначное название даёт false.
func (s *Snapshot) CodeByName(entity NameEntity, name string, codes []string) (string, bool) {
	matches := s.codesByName(entity, name, codes)
	if len(matches) != 1 {
		return "", false
	}
	return matches[0], true
}

func (s *Snapshot) codesByName(entity NameEntity, name string, codes []string) []string {
	if name == "" {
		return nil
	}
	if slices.Contains(codes, name) {
		return []string{name}
	}
	if s == nil {
		return nil
	}
	var matches []string
	idx := s.nameIndex()
	for _, code := range codes {
		for _, text := range idx[DefinitionName(entity, code, NameField)] {
			if text == name {
				matches = append(matches, code)
				break
			}
		}
	}
	return matches
}

// CanonicalFilter разрешает словарный фильтр CLI или REST по коду либо
// названию на любом языке. Для base канонизирует обозначение. Прочие
// текстовые поля сохраняет без изменений.
func (s *Snapshot) CanonicalFilter(field, value string) (string, error) {
	var entity NameEntity
	var unknown domain.MsgID
	switch field {
	case "material":
		entity, unknown = NameMaterials, domain.MsgUnknownMaterial
	case "subclass":
		entity, unknown = NameSubclasses, domain.MsgUnknownSubclass
	case "adjustment":
		entity, unknown = NameAdjustments, domain.MsgUnknownAdjust
	case "category":
		entity, unknown = NameCategories, domain.MsgUnknownCategory
	case domain.FieldBase:
		return domain.Canonicalize(value)
	default:
		return value, nil
	}
	codes := DictionaryCodes(entity)
	if entity == NameCategories {
		codes = s.CategoryCodes()
	}
	matches := s.codesByName(entity, value, codes)
	switch len(matches) {
	case 0:
		if entity == NameMaterials {
			return "", domain.NewErrorf(domain.CodeValidationFailed, unknown, value)
		}
		return "", domain.NewErrorf(domain.CodeValidationFailed, unknown, value, strings.Join(codes, ", "))
	case 1:
		return matches[0], nil
	default:
		return "", domain.NewErrorf(domain.CodeValidationFailed, domain.MsgAmbiguousDictionaryName, field, value, strings.Join(matches, ", "))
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
// списка строки, уходят вместе со значениями. Названия словарей, связанных
// с кодом, замещаются по группам ключей входа (несёт только сид); прочие
// объекты не затрагиваются.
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
	for key := range in.Names {
		if key.Code != "" && slices.Contains(DictionaryCodes(key.Entity), key.Code) {
			touched[key.object()] = true
		}
	}
	out.Names = slices.DeleteFunc(out.Names, func(row NameRow) bool {
		return touched[row.object()]
	})
	out.Names = append(out.Names, in.NameRows()...)
	SortNames(out.Names)
}
