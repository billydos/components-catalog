package httpapi

import (
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/internal/presentation"
	"github.com/billydos/components-catalog/internal/service"
)

type names struct {
	presentation.Names
}

// newNames строит разрешитель по снимку каталога и локали запроса.
func newNames(snap *catalog.Snapshot, lang i18n.Language) names {
	return names{Names: presentation.Names{Snapshot: snap, Lang: lang}}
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

// localizable — тип атрибута допускает варианты по языкам (ltext,
// ltext_list).
func (nm names) localizable(code string) bool {
	def, ok := nm.Snapshot.Attribute(code)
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
	v, _ := nm.PickLocalized(a.Localized)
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

// variantText выбирает перевод каждого исполнения до объединения значений.
// Для смешанного или неустановленного языка общее поле lang опускается.
func (nm names) variantText(attrs []service.CardAttribute) (*string, string) {
	var lang string
	var parts []string
	seen := make(map[string]bool)
	for _, attr := range attrs {
		text, texts := attr.Text, attr.Texts
		current := nm.detectedLang(attr)
		if v, ok := nm.PickLocalized(attr.Localized); ok {
			text, texts, current = v.Text, v.Texts, v.Lang
		}
		if text != nil {
			texts = []string{*text}
		}
		for _, part := range texts {
			if seen[part] {
				continue
			}
			seen[part] = true
			if len(parts) == 0 {
				lang = current
			} else if lang != current {
				lang = ""
			}
			parts = append(parts, part)
		}
	}
	joined := strings.Join(parts, "; ")
	return &joined, lang
}
