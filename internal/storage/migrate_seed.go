package storage

import (
	"context"

	"github.com/billydos/components-catalog/internal/catalog"
)

// Шаг миграции 19 — названия стартового каталога переходят в данные
// (D15): с этого выпуска бандлы internal/i18n отображаемых строк названий
// не содержат, названия несёт сид (строкой на язык) и таблица
// catalog_names. Свежая база получает названия при сидировании;
// существующая — этим шагом, иначе после обновления модуля названия
// каталога отображались бы кодами.
//
// seedCatalog доводит каталог существующей базы до сида модуля в части,
// нужной локализации:
//   - типы: локализуемые атрибуты сида (ltext, ltext_list), оставшиеся в
//     базе text/text_list (типы до D14), получают тип сида той же
//     списочности (text → ltext, text_list → ltext_list) — значения без
//     языка остаются корректными, объектная форма становится доступной;
//   - названия: группы названий сида (определения, enum-значения и
//     словари, связанные с кодом) для объектов каталога базы вставляются,
//     если группы ещё нет.
//
// Существующие строки не перезаписываются: хранимые перекрытия названий
// и локальные правки определений остаются. Кодов сида, которых в базе
// нет, шаг не вводит — эволюция каталога по-прежнему данными (секция
// catalog файла наполнения). Пустой каталог (база ещё не сидировалась)
// шаг не трогает: названия принесёт сидирование при открытии. Шаг
// идемпотентен: повторное применение ничего не меняет.
//
// Шаг читает сид модуля на момент миграции — единственный шаг реестра с
// набором данных вне собственного текста (документированное исключение из
// правила неизменяемости шагов, план 09 §3). Следствия для баз, мигрирующих
// позже релиза: исправление текста названия в сиде до них доходит, а на
// уже мигрированные базы — нет (там правки переносят импортом каталога);
// код, переименованный или удалённый в сиде, остаётся в старой базе без
// названия и отображается кодом.
func seedCatalog(ctx context.Context, tx *Tx, in catalog.Input) error {
	snap, err := tx.LoadSnapshot(ctx)
	if err != nil {
		return err
	}
	if len(snap.Kinds) == 0 {
		return nil
	}
	for _, a := range in.Attributes {
		cur, ok := snap.Attribute(a.Code)
		if !ok || !a.Type.Localizable() {
			continue
		}
		// Только типы до D14 и той же списочности: text → ltext_list
		// превращал бы скалярный атрибут в список на локально правленной базе.
		if (cur.Type != catalog.AttrText && cur.Type != catalog.AttrTextList) ||
			cur.Type.List() != a.Type.List() {
			continue
		}
		if _, err := tx.exec(ctx,
			`UPDATE attributes SET value_type = @type WHERE code = @code`,
			map[string]any{"type": string(a.Type), "code": a.Code}); err != nil {
			return err
		}
	}
	existing := make(map[catalog.NameKey]bool, len(snap.Names))
	for _, r := range snap.Names {
		existing[r.Key()] = true
	}
	var batch [][]any
	for _, r := range in.NameRows() {
		if existing[r.Key()] || !snap.HasNameObject(r.Key()) {
			continue
		}
		batch = append(batch, []any{string(r.Entity), r.Code, r.Value, r.Field, r.Lang, r.Text})
	}
	if len(batch) == 0 {
		return nil
	}
	return tx.insertMulti(ctx, "catalog_names",
		"entity, code, value, field, lang, text_value", batch)
}
