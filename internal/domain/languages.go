package domain

import "slices"

// Language — код языка локализуемых данных: названий определений каталога,
// введённых данными, и локализуемых текстов записей. Реестр закрыт кодом;
// новый язык — новым кодом здесь, строками бандлов internal/i18n и
// пин-тестом равенства двух реестров (i18n держит свой — он не импортирует
// domain). Отображаемые строки интерфейса и переговоры локали — internal/i18n.
type Language string

// Реестр кодов языков. en — канонический: название нового определения
// каталога обязано иметь английский вариант (правило импорта), варианты
// прочих языков — по наличию.
const (
	LanguageEn Language = "en"
	LanguageRu Language = "ru"
)

// languageOrder — стабильный порядок реестра (канонический язык первым;
// порядок задаёт откат при отсутствии перевода).
var languageOrder = []Language{LanguageEn, LanguageRu}

// Languages возвращает коды языков реестра в стабильном порядке.
func Languages() []Language {
	return slices.Clone(languageOrder)
}

// IsValid сообщает, входит ли код языка в реестр.
func (lang Language) IsValid() bool {
	return slices.Contains(languageOrder, lang)
}
