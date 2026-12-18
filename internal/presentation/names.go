// Package presentation объединяет выбор отображаемых названий для CLI и REST.
package presentation

import (
	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/i18n"
)

// Names разрешает названия для одной команды или запроса. Снимок хранит
// индекс переводов. Если названия на заданном языке нет, используется
// английское название, затем код. У необязательных подписей нет подстановки кода.
type Names struct {
	Snapshot *catalog.Snapshot
	Lang     i18n.Language
}

// name — название определения по цепочке «хранимое → en → код».
func (nm Names) name(entity catalog.NameEntity, code, field string) string {
	return nm.Snapshot.NameOrCode(catalog.DefinitionName(entity, code, field), string(nm.Lang))
}

// KindName возвращает название класса.
func (nm Names) KindName(code string) string {
	return nm.name(catalog.NameKinds, code, catalog.NameField)
}

// SystemName возвращает название системы обозначений.
func (nm Names) SystemName(code string) string {
	return nm.name(catalog.NameSystems, code, catalog.NameField)
}

// UnitName возвращает название единицы.
func (nm Names) UnitName(code string) string {
	return nm.name(catalog.NameUnits, code, catalog.NameField)
}

// UnitSymbol возвращает символ единицы.
func (nm Names) UnitSymbol(code string) string {
	return nm.name(catalog.NameUnits, code, catalog.SymbolField)
}

// ConditionName возвращает название условия измерения.
func (nm Names) ConditionName(code string) string {
	return nm.name(catalog.NameConditions, code, catalog.NameField)
}

// GroupName возвращает название группы параметров.
func (nm Names) GroupName(code string) string {
	return nm.name(catalog.NameGroups, code, catalog.NameField)
}

// ParameterName возвращает название параметра.
func (nm Names) ParameterName(code string) string {
	return nm.name(catalog.NameParameters, code, catalog.NameField)
}

// AttributeName возвращает название атрибута.
func (nm Names) AttributeName(code string) string {
	return nm.name(catalog.NameAttributes, code, catalog.NameField)
}

// RuleDescription возвращает название правила проверки.
func (nm Names) RuleDescription(code string) string {
	return nm.name(catalog.NameRules, code, catalog.NameField)
}

// CategoryName возвращает название категории.
func (nm Names) CategoryName(code string) string {
	return nm.name(catalog.NameCategories, code, catalog.NameField)
}

// SourceTypeName возвращает название типа источника.
func (nm Names) SourceTypeName(code string) string {
	return nm.name(catalog.NameSourceTypes, code, catalog.NameField)
}

// MaterialName возвращает название материала.
func (nm Names) MaterialName(code string) string {
	return nm.name(catalog.NameMaterials, code, catalog.NameField)
}

// SubclassName возвращает название подкласса.
func (nm Names) SubclassName(code string) string {
	return nm.name(catalog.NameSubclasses, code, catalog.NameField)
}

// AdjustmentName возвращает название способа подстройки.
func (nm Names) AdjustmentName(code string) string {
	return nm.name(catalog.NameAdjustments, code, catalog.NameField)
}

// PriorityName возвращает название градации значимости.
func (nm Names) PriorityName(code string) string {
	return nm.name(catalog.NamePriorities, code, catalog.NameField)
}

// DesignationField — название поля разбора обозначения.
func (nm Names) DesignationField(code string) string {
	return nm.name(catalog.NameDesignationFields, code, catalog.NameField)
}

// SystemDescription — пояснение системы обозначений (пусто, если нет).
func (nm Names) SystemDescription(code string) string {
	key := catalog.DefinitionName(catalog.NameSystems, code, catalog.DescriptionField)
	return nm.Snapshot.NameIn(key, string(nm.Lang))
}

// ParameterValueName возвращает название enum-значения параметра или пустую строку.
func (nm Names) ParameterValueName(p, v string) string {
	return nm.Snapshot.NameIn(catalog.EnumValueName(catalog.NameParameters, p, v), string(nm.Lang))
}

// AttributeValueName возвращает название enum-значения атрибута или пустую строку.
func (nm Names) AttributeValueName(a, v string) string {
	return nm.Snapshot.NameIn(catalog.EnumValueName(catalog.NameAttributes, a, v), string(nm.Lang))
}

// PickLocalized выбирает вариант по локали команды или запроса.
// При отсутствии вариантов возвращает false.
func (nm Names) PickLocalized(variants []catalog.LocalizedText) (catalog.LocalizedText, bool) {
	return catalog.PickLocalized(variants, string(nm.Lang))
}
