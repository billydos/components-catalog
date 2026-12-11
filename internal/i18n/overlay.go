package i18n

import "strings"

// Overlay — накладываемый слой хранимых названий каталога поверх бандлов
// (D14): названия кодов, введённых данными, хранятся в базе строкой на
// язык и приходят с секцией catalog файла наполнения. Нулевое значение —
// пустой слой (только бандлы). Разрешение названия: хранимое (запрошенный
// язык → en) → бандл (запрошенный язык → en) → код сущности; хранимое
// выигрывает, поэтому им же исправляют название кода сида. Слой строится
// из снимка каталога (Add по строкам снимка): REST кэширует его по снимку,
// CLI строит на команду. Глобального состояния нет: в одном процессе могут
// жить базы с разными названиями.
type Overlay struct {
	strings map[string]map[Language]string // ключ бандла → язык → текст
}

// Entity names — подразделы каталога с хранимыми названиями (ключи секции
// catalog файла наполнения; соответствие константам internal/catalog
// закреплено пин-тестом). Словари, связанные с кодом (material, subclass,
// adjustment, поля разбора, градации значимости), хранимых названий не
// имеют — их расширение и так требует правки кода.
const (
	EntityKinds       = "kinds"
	EntitySystems     = "designation_systems"
	EntityUnits       = "units"
	EntityCategories  = "categories"
	EntitySourceTypes = "source_types"
	EntityConditions  = "conditions"
	EntityGroups      = "parameter_groups"
	EntityParameters  = "parameters"
	EntityAttributes  = "attributes"
	EntityRules       = "validation_rules"
)

// Поля хранимого названия сверх name: symbol — только units,
// description — только designation_systems.
const (
	FieldName        = "name"
	FieldSymbol      = "symbol"
	FieldDescription = "description"
)

// entityPrefix — ключ названия определения по подразделу каталога.
var entityPrefix = map[string]string{
	EntityKinds:       "kind.",
	EntitySystems:     "system.",
	EntityUnits:       "unit.",
	EntityCategories:  "category.",
	EntitySourceTypes: "sourcetype.",
	EntityConditions:  "condition.",
	EntityGroups:      "group.",
	EntityParameters:  "param.",
	EntityAttributes:  "attr.",
	EntityRules:       "rule.",
}

// Add добавляет хранимое название в форме таблицы catalog_names: entity —
// подраздел каталога, code — код определения, value — код enum-значения
// (пустая строка — само определение), field — name | symbol | description,
// lang — код языка, text — текст. Возвращает false: подраздел, поле или
// язык неизвестны либо текст пуст — строка не добавлена.
func (ov *Overlay) Add(entity, code, value, field, lang, text string) bool {
	if ov.strings == nil {
		ov.strings = make(map[string]map[Language]string)
	}
	l := Language(lang)
	if code == "" || text == "" || !l.IsValid() {
		return false
	}
	var key string
	switch {
	case value != "":
		// Название enum-значения: только у параметров и атрибутов, в бандлы
		// не попадает (префиксы parenum./attrenum. — ключи только слоя).
		if field != FieldName || (entity != EntityParameters && entity != EntityAttributes) {
			return false
		}
		key = "parenum." + code + "." + value
		if entity == EntityAttributes {
			key = "attrenum." + code + "." + value
		}
	case field == FieldName:
		prefix, ok := entityPrefix[entity]
		if !ok {
			return false
		}
		key = prefix + code
	case field == FieldSymbol && entity == EntityUnits:
		key = "unit." + code + ".symbol"
	case field == FieldDescription && entity == EntitySystems:
		key = "system." + code + ".description"
	default:
		return false
	}
	if ov.strings[key] == nil {
		ov.strings[key] = make(map[Language]string, 1)
	}
	ov.strings[key][l] = text
	return true
}

// Len — число хранимых строк слоя (для тестов и диагностики).
func (ov Overlay) Len() int {
	n := 0
	for _, v := range ov.strings {
		n += len(v)
	}
	return n
}

// Has сообщает, есть ли хранимое название по ключу бандла в языке
// (для тестов; без fallback).
func (ov Overlay) Has(l Language, key string) bool {
	s, ok := ov.strings[key][l]
	return ok && s != ""
}

// lookup — название по ключу: хранимое (запрошенный язык → en) → бандл
// (запрошенный язык → en) → fallback.
func (ov Overlay) lookup(l Language, key, fallback string) string {
	if !l.IsValid() {
		l = En
	}
	if s, ok := ov.strings[key][l]; ok && s != "" {
		return s
	}
	if l != En {
		if s, ok := ov.strings[key][En]; ok && s != "" {
			return s
		}
	}
	return resolve(l, key, fallback)
}

// KindName — название класса: хранимое → бандл → код.
func (ov Overlay) KindName(l Language, code string) string {
	return ov.lookup(l, "kind."+code, code)
}

// SystemName — имя системы обозначений: хранимое → бандл → код.
func (ov Overlay) SystemName(l Language, code string) string {
	return ov.lookup(l, "system."+code, code)
}

// SystemDescription — пояснение системы обозначений: хранимое → бандл → «».
func (ov Overlay) SystemDescription(l Language, code string) string {
	return ov.lookup(l, "system."+code+".description", "")
}

// UnitName — название единицы: хранимое → бандл → код.
func (ov Overlay) UnitName(l Language, code string) string {
	return ov.lookup(l, "unit."+code+".name", code)
}

// UnitSymbol — символ единицы: хранимое → бандл → код.
func (ov Overlay) UnitSymbol(l Language, code string) string {
	return ov.lookup(l, "unit."+code+".symbol", code)
}

// ConditionName — название условия измерения: хранимое → бандл → код.
func (ov Overlay) ConditionName(l Language, code string) string {
	return ov.lookup(l, "condition."+code, code)
}

// GroupName — название группы параметров: хранимое → бандл → код.
func (ov Overlay) GroupName(l Language, code string) string {
	return ov.lookup(l, "group."+code, code)
}

// ParameterName — название параметра: хранимое → бандл → код.
func (ov Overlay) ParameterName(l Language, code string) string {
	return ov.lookup(l, "param."+code, code)
}

// AttributeName — название атрибута: хранимое → бандл → код.
func (ov Overlay) AttributeName(l Language, code string) string {
	return ov.lookup(l, "attr."+code, code)
}

// RuleDescription — описание правила валидации: хранимое → бандл → код.
func (ov Overlay) RuleDescription(l Language, code string) string {
	return ov.lookup(l, "rule."+code, code)
}

// CategoryName — название категории: хранимое → бандл → код.
func (ov Overlay) CategoryName(l Language, code string) string {
	return ov.lookup(l, "category."+code, code)
}

// SourceTypeName — название типа источника: хранимое → бандл → код.
func (ov Overlay) SourceTypeName(l Language, code string) string {
	return ov.lookup(l, "sourcetype."+code, code)
}

// ParameterValueName — хранимое название enum-значения параметра
// (запрошенный язык → en); пустая строка — названия нет (значение-нотация
// отображается кодом).
func (ov Overlay) ParameterValueName(l Language, parameter, value string) string {
	return ov.enumValueName(l, "parenum."+parameter+"."+value)
}

// AttributeValueName — хранимое название enum-значения атрибута
// (запрошенный язык → en); пустая строка — названия нет.
func (ov Overlay) AttributeValueName(l Language, attribute, value string) string {
	return ov.enumValueName(l, "attrenum."+attribute+"."+value)
}

func (ov Overlay) enumValueName(l Language, key string) string {
	if !l.IsValid() {
		l = En
	}
	if s, ok := ov.strings[key][l]; ok && s != "" {
		return s
	}
	if l != En {
		if s, ok := ov.strings[key][En]; ok && s != "" {
			return s
		}
	}
	return ""
}

// CategoryCode канонизирует вход значения категории по кодам словаря
// каталога (для фильтров поиска на краю): точный код, либо хранимое
// название любого языка, либо название из бандлов → код.
func (ov Overlay) CategoryCode(codeOrDisplay string, codes []string) (string, bool) {
	if codeOrDisplay == "" {
		return "", false
	}
	for _, code := range codes {
		if code == codeOrDisplay {
			return code, true
		}
	}
	for key, byLang := range ov.strings {
		code, ok := strings.CutPrefix(key, "category.")
		if !ok {
			continue
		}
		for _, s := range byLang {
			if s != codeOrDisplay {
				continue
			}
			for _, known := range codes {
				if known == code {
					return code, true
				}
			}
		}
	}
	return CategoryCode(codeOrDisplay, codes)
}

// FormatValue — значение с единицей по локали (как FormatValue): единица с
// хранимым символом слоя выводится им там, где приставка не потребовалась
// (инженерные приставки связаны с кодом канонических единиц и с
// хранимым символом не комбинируются: «4,7 кВ» собирает FormatValue).
func (ov Overlay) FormatValue(l Language, unit string, v float64) string {
	if unit != "" && len(ov.strings["unit."+unit+".symbol"]) > 0 {
		return formatValue(l, unit, v, ov.UnitSymbol)
	}
	return FormatValue(l, unit, v)
}
