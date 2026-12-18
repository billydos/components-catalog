package service

import (
	"context"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/storage"
)

// ReadView связывает каталог, ревизию данных и составное чтение в одной
// транзакции. После чтения вызывающий освобождает соединение через Close.
type ReadView struct {
	Snapshot     *catalog.Snapshot
	DataRevision int64
	tx           *storage.Tx
}

// ReadView открывает согласованный снимок для представления с ETag.
func (app *App) ReadView(ctx context.Context) (*ReadView, error) {
	// Сначала кэш: при единственном соединении обращение к нему внутри
	// открытой транзакции ожидало бы освобождения этого же соединения.
	snap, err := app.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := app.db.BeginReadOnly(ctx)
	if err != nil {
		return nil, err
	}
	catRev, dataRev, err := tx.Revisions(ctx)
	if err == nil && catRev != snap.Revision {
		// Импорт завершился между проверкой кэша и началом чтения.
		snap, err = tx.LoadSnapshot(ctx)
	}
	if err != nil {
		tx.Rollback() //nolint:errcheck — возвращаем ошибку чтения
		return nil, err
	}
	return &ReadView{Snapshot: snap, DataRevision: dataRev, tx: tx}, nil
}

// Close освобождает соединение пула чтения.
func (rv *ReadView) Close() {
	rv.tx.Rollback() //nolint:errcheck — транзакция чтения
}
