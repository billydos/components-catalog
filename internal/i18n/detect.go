package i18n

import "unicode"

// Детектор языка текста по алфавиту — подсказка на выходе для локализуемых
// значений без объявленного языка (D14): транспорт подставляет его в поле
// lang, когда значение пришло простой строкой (файлы старого формата).
// Результат — подсказка, а не данные: в базу ничего не пишется, пороги
// контрактом хранения не являются.

// detectMinLetters — минимальное число букв кириллицы и латиницы, при
// котором текст вообще относится к языку реестра («КТ-13», «1П» — нотация).
const detectMinLetters = 3

// DetectLanguage определяет язык текста по преобладающему алфавиту:
// кириллица → ru, латиница → en. Язык не определён («»): букв меньше
// detectMinLetters (короткая нотация, цифры), алфавиты смешаны поровну либо
// буквы вне двух алфавитов (греческие символы).
func DetectLanguage(text string) Language {
	cyrillic, latin := 0, 0
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Cyrillic, r):
			cyrillic++
		case unicode.Is(unicode.Latin, r):
			latin++
		}
	}
	if cyrillic+latin < detectMinLetters {
		return ""
	}
	switch {
	case cyrillic > latin:
		return Ru
	case latin > cyrillic:
		return En
	}
	return ""
}
