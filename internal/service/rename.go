package service

import (
	"context"
	"strconv"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/storage"
)

// RenameSource задаёт ожидаемое состояние записи по карточке.
// ID и Version положительны. Класс задаёт DeviceInput.Kind.
type RenameSource struct {
	ID          int64
	Designation string
	Version     int64
}

// Rename меняет обозначение в пределах класса и применяет секции как Upsert.
// Карточка собирается в транзакции записи. Любая ошибка отменяет все правки.
// Повтор со старой версией возвращает record_conflict.
func (svc *DeviceService) Rename(ctx context.Context, src RenameSource, in DeviceInput) (*Card, error) {
	card, _, err := svc.RenameWithSnapshot(ctx, src, in)
	return card, err
}

// RenameWithSnapshot возвращает вместе с карточкой копию снимка каталога,
// по которому собрана карточка в транзакции переименования.
func (svc *DeviceService) RenameWithSnapshot(ctx context.Context, src RenameSource, in DeviceInput) (*Card, *catalog.Snapshot, error) {
	if src.ID <= 0 || src.Version <= 0 {
		return nil, nil, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcRenameVersion)
	}
	if !in.Kind.IsValid() {
		return nil, nil, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgKindUnknown, string(in.Kind))
	}
	old, err := domain.Canonicalize(src.Designation)
	if err != nil {
		return nil, nil, err
	}
	if err := validateInputShape(&in); err != nil {
		return nil, nil, err
	}
	snap, err := svc.app.Snapshot(ctx)
	if err != nil {
		return nil, nil, err
	}
	tx, err := svc.app.db.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback() //nolint:errcheck — откат нефиксированной транзакции

	p, err := domain.ParseDesignationForSystem(in.Name, in.System, in.Kind)
	if err != nil {
		return nil, nil, err
	}
	claims, err := designationClaims(p.Designation, &in)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.LockDesignations(ctx, string(in.Kind), append(claims, old)); err != nil {
		return nil, nil, err
	}
	rows, err := tx.FindDevicesByIDs(ctx, []int64{src.ID})
	if err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		return nil, nil, domain.NewErrorf(domain.CodeNotFound, domain.MsgApiIdNotFound, strconv.FormatInt(src.ID, 10))
	}
	dev := rows[0]
	if dev.Kind != in.Kind || dev.Designation != old || dev.Version != src.Version {
		return nil, nil, domain.NewErrorf(domain.CodeRecordConflict, domain.MsgSvcRecordConflict)
	}
	if p.Designation == old {
		return nil, nil, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcRenameUnchanged)
	}
	if err := checkRenameTarget(ctx, tx, p, src.ID, in.Synonyms); err != nil {
		return nil, nil, err
	}
	rev, err := tx.CatalogRevision(ctx)
	if err != nil {
		return nil, nil, err
	}
	if rev != snap.Revision {
		snap, err = tx.LoadSnapshot(ctx)
		if err != nil {
			return nil, nil, err
		}
	}
	explicit, err := validateSections(in, p, snap)
	if err != nil {
		return nil, nil, err
	}

	// Новый ключ уже виден проверкам аналогов и синонимов. Старое
	// обозначение можно явно оставить синонимом, но не аналогом себя.
	changed, err := tx.RenameDevice(ctx, dev, p.Designation, p.System)
	if err != nil {
		return nil, nil, err
	}
	if !changed {
		return nil, nil, domain.NewErrorf(domain.CodeRecordConflict, domain.MsgSvcRecordConflict)
	}
	merger := &stateMerger{snap: snap}
	_, _, merged, analogs, refs, err := svc.readMerged(ctx, tx, merger, p, &in, explicit, PendingDesignations{})
	if err != nil {
		return nil, nil, err
	}
	if in.Fields == nil {
		merged.fields, err = carryFields(merged.fields, dev.System, p, snap)
		if err != nil {
			return nil, nil, err
		}
	}
	if err := merger.validateDevice(p, merged); err != nil {
		return nil, nil, err
	}
	if err := tx.ClearDesignationFields(ctx, dev.ID); err != nil {
		return nil, nil, err
	}
	if err := writeSections(ctx, tx, dev.ID, p, in, merged, analogs, refs, snap); err != nil {
		return nil, nil, err
	}
	if err := tx.RecordChange(ctx, storage.ChangeEvent{
		Op: string(ChangeOpUpdated), Kind: dev.Kind, DeviceID: dev.ID,
		Designation: p.Designation, PreviousDesignation: old,
	}); err != nil {
		return nil, nil, err
	}
	cards, err := buildCardsTx(ctx, tx, snap, []int64{dev.ID})
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return cards[0], snap.Clone(), nil
}

// checkRenameTarget допускает перенос на собственный синоним только
// с явной заменой секции. Проверка нового списка отвергнет ссылку на себя.
func checkRenameTarget(ctx context.Context, tx *storage.Tx, p domain.ParsedDesignation, id int64, synonyms *[]SynonymInput) error {
	target, err := tx.FindDevice(ctx, p.Kind, p.Designation)
	if err != nil {
		return err
	}
	if target != nil {
		return domain.NewErrorf(domain.CodeAlreadyExists, domain.MsgSvcRecordAlreadyExists, p.Designation)
	}
	owner, err := tx.FindSynonymOwner(ctx, p.Kind, p.Designation)
	if err != nil {
		return err
	}
	if owner != nil && (owner.DeviceID != id || synonyms == nil) {
		return domain.NewErrorf(domain.CodeAlreadyExists, domain.MsgSvcSynonymOwnerConflict, p.Designation, owner.Designation)
	}
	return nil
}
