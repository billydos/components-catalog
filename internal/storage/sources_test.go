package storage

import (
	"testing"

	"github.com/billydos/components-catalog/internal/domain"
)

// TestSourceOrphanLock проверяет, что удаление последней ссылки вместе
// с карточкой ждёт завершения изменения библиографии того же источника.
func TestSourceOrphanLock(t *testing.T) {
	db := openSnapshotDB(t, "postgres")
	ctx := t.Context()
	setup, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer setup.Rollback() //nolint:errcheck — откат при ошибке подготовки
	for _, stmt := range []string{
		"INSERT INTO designation_systems(code) VALUES ('gost')",
		"INSERT INTO source_types(code) VALUES ('book')",
	} {
		if _, err := setup.exec(ctx, stmt, nil); err != nil {
			t.Fatal(err)
		}
	}
	devID, _, err := setup.InsertDevice(ctx, domain.KindResistor, domain.SystemGost, "С2-33Н")
	if err != nil {
		t.Fatal(err)
	}
	srcID, _, err := setup.InsertSource(ctx, SourceRow{Code: "book", Title: "Book", Type: "book"})
	if err != nil {
		t.Fatal(err)
	}
	if err := setup.ReplaceDeviceSources(ctx, devID, []DeviceSourceRef{{SourceID: srcID}}, true); err != nil {
		t.Fatal(err)
	}
	if err := setup.Commit(); err != nil {
		t.Fatal(err)
	}

	writer, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback() //nolint:errcheck — откат тестовой транзакции
	if err := writer.LockSources(ctx, []string{"book"}); err != nil {
		t.Fatal(err)
	}
	if n, err := writer.SourceRefCount(ctx, "book"); err != nil || n != 1 {
		t.Fatalf("число ссылок %d (%v)", n, err)
	}
	other, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Rollback() //nolint:errcheck — откат тестовой транзакции
	if _, err := other.exec(ctx, "SET LOCAL lock_timeout = '100ms'", nil); err != nil {
		t.Fatal(err)
	}
	_, err = other.DeleteDeviceByKey(ctx, domain.KindResistor, "С2-33Н")
	if pg, ok := err.(interface{ SQLState() string }); !ok || pg.SQLState() != "55P03" {
		t.Fatalf("ожидалась блокировка очистки источника, получено %v", err)
	}
}
