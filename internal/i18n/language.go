package i18n

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// Language — язык отображаемых строк (D9). Канонический язык модуля — en.
type Language string

// Реестр языков: en — канонический (полнота сообщений обязательна), ru —
// полная локаль. Расширение — новым кодом здесь, форматами сообщений и
// названиями сида (пин-тесты полноты).
const (
	En Language = "en"
	Ru Language = "ru"
)

// languageOrder — стабильный порядок реестра.
var languageOrder = []Language{En, Ru}

// Languages возвращает языки реестра в стабильном порядке.
func Languages() []Language {
	return slices.Clone(languageOrder)
}

// IsValid сообщает, входит ли язык в реестр.
func (l Language) IsValid() bool {
	return slices.Contains(languageOrder, l)
}

// String возвращает код языка.
func (l Language) String() string {
	return string(l)
}

// ParseLanguage разбирает тег языка: точное совпадение кода либо базовый
// подтег («en-US» → en); регистр не важен. Второе значение — успех.
func ParseLanguage(tag string) (Language, bool) {
	base, _, _ := strings.Cut(strings.TrimSpace(tag), "-")
	switch base = strings.ToLower(base); Language(base) {
	case En:
		return En, true
	case Ru:
		return Ru, true
	}
	return "", false
}

// Negotiate выбирает язык по заголовку Accept-Language: теги с q-значениями
// по убыванию приоритета, совпадение по базовому подтегу; неподдерживаемые
// теги пропускаются, при пустом/непонятном заголовке — канонический en.
// q-параметр разбирается без учёта регистра префикса и пробелов вокруг
// значения («en; q=0.3»); кандидат с q=0 либо с битым q (не число, не
// конечное, вне [0,1]) — неприемлем и исключается из выбора.
func Negotiate(header string) Language {
	type candidate struct {
		tag string
		q   float64
	}
	var list []candidate
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		tag, params, _ := strings.Cut(part, ";")
		c := candidate{tag: strings.TrimSpace(tag), q: 1}
		acceptable := true
		for _, seg := range strings.Split(params, ";") {
			v, ok := cutQParam(strings.TrimSpace(seg))
			if !ok {
				continue
			}
			if q, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err != nil || !(q >= 0 && q <= 1) {
				acceptable = false
			} else {
				c.q = q
			}
			break
		}
		if acceptable && c.q > 0 && c.tag != "" && c.tag != "*" {
			list = append(list, c)
		}
	}
	slices.SortStableFunc(list, func(a, b candidate) int {
		return cmp.Compare(b.q, a.q)
	})
	for _, c := range list {
		if l, ok := ParseLanguage(c.tag); ok {
			return l
		}
	}
	return En
}

// cutQParam выделяет значение q-параметра («q=0.3», «Q=0.3»); имя
// параметра сравнивается без учёта регистра.
func cutQParam(params string) (string, bool) {
	name, val, has := strings.Cut(params, "=")
	if !has || !strings.EqualFold(strings.TrimSpace(name), "q") {
		return "", false
	}
	return val, true
}
