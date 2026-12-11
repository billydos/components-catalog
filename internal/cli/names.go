package cli

import (
	"strconv"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/service"
)

// names — разрешитель отображаемых строк вывода (D9, D15): локаль команды
// (--lang) и снимок каталога. Названия объектов каталога и словарей,
// связанных с кодом, — данные снимка (цепочка хранимое → en → код);
// сообщения — каталог internal/i18n. Снимок строится на команду:
// открытой базы либо сида в памяти (service.SeedSnapshot — работа без
// базы).
type names struct {
	lang i18n.Language
	snap *catalog.Snapshot
}

// newNames строит разрешитель по снимку каталога и локали команды.
func newNames(snap *catalog.Snapshot, lang i18n.Language) names {
	return names{lang: lang, snap: snap}
}

// msg — сообщение каталога по локали команды.
func (nm names) msg(id domain.MsgID, args ...any) string {
	return i18n.Message(nm.lang, string(id), args...)
}

// name — название определения по цепочке «хранимое → en → код».
func (nm names) name(entity catalog.NameEntity, code, field string) string {
	return nm.snap.NameOrCode(catalog.DefinitionName(entity, code, field), string(nm.lang))
}

func (nm names) KindName(code string) string {
	return nm.name(catalog.NameKinds, code, catalog.NameField)
}
func (nm names) SystemName(code string) string {
	return nm.name(catalog.NameSystems, code, catalog.NameField)
}
func (nm names) UnitSymbol(code string) string {
	return nm.name(catalog.NameUnits, code, catalog.SymbolField)
}
func (nm names) GroupName(code string) string {
	return nm.name(catalog.NameGroups, code, catalog.NameField)
}
func (nm names) ParameterName(code string) string {
	return nm.name(catalog.NameParameters, code, catalog.NameField)
}
func (nm names) AttributeName(code string) string {
	return nm.name(catalog.NameAttributes, code, catalog.NameField)
}
func (nm names) CategoryName(code string) string {
	return nm.name(catalog.NameCategories, code, catalog.NameField)
}
func (nm names) SourceTypeName(code string) string {
	return nm.name(catalog.NameSourceTypes, code, catalog.NameField)
}
func (nm names) MaterialName(code string) string {
	return nm.name(catalog.NameMaterials, code, catalog.NameField)
}
func (nm names) SubclassName(code string) string {
	return nm.name(catalog.NameSubclasses, code, catalog.NameField)
}
func (nm names) AdjustmentName(code string) string {
	return nm.name(catalog.NameAdjustments, code, catalog.NameField)
}
func (nm names) PriorityName(code string) string {
	return nm.name(catalog.NamePriorities, code, catalog.NameField)
}

// DesignationField — название поля разбора обозначения.
func (nm names) DesignationField(code string) string {
	return nm.name(catalog.NameDesignationFields, code, catalog.NameField)
}

// AttributeValueName — название enum-значения атрибута по локали команды
// (пусто — значение-нотация либо атрибут не enum): выводится вслед за
// кодом в скобках.
func (nm names) AttributeValueName(a, v string) string {
	return nm.snap.NameIn(catalog.EnumValueName(catalog.NameAttributes, a, v), string(nm.lang))
}

// FormatValue — значение с единицей по локали команды: символ единицы —
// данные снимка, значения с инженерными приставками собирает код.
func (nm names) FormatValue(unit string, v float64) string {
	return i18n.FormatValue(nm.lang, unit, v, nm.UnitSymbol)
}

// codeByName канонизирует значение словарного фильтра: точный код либо
// название любого из хранимых языков → код.
func (nm names) codeByName(entity catalog.NameEntity, value string, codes []string) (string, bool) {
	return nm.snap.CodeByName(entity, value, codes)
}

// attrText — текст значения атрибута для строки карточки: локализуемое
// значение — вариант по локали команды (запрошенный язык → en → первый
// доступный, D14), далее текст/список одной строкой через «; », число —
// компактной записью локали.
func (nm names) attrText(a service.CardAttribute) string {
	if len(a.Localized) > 0 {
		if v, ok := catalog.PickLocalized(a.Localized, string(nm.lang)); ok {
			switch {
			case v.Text != nil:
				return *v.Text
			case v.Texts != nil:
				return joinParts(v.Texts)
			}
		}
	}
	switch {
	case a.Text != nil:
		return *a.Text
	case a.Texts != nil:
		return joinParts(a.Texts)
	case a.Num != nil:
		return i18n.FormatNumber(nm.lang, *a.Num)
	case a.Bool != nil:
		return strconv.FormatBool(*a.Bool)
	}
	return ""
}

// enumValueName — название enum-значения атрибута по локали команды
// (пусто — значение-нотация либо атрибут не enum): выводится вслед за
// кодом в скобках.
func (nm names) enumValueName(a service.CardAttribute) string {
	if a.Text == nil || len(a.Localized) > 0 {
		return ""
	}
	if def, ok := nm.snap.Attribute(a.Code); !ok || def.Type != catalog.AttrEnum {
		return ""
	}
	return nm.AttributeValueName(a.Code, *a.Text)
}
