package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"

	_ "modernc.org/sqlite" // драйвер регистрируется как "sqlite" (pure Go, без cgo)
)

// sqliteDialect — диалект SQLite (modernc.org/sqlite): файл или память;
// пул чтения + одно выделенное соединение записи; на каждом соединении
// PRAGMA foreign_keys = ON и busy_timeout, для файла — WAL — одновременная
// работа читателей и одного писателя (docs/plan/02-database.md §4).
type sqliteDialect struct{}

func (sqliteDialect) Name() string { return "sqlite" }

// RewriteDDL подставляет авто-PK: AUTOINCREMENT — осознанный запрет
// переиспользования id после удаления: id — стабильная внешняя ссылка
// (FK, REST). Не «оптимизировать».
func (sqliteDialect) RewriteDDL(stmt string) string {
	return strings.ReplaceAll(stmt, autoIncToken, "PRIMARY KEY AUTOINCREMENT")
}

// InsertReturningID — одним оператором INSERT … RETURNING id (sqlite ≥ 3.35;
// modernc.org/sqlite новее): без второго round-trip last_insert_rowid().
func (d sqliteDialect) InsertReturningID(ctx context.Context, tx *sql.Tx, query string, args []any) (int64, error) {
	var id int64
	if err := tx.QueryRowContext(ctx, query+" RETURNING id", args...).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

// InsertIfAbsentReturningID — INSERT … ON CONFLICT DO NOTHING RETURNING id:
// подавленный конфликт не возвращает строк (ErrNoRows → inserted=false),
// перечитывание id по ключу — на вызывающем коде.
func (d sqliteDialect) InsertIfAbsentReturningID(ctx context.Context, tx *sql.Tx, query string, args []any) (int64, bool, error) {
	var id int64
	err := tx.QueryRowContext(ctx, withOnConflict(query)+" RETURNING id", args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

// isMemoryDSN сообщает, адресует ли DSN базу в памяти.
func isMemoryDSN(dsn string) bool {
	if dsn == ":memory:" {
		return true
	}
	if strings.HasPrefix(dsn, "file:") {
		if u, err := url.Parse(dsn); err == nil {
			return u.Opaque == ":memory:" || strings.Contains(u.Path, ":memory:") ||
				u.Query().Get("mode") == "memory"
		}
	}
	return false
}

// sqlitePragmas дописывает к DSN параметры соединения: внешние ключи и
// busy_timeout — на каждом соединении; journal_mode=WAL — только для файла
// (у базы в памяти журнала нет).
func sqlitePragmas(dsn string, busyTimeoutMs int, wal bool) string {
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeoutMs))
	if wal {
		q.Add("_pragma", "journal_mode(WAL)")
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	return dsn + sep + q.Encode()
}

func (sqliteDialect) Open(ctx context.Context, cfg Config) (*pools, error) {
	busy := defaultBusyTimeoutMs
	if cfg.Pool.BusyTimeout > 0 {
		busy = int(cfg.Pool.BusyTimeout)
	}
	memory := isMemoryDSN(cfg.DSN)
	if memory {
		// База в памяти живёт, пока открыто хотя бы одно соединение:
		// чтение и запись делят один пул с единственным соединением —
		// вся база видна обеим ролям, дисциплина «DML только в транзакциях»
		// не меняется.
		dsn := sqlitePragmas(cfg.DSN, busy, false)
		db, err := sql.Open("sqlite", dsn)
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
		if err := db.PingContext(ctx); err != nil {
			db.Close()
			return nil, err
		}
		return &pools{reads: db, writes: db, same: true}, nil
	}
	// Файл: пул чтения (несколько соединений) + одно выделенное соединение
	// записи; WAL позволяет читателям не блокироваться писателем.
	// Писатель занимает файл до первого SELECT. Иначе после коммита
	// другого экземпляра переход от чтения к записи даёт SQLITE_BUSY_SNAPSHOT.
	writeDB, err := sql.Open("sqlite", sqlitePragmas(cfg.DSN, busy, true)+"&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)
	if err := writeDB.PingContext(ctx); err != nil {
		writeDB.Close()
		return nil, err
	}
	readDB, err := sql.Open("sqlite", sqlitePragmas(cfg.DSN, busy, true))
	if err != nil {
		writeDB.Close()
		return nil, err
	}
	if cfg.Pool.MaxOpen > 0 {
		readDB.SetMaxOpenConns(cfg.Pool.MaxOpen)
	}
	if cfg.Pool.MaxIdle > 0 {
		readDB.SetMaxIdleConns(cfg.Pool.MaxIdle)
	}
	if cfg.Pool.ConnMaxLifetime > 0 {
		readDB.SetConnMaxLifetime(durationOf(cfg.Pool.ConnMaxLifetime))
	}
	if err := readDB.PingContext(ctx); err != nil {
		writeDB.Close()
		readDB.Close()
		return nil, err
	}
	return &pools{reads: readDB, writes: writeDB}, nil
}

// MaintainStats — приближённая статистика ANALYZE с analysis_limit
// (миллисекунды на 10⁵ строк): sqlite без sqlite_stat1 оценивает индексы
// значений выгоднее составных индексов корреляции и строит MULTI-INDEX OR
// с кандидатами по всей таблице на каждую пару запись×исполнение
// вариантного фильтра (измерения — qa/reports/). Пул записи — одно
// выделенное соединение: PRAGMA и ANALYZE выполняются на нём; analysis_limit
// остаётся установленным для соединения (неявных ANALYZE в модуле нет).
func (sqliteDialect) MaintainStats(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `PRAGMA analysis_limit=400`); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `ANALYZE`)
	return err
}

func (sqliteDialect) ForShare() string { return "" }

// LockDesignations не требует дополнительных блокировок. В памяти
// соединение одно, а в файле писателей сериализует BEGIN IMMEDIATE.
func (sqliteDialect) LockDesignations(ctx context.Context, tx *sql.Tx, kind string, designations []string) error {
	return nil
}

// PreMigrate отключает внешние ключи на выделенном соединении записи
// (план 09 §4): PRAGMA foreign_keys — no-op внутри транзакции, поэтому
// хук выполняется вне транзакций; шагам миграции, пересоздающим таблицы,
// нужен DROP родителя при включённых FK-ссылках детей.
func (sqliteDialect) PreMigrate(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `PRAGMA foreign_keys = OFF`)
	return err
}

// RestoreMigrate возвращает внешние ключи — в том числе на отказе цепочки
// шагов: пул записи не остаётся без FK-проверок и каскадов до конца
// жизни DB.
func (sqliteDialect) RestoreMigrate(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `PRAGMA foreign_keys = ON`)
	return err
}

// PostMigrate — восстановление режима соединения и обслуживание статистики
// планировщика (анализ после возможных пересозданий таблиц).
func (d sqliteDialect) PostMigrate(ctx context.Context, db *sql.DB) error {
	if err := d.RestoreMigrate(ctx, db); err != nil {
		return err
	}
	return d.MaintainStats(ctx, db)
}
