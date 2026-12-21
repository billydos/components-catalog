package storage

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"github.com/billydos/components-catalog/internal/domain"
)

// Ключи schema_meta (docs/plan/02-database.md §2.1).
const (
	metaSchemaVersion   = "schema_version"
	metaCatalogRevision = "catalog_revision"
	metaDataRevision    = "data_revision"
)

// EnsureCreated выполняет полный DDL (CREATE … IF NOT EXISTS) и записывает
// schema_version, catalog_revision и data_revision, если их ещё нет
// (docs/plan/02-database.md §5). Гонка-безопасна: вставка меты подавляет
// конфликт уникальности атомарно (ON CONFLICT DO NOTHING) — конкурентное
// создание той же меты ошибки не даёт. Возвращает true, если база
// создана этим вызовом (мета была вставлена).
func (d *DB) EnsureCreated(ctx context.Context) (bool, error) {
	// База прежней версии не мутируется: версия сверяется до DDL,
	// отказ schema_version_mismatch оставляет базу нетронутой (D5 —
	// отказ без изменений, а не после частичного применения).
	if err := d.refuseForeignSchema(ctx); err != nil {
		return false, err
	}
	tx, err := d.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck — откат нефиксированной транзакции

	for _, stmt := range ddlFor(d.dialect) {
		for attempt := 0; ; attempt++ {
			_, err := tx.exec(ctx, stmt, nil)
			if err == nil {
				break
			}
			// Гонка параллельного EnsureCreated: CREATE … IF NOT EXISTS не
			// атомарно в проверке существования — конкурент успел создать
			// объект, повтор оператора видит его созданным.
			if attempt < 3 && isAlreadyExistsError(err) {
				continue
			}
			return false, domain.NewErrorf(domain.CodeStorageDDLFailed,
				domain.MsgStorageDDL, err.Error())
		}
	}
	created := false
	for key, value := range map[string]string{
		metaSchemaVersion:   strconv.Itoa(SchemaVersion),
		metaCatalogRevision: "1",
		metaDataRevision:    "1",
	} {
		res, err := tx.exec(ctx, `
INSERT INTO schema_meta(key, value)
SELECT @key, @value
WHERE NOT EXISTS (SELECT 1 FROM schema_meta WHERE key = @key)
ON CONFLICT DO NOTHING`,
			map[string]any{"key": key, "value": value})
		if err != nil {
			return false, err
		}
		if n, _ := res.RowsAffected(); n > 0 && key == metaSchemaVersion {
			created = true
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	if err := d.CheckSchema(ctx); err != nil {
		return false, err
	}
	return created, nil
}

// refuseForeignSchema отвергает базу версии, отличной от версии модуля,
// до выполнения DDL (чтение без записи). Отсутствие меты (таблицы либо
// строки) и нечисловая версия — не отказ: эти случаи разбирает путь
// создания/CheckSchema после DDL с их каноническими ошибками
// (database_not_initialized), как до введения предпроверки.
func (d *DB) refuseForeignSchema(ctx context.Context) error {
	var version string
	err := d.queryRow(ctx, `SELECT value FROM schema_meta WHERE key = @key`,
		map[string]any{"key": metaSchemaVersion}).Scan(&version)
	if err != nil {
		if isNoTableError(err) || errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	v, convErr := strconv.Atoi(strings.TrimSpace(version))
	if convErr != nil {
		return nil
	}
	if v == SchemaVersion {
		return nil
	}
	if err := ClassifySchemaVersion(v); err != nil {
		return err
	}
	// База прежней версии поддерживаемого диапазона: DDL не выполняется,
	// подъём — явный migrate (совет — в тексте mismatch).
	return domain.SchemaVersionMismatch(v, SchemaVersion)
}

// ClassifySchemaVersion — отказ для версии схемы вне поддерживаемого
// диапазона (план 09 §1): новее модуля — schema_version_mismatch
// (обновить модуль), старее SchemaBaseline — schema_version_unsupported
// (пересоздание импортом). Версия в [SchemaBaseline, SchemaVersion)
// — nil: решение о ней за вызывающим (EnsureCreated/CheckSchema
// отказывают mismatch с советом выполнить migrate, Migrate поднимает
// базу шагами). Единая точка правила для storage и service.
func ClassifySchemaVersion(v int) error {
	switch {
	case v > SchemaVersion:
		return domain.SchemaVersionMismatch(v, SchemaVersion)
	case v < SchemaBaseline:
		return domain.SchemaVersionUnsupported(v, SchemaBaseline)
	}
	return nil
}

// CheckSchema читает schema_meta.schema_version и сверяет с версией модуля
// (docs/plan/02-database.md §5.2): отсутствие таблицы — database_not_initialized
// (не инициализирована, чужая или повреждённая база), несовпадение версии —
// schema_version_mismatch (база старее — выполнить migrate, новее —
// обновить модуль), версия ниже SchemaBaseline — schema_version_unsupported
// (пересоздание импортом; план 09); продолжение работы запрещено.
func (d *DB) CheckSchema(ctx context.Context) error {
	var version string
	err := d.queryRow(ctx, `SELECT value FROM schema_meta WHERE key = @key`,
		map[string]any{"key": metaSchemaVersion}).Scan(&version)
	if err != nil {
		if isNoTableError(err) {
			return domain.DatabaseNotInitialized()
		}
		if errors.Is(err, sql.ErrNoRows) {
			return domain.DatabaseNotInitialized()
		}
		return err
	}
	v, convErr := strconv.Atoi(strings.TrimSpace(version))
	if convErr != nil {
		return domain.DatabaseNotInitialized()
	}
	if v == SchemaVersion {
		return nil
	}
	if err := ClassifySchemaVersion(v); err != nil {
		return err
	}
	// Прежняя версия в поддерживаемом диапазоне: подъём — явный migrate,
	// работа без него запрещена (совет — в тексте mismatch).
	return domain.SchemaVersionMismatch(v, SchemaVersion)
}

// isNoTableError распознаёт отсутствие таблицы в обоих диалектах:
// postgres — только по SQLState 42P01 (undefined_table) — тексты других
// ошибок «… does not exist» (например 42703 undefined_column) таблицей
// не являются; sqlite-драйвер SQLState не даёт — по тексту ошибки.
func isNoTableError(err error) bool {
	if err == nil {
		return false
	}
	var pg interface{ SQLState() string }
	if errors.As(err, &pg) {
		return pg.SQLState() == "42P01"
	}
	return strings.Contains(err.Error(), "no such table")
}

// isAlreadyExistsError распознаёт «объект уже существует» — ретрай гонки
// параллельного EnsureCreated: postgres — SQLState 42P07 (duplicate_table,
// в том числе индекс) и 42710 (duplicate_object), sqlite — по тексту.
func isAlreadyExistsError(err error) bool {
	if err == nil {
		return false
	}
	var pg interface{ SQLState() string }
	if errors.As(err, &pg) {
		return pg.SQLState() == "42P07" || pg.SQLState() == "42710"
	}
	return strings.Contains(err.Error(), "already exists")
}

// Revisions возвращает текущие счётчики catalog_revision и data_revision
// (для ETag REST — docs/plan/02-database.md §5.5).
func (d *DB) Revisions(ctx context.Context) (catalog, data int64, err error) {
	return readRevisions(ctx, d.reads)
}

// Revisions в текущей транзакции — согласованные агрегаты (один снимок
// чтения с прочими чтениями вызывающего, например /stats).
func (t *Tx) Revisions(ctx context.Context) (catalog, data int64, err error) {
	return readRevisions(ctx, t.tx)
}

func readRevisions(ctx context.Context, q queryer) (catalog, data int64, err error) {
	rows, err := queryContext(ctx, q,
		`SELECT key, value FROM schema_meta WHERE key IN (@a, @b)`,
		map[string]any{"a": metaCatalogRevision, "b": metaDataRevision})
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return 0, 0, err
		}
		v, cerr := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if cerr != nil {
			return 0, 0, cerr
		}
		switch key {
		case metaCatalogRevision:
			catalog = v
		case metaDataRevision:
			data = v
		}
	}
	return catalog, data, rows.Err()
}

// CatalogRevision возвращает catalog_revision — проверка кэша каталога на
// каждом обращении к сервисам (единственный SELECT schema_meta).
func (d *DB) CatalogRevision(ctx context.Context) (int64, error) {
	return catalogRevision(ctx, d.reads, "")
}

// CatalogRevision в текущей транзакции — перепроверка свежести снимка,
// по которому валидировалась запись (валидированное = записанному).
func (t *Tx) CatalogRevision(ctx context.Context) (int64, error) {
	// Пока писатель применяет проверенные значения, импорт каталога
	// не может зарезервировать следующую ревизию и пропустить эти значения.
	suffix := ""
	if !t.readOnly {
		suffix = t.dialect.ForShare()
	}
	return catalogRevision(ctx, t.tx, suffix)
}

// catalogRevision читает catalog_revision одним SELECT schema_meta —
// из пула чтения или внутри транзакции чтения снимка каталога
// (ревизия и определения — одно согласованное чтение).
func catalogRevision(ctx context.Context, q queryer, suffix string) (int64, error) {
	var value string
	err := queryRowContext(ctx, q,
		`SELECT value FROM schema_meta WHERE key = @key`+suffix,
		map[string]any{"key": metaCatalogRevision}).Scan(&value)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(value), 10, 64)
}

// bumpRevision инкрементирует счётчик ревизий атомарно внутри транзакции
// записи (docs/plan/02-database.md §5.5); CAST переносим между диалектами
// (value — TEXT). Отсутствие строки schema_meta — повреждение базы:
// молчаливый ноль инкремента заморозил бы ETag и кэш без диагностики.
func (t *Tx) bumpRevision(ctx context.Context, key string) error {
	res, err := t.exec(ctx,
		`UPDATE schema_meta SET value = CAST(CAST(value AS INTEGER) + 1 AS TEXT) WHERE key = @key`,
		map[string]any{"key": key})
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.NewErrorf(domain.CodeInternal, domain.MsgStorageRevisionRowMissing, key)
	}
	return nil
}

// TryBumpCatalogRevision резервирует следующую ревизию до записи каталога.
// Если другой импорт уже изменил исходную ревизию, возвращает false.
// Обновление удерживает блокировку до завершения транзакции.
func (tx *Tx) TryBumpCatalogRevision(ctx context.Context, expected int64) (bool, error) {
	res, err := tx.exec(ctx,
		`UPDATE schema_meta SET value = @next WHERE key = @key AND value = @expected`,
		map[string]any{"key": metaCatalogRevision, "expected": strconv.FormatInt(expected, 10),
			"next": strconv.FormatInt(expected+1, 10)})
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// BumpCatalogRevision инкрементирует catalog_revision (транзакция меняет
// каталог).
func (t *Tx) BumpCatalogRevision(ctx context.Context) error {
	return t.bumpRevision(ctx, metaCatalogRevision)
}

// BumpDataRevision инкрементирует data_revision (транзакция меняет
// устройства).
func (t *Tx) BumpDataRevision(ctx context.Context) error {
	return t.bumpRevision(ctx, metaDataRevision)
}
