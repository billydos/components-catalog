package cli

import (
	"strconv"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/service"
)

// names — разрешитель отображаемых строк вывода (D9, D14): локаль команды
// (--lang) и накладываемый слой хранимых названий каталога. Название
// объекта каталога разрешается цепочкой хранимое → бандл → код (названия
// кодов сида — бандлы, кодов, введённых данными, — таблица catalog_names);
// словари, связанные с кодом, и сообщения — только бандлы. Слой строится
// из снимка каталога на команду: глобального состояния нет. Снимок может
// отсутствовать (разбор обозначения без базы) — тогда названия только из
// бандлов.
type names struct {
	lang i18n.Language
	ov   i18n.Overlay
	snap *catalog.Snapshot
}

// newNames строит разрешитель по снимку каталога (nil — без снимка) и
// локали команды.
func newNames(snap *catalog.Snapshot, lang i18n.Language) names {
	var ov i18n.Overlay
	snap.EachName(func(entity, code, value, field, lang, text string) {
		ov.Add(entity, code, value, field, lang, text)
	})
	return names{lang: lang, ov: ov, snap: snap}
}

// msg — сообщение каталога по локали команды.
func (nm names) msg(id domain.MsgID, args ...any) string {
	return i18n.Message(nm.lang, string(id), args...)
}

func (nm names) KindName(code string) string       { return nm.ov.KindName(nm.lang, code) }
func (nm names) SystemName(code string) string     { return nm.ov.SystemName(nm.lang, code) }
func (nm names) UnitSymbol(code string) string     { return nm.ov.UnitSymbol(nm.lang, code) }
func (nm names) GroupName(code string) string      { return nm.ov.GroupName(nm.lang, code) }
func (nm names) ParameterName(code string) string  { return nm.ov.ParameterName(nm.lang, code) }
func (nm names) AttributeName(code string) string  { return nm.ov.AttributeName(nm.lang, code) }
func (nm names) CategoryName(code string) string   { return nm.ov.CategoryName(nm.lang, code) }
func (nm names) SourceTypeName(code string) string { return nm.ov.SourceTypeName(nm.lang, code) }
func (nm names) MaterialName(code string) string   { return i18n.MaterialName(nm.lang, code) }
func (nm names) SubclassName(code string) string   { return i18n.SubclassName(nm.lang, code) }
func (nm names) AdjustmentName(code string) string { return i18n.AdjustmentName(nm.lang, code) }
func (nm names) PriorityName(code string) string   { return i18n.PriorityName(nm.lang, code) }
func (nm names) AttributeValueName(a, v string) string {
	return nm.ov.AttributeValueName(nm.lang, a, v)
}

// FormatValue — значение с единицей по локали команды (символ единицы —
// слой → бандл).
func (nm names) FormatValue(unit string, v float64) string {
	return nm.ov.FormatValue(nm.lang, unit, v)
}

// categoryCode канонизирует значение словарного фильтра категории по
// кодам каталога: код, хранимое название любого языка, название из бандлов.
func (nm names) categoryCode(value string, codes []string) (string, bool) {
	return nm.ov.CategoryCode(value, codes)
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
	if nm.snap == nil || a.Text == nil || len(a.Localized) > 0 {
		return ""
	}
	if def, ok := nm.snap.Attribute(a.Code); !ok || def.Type != catalog.AttrEnum {
		return ""
	}
	return nm.AttributeValueName(a.Code, *a.Text)
}
