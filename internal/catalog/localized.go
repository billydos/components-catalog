package catalog

import (
	"slices"

	"github.com/billydos/components-catalog/internal/domain"
)

// Локализуемые значения атрибутов (D14): ltext и ltext_list принимают
// значение без объявленного языка (простая форма файла наполнения — файлы
// прежнего формата импортируются без обработки) либо варианты по языкам.

// LocalizedText — вариант значения локализуемого атрибута на одном языке:
// Text (ltext) либо Texts (ltext_list; порядок элементов значим).
type LocalizedText struct {
	Lang  string
	Text  *string
	Texts []string
}

// PickLocalized выбирает вариант значения для языка want (код языка либо
// пустая строка): запрошенный язык → канонический en → первый доступный
// в порядке реестра. Непереведённый текст лучше пустого: транспорт
// помечает его поле lang. Второе значение — успех (вариантов нет).
func PickLocalized(variants []LocalizedText, want string) (LocalizedText, bool) {
	if len(variants) == 0 {
		return LocalizedText{}, false
	}
	if want != "" {
		if v, ok := findLocalized(variants, want); ok {
			return v, true
		}
		if v, ok := findLocalized(variants, string(domain.LanguageEn)); ok {
			return v, true
		}
	}
	order := domain.Languages()
	for _, lang := range order {
		if v, ok := findLocalized(variants, string(lang)); ok {
			return v, true
		}
	}
	// Язык вне реестра (защита чтения): первый вариант в порядке записи.
	return variants[0], true
}

func findLocalized(variants []LocalizedText, lang string) (LocalizedText, bool) {
	if i := slices.IndexFunc(variants, func(v LocalizedText) bool { return v.Lang == lang }); i >= 0 {
		return variants[i], true
	}
	return LocalizedText{}, false
}

// SameLocalized — равенство вариантов по языку и текстам (сравнение
// состояния записи: порядок вариантов и элементов значим). Форма варианта
// не значима: Text и список из одного элемента — одно и то же (хранение
// читает каждый вариант списком строк).
func SameLocalized(a, b []LocalizedText) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Lang != b[i].Lang || !slices.Equal(localizedTexts(a[i]), localizedTexts(b[i])) {
			return false
		}
	}
	return true
}

// localizedTexts — тексты варианта: Texts, либо единственный Text.
func localizedTexts(v LocalizedText) []string {
	if v.Texts != nil {
		return v.Texts
	}
	if v.Text != nil {
		return []string{*v.Text}
	}
	return nil
}
