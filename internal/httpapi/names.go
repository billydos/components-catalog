package httpapi

import (
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/service"
)

// names — разрешитель отображаемых строк ответа (D9, D15): локаль запроса
// и снимок каталога. Названия объектов каталога и словарей, связанных с
// кодом, — данные снимка (цепочка хранимое → en → код); сообщения —
// бандлы internal/i18n. Снимок иммутабен — разрешитель строится на запрос
// без копирования данных.
type names struct {
	lang i18n.Language
	snap *catalog.Snapshot
}

// newNames строит разрешитель по снимку каталога и локали запроса.
func newNames(snap *catalog.Snapshot, lang i18n.Language) names {
	return names{lang: lang, snap: snap}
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
func (nm names) UnitName(code string) string {
	return nm.name(catalog.NameUnits, code, catalog.NameField)
}
func (nm names) UnitSymbol(code string) string {
	return nm.name(catalog.NameUnits, code, catalog.SymbolField)
}
func (nm names) ConditionName(code string) string {
	return nm.name(catalog.NameConditions, code, catalog.NameField)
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
func (nm names) RuleDescription(code string) string {
	return nm.name(catalog.NameRules, code, catalog.NameField)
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

// SystemDescription — пояснение системы обозначений (пусто, если нет).
func (nm names) SystemDescription(code string) string {
	key := catalog.DefinitionName(catalog.NameSystems, code, catalog.DescriptionField)
	return nm.snap.NameIn(key, string(nm.lang))
}

// ParameterValueName, AttributeValueName — названия enum-значений по
// локали (пусто — значения-нотация без названия).
func (nm names) ParameterValueName(p, v string) string {
	return nm.snap.NameIn(catalog.EnumValueName(catalog.NameParameters, p, v), string(nm.lang))
}

func (nm names) AttributeValueName(a, v string) string {
	return nm.snap.NameIn(catalog.EnumValueName(catalog.NameAttributes, a, v), string(nm.lang))
}

// valueNames — названия enum-значений параметра либо атрибута по локали
// запроса: «значение → название», только значения с названием (значение-
// нотация отображается кодом).
func (nm names) valueNames(attribute bool, owner string, values []string) map[string]string {
	var out map[string]string
	for _, v := range values {
		var name string
		if attribute {
			name = nm.AttributeValueName(owner, v)
		} else {
			name = nm.ParameterValueName(owner, v)
		}
		if name == "" {
			continue
		}
		if out == nil {
			out = make(map[string]string, len(values))
		}
		out[v] = name
	}
	return out
}

// codeByName канонизирует значение словарного поля либо фильтра: точный код
// из допустимых либо название любого из хранимых языков → код.
func (nm names) codeByName(entity catalog.NameEntity, value string, codes []string) (string, bool) {
	return nm.snap.CodeByName(entity, value, codes)
}

// localizable — тип атрибута допускает варианты по языкам (ltext,
// ltext_list).
func (nm names) localizable(code string) bool {
	def, ok := nm.snap.Attribute(code)
	return ok && def.Type.Localizable()
}

// resolvedText — текст локализуемого значения на выходе транспорта.
type resolvedText struct {
	text      *string        // текст по локали запроса
	texts     []string       // список по локали запроса (ltext_list)
	lang      string         // язык фактически отданного текста; пусто — не определён
	textLangs map[string]any // все варианты: «код языка → строка | массив строк»
}

// resolveText выбирает вариант локализуемого значения по локали запроса
// (D14): запрошенный язык → en → первый доступный по реестру
// (непереведённый текст лучше пустого, язык помечается полем lang).
func (nm names) resolveText(a service.CardAttribute) resolvedText {
	if len(a.Localized) == 0 {
		return resolvedText{text: a.Text, texts: a.Texts}
	}
	v, _ := catalog.PickLocalized(a.Localized, string(nm.lang))
	out := resolvedText{lang: v.Lang, textLangs: make(map[string]any, len(a.Localized))}
	if v.Text != nil {
		out.text = v.Text
	}
	if v.Texts != nil {
		out.texts = v.Texts
	}
	for _, lv := range a.Localized {
		switch {
		case lv.Text != nil:
			out.textLangs[lv.Lang] = *lv.Text
		case lv.Texts != nil:
			out.textLangs[lv.Lang] = lv.Texts
		}
	}
	return out
}

// detectedLang — язык текста значения без объявленного языка: подсказка
// по алфавиту (D14), только у локализуемых атрибутов; пусто — не определён.
func (nm names) detectedLang(a service.CardAttribute) string {
	if !nm.localizable(a.Code) || len(a.Localized) > 0 {
		return ""
	}
	switch {
	case a.Text != nil:
		return string(i18n.DetectLanguage(*a.Text))
	case len(a.Texts) > 0:
		return string(i18n.DetectLanguage(strings.Join(a.Texts, " ")))
	}
	return ""
}
