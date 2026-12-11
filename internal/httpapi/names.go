package httpapi

import (
	"strings"
	"sync"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/service"
)

// names — разрешитель отображаемых строк ответа (D9, D14): локаль запроса
// и накладываемый слой хранимых названий каталога. Название объекта
// каталога разрешается цепочкой хранимое → бандл → код (названия кодов
// сида — бандлы, кодов, введённых данными, — таблица catalog_names);
// словари, связанные с кодом (материал, подкласс, подстройка), — только
// бандлы. Слой берётся из кэша API по снимку каталога: глобального
// состояния нет, в одном процессе могут жить базы с разными названиями.
type names struct {
	lang i18n.Language
	ov   i18n.Overlay
	snap *catalog.Snapshot
}

// newNames строит разрешитель по снимку каталога, слою его названий и
// локали запроса.
func newNames(snap *catalog.Snapshot, ov i18n.Overlay, lang i18n.Language) names {
	return names{lang: lang, ov: ov, snap: snap}
}

// overlayCache — слой хранимых названий по снимку каталога: снимок
// иммутабен и заменяется целиком, поэтому слой строится один раз на
// снимок, а не на каждый запрос.
type overlayCache struct {
	mu   sync.Mutex // mu guards fields below
	snap *catalog.Snapshot
	ov   i18n.Overlay
}

// forSnapshot возвращает слой названий снимка (строит при первом обращении).
func (c *overlayCache) forSnapshot(snap *catalog.Snapshot) i18n.Overlay {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.snap != snap {
		var ov i18n.Overlay
		snap.EachName(func(entity, code, value, field, lang, text string) {
			ov.Add(entity, code, value, field, lang, text)
		})
		c.snap, c.ov = snap, ov
	}
	return c.ov
}

// overlayFor — слой хранимых названий снимка каталога (кэш по снимку).
func (a *API) overlayFor(snap *catalog.Snapshot) i18n.Overlay {
	return a.overlays.forSnapshot(snap)
}

// namesFor — разрешитель отображаемых строк ответа: снимок, локаль запроса
// и слой названий снимка.
func (a *API) namesFor(snap *catalog.Snapshot, lang i18n.Language) names {
	return newNames(snap, a.overlayFor(snap), lang)
}

func (nm names) KindName(code string) string          { return nm.ov.KindName(nm.lang, code) }
func (nm names) SystemName(code string) string        { return nm.ov.SystemName(nm.lang, code) }
func (nm names) SystemDescription(code string) string { return nm.ov.SystemDescription(nm.lang, code) }
func (nm names) UnitName(code string) string          { return nm.ov.UnitName(nm.lang, code) }
func (nm names) UnitSymbol(code string) string        { return nm.ov.UnitSymbol(nm.lang, code) }
func (nm names) ConditionName(code string) string     { return nm.ov.ConditionName(nm.lang, code) }
func (nm names) GroupName(code string) string         { return nm.ov.GroupName(nm.lang, code) }
func (nm names) ParameterName(code string) string     { return nm.ov.ParameterName(nm.lang, code) }
func (nm names) AttributeName(code string) string     { return nm.ov.AttributeName(nm.lang, code) }
func (nm names) RuleDescription(code string) string   { return nm.ov.RuleDescription(nm.lang, code) }
func (nm names) CategoryName(code string) string      { return nm.ov.CategoryName(nm.lang, code) }
func (nm names) SourceTypeName(code string) string    { return nm.ov.SourceTypeName(nm.lang, code) }
func (nm names) MaterialName(code string) string      { return i18n.MaterialName(nm.lang, code) }
func (nm names) SubclassName(code string) string      { return i18n.SubclassName(nm.lang, code) }
func (nm names) AdjustmentName(code string) string    { return i18n.AdjustmentName(nm.lang, code) }
func (nm names) ParameterValueName(p, v string) string {
	return nm.ov.ParameterValueName(nm.lang, p, v)
}
func (nm names) AttributeValueName(a, v string) string {
	return nm.ov.AttributeValueName(nm.lang, a, v)
}

// valueNames — названия enum-значений параметра либо атрибута по локали
// запроса: «значение → название», только значения с названием (значение-
// нотация отображается кодом). Хранимые названия — слой; бандлов для
// enum-значений нет.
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
