package seed

import (
	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

// Названия стартового каталога и словарей, связанных с кодом, — данные
// сида (D15): по языку (names_en.go, names_ru.go), хранятся строкой на
// язык (таблица catalog_names) и разрешаются на краю цепочкой хранимое
// (запрошенный язык → en) → код. Бандлы internal/i18n отображаемых строк
// названий не содержат — только сообщения интерфейса. Существующую базу
// названиям сида обучает шаг миграции 19.

// catalogNames — названия стартового каталога и словарей, связанных с
// кодом, на одном языке по группам (подраздел, поле названия); тексты по
// кодам.
type catalogNames struct {
	kinds              map[string]string            // код класса → название
	systems            map[string]string            // код системы обозначений → имя
	systemDescriptions map[string]string            // код системы обозначений → пояснение
	units              map[string]string            // код единицы → название
	unitSymbols        map[string]string            // код единицы → символ
	categories         map[string]string            // код категории → название
	sourceTypes        map[string]string            // код типа источника → название
	conditions         map[string]string            // код условия измерения → название
	groups             map[string]string            // код группы параметров → название
	parameters         map[string]string            // код параметра → название
	attributes         map[string]string            // код атрибута → название
	rules              map[string]string            // код правила валидации → описание
	enumValues         map[string]map[string]string // код атрибута → enum-значение → название

	// Словари, связанные с кодом: названия несёт только сид.
	materials         map[string]string // код материала → название
	subclasses        map[string]string // код подкласса → название
	adjustments       map[string]string // код способа подстройки → название
	designationFields map[string]string // код поля разбора → название
	priorities        map[string]string // код градации значимости → название
}

// seedNames — хранимые названия сида по группам «подраздел, код,
// enum-значение, поле» → тексты по языкам.
func seedNames() map[catalog.NameKey]catalog.Localized {
	out := make(map[catalog.NameKey]catalog.Localized, 512)
	put := func(lang string, entity catalog.NameEntity, code, value, field, text string) {
		key := catalog.NameKey{Entity: entity, Code: code, Value: value, Field: field}
		lv := out[key]
		if lv == nil {
			lv = catalog.Localized{}
			out[key] = lv
		}
		lv[lang] = text
	}
	for lang, n := range map[string]catalogNames{
		string(domain.LanguageEn): namesEn(),
		string(domain.LanguageRu): namesRu(),
	} {
		for code, text := range n.kinds {
			put(lang, catalog.NameKinds, code, "", catalog.NameField, text)
		}
		for code, text := range n.systems {
			put(lang, catalog.NameSystems, code, "", catalog.NameField, text)
		}
		for code, text := range n.systemDescriptions {
			put(lang, catalog.NameSystems, code, "", catalog.DescriptionField, text)
		}
		for code, text := range n.units {
			put(lang, catalog.NameUnits, code, "", catalog.NameField, text)
		}
		for code, text := range n.unitSymbols {
			put(lang, catalog.NameUnits, code, "", catalog.SymbolField, text)
		}
		for code, text := range n.categories {
			put(lang, catalog.NameCategories, code, "", catalog.NameField, text)
		}
		for code, text := range n.sourceTypes {
			put(lang, catalog.NameSourceTypes, code, "", catalog.NameField, text)
		}
		for code, text := range n.conditions {
			put(lang, catalog.NameConditions, code, "", catalog.NameField, text)
		}
		for code, text := range n.groups {
			put(lang, catalog.NameGroups, code, "", catalog.NameField, text)
		}
		for code, text := range n.parameters {
			put(lang, catalog.NameParameters, code, "", catalog.NameField, text)
		}
		for code, text := range n.attributes {
			put(lang, catalog.NameAttributes, code, "", catalog.NameField, text)
		}
		for code, text := range n.rules {
			put(lang, catalog.NameRules, code, "", catalog.NameField, text)
		}
		for attr, values := range n.enumValues {
			for value, text := range values {
				put(lang, catalog.NameAttributes, attr, value, catalog.NameField, text)
			}
		}
		for code, text := range n.materials {
			put(lang, catalog.NameMaterials, code, "", catalog.NameField, text)
		}
		for code, text := range n.subclasses {
			put(lang, catalog.NameSubclasses, code, "", catalog.NameField, text)
		}
		for code, text := range n.adjustments {
			put(lang, catalog.NameAdjustments, code, "", catalog.NameField, text)
		}
		for code, text := range n.designationFields {
			put(lang, catalog.NameDesignationFields, code, "", catalog.NameField, text)
		}
		for code, text := range n.priorities {
			put(lang, catalog.NamePriorities, code, "", catalog.NameField, text)
		}
	}
	return out
}
