package cli

import (
	"strconv"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/presentation"
	"github.com/billydos/components-catalog/internal/service"
)

type names struct {
	presentation.Names
}

// newNames строит разрешитель по снимку каталога и локали команды.
func newNames(snap *catalog.Snapshot, lang i18n.Language) names {
	return names{Names: presentation.Names{Snapshot: snap, Lang: lang}}
}

// msg — сообщение каталога по локали команды.
func (nm names) msg(id domain.MsgID, args ...any) string {
	return i18n.Message(nm.Lang, string(id), args...)
}

// FormatValue — значение с единицей по локали команды: символ единицы —
// данные снимка, значения с инженерными приставками собирает код.
func (nm names) FormatValue(unit string, v float64) string {
	return i18n.FormatValue(nm.Lang, unit, v, nm.UnitSymbol)
}

// attrText — текст значения атрибута для строки карточки: локализуемое
// значение — вариант по локали команды (запрошенный язык → en → первый
// доступный, D14), далее текст/список одной строкой через «; », число —
// компактной записью локали.
func (nm names) attrText(a service.CardAttribute) string {
	if len(a.Localized) > 0 {
		if v, ok := nm.PickLocalized(a.Localized); ok {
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
		return i18n.FormatNumber(nm.Lang, *a.Num)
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
	if def, ok := nm.Snapshot.Attribute(a.Code); !ok || def.Type != catalog.AttrEnum {
		return ""
	}
	return nm.AttributeValueName(a.Code, *a.Text)
}
