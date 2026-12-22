package service

import (
	"context"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/storage"
)

type cycleRecord struct {
	p       domain.ParsedDesignation
	in      DeviceInput
	merged  *deviceState
	analogs []resolvedAnalog
	refs    []storage.DeviceSourceRef
}

// CreateAnalogCycle применяет новые записи одного класса с взаимными
// ссылками вместе. При отказе возвращает индекс проблемной записи.
// Импортёр повторит остальные записи без отклонённой цели.
func (app *App) CreateAnalogCycle(ctx context.Context, inputs []DeviceInput, snap *catalog.Snapshot, preview *PendingDesignations) (int, error) {
	if len(inputs) == 0 {
		return 0, nil
	}
	kind := inputs[0].Kind
	batch := make([]cycleRecord, len(inputs))
	names := make(map[string]bool, len(inputs))
	var claims, codes []string
	for i, in := range inputs {
		if err := validateInputShape(&in); err != nil {
			return i, err
		}
		p, err := app.designations.ParseForSystem(ctx, in.Name, in.System, in.Kind)
		if err != nil {
			return i, err
		}
		if p.Kind != kind || names[p.Designation] {
			return i, domain.NewErrorf(domain.CodeRecordConflict, domain.MsgSvcRecordConflict)
		}
		names[p.Designation] = true
		keys, err := designationClaims(p.Designation, &in)
		if err != nil {
			return i, err
		}
		claims = append(claims, keys...)
		refs := in.SourcesAdd
		if in.Sources != nil {
			refs = *in.Sources
		}
		for _, r := range refs {
			codes = append(codes, r.Code)
		}
		batch[i] = cycleRecord{p: p, in: in}
	}
	begin := app.db.Begin
	var pending PendingDesignations
	if preview != nil {
		begin = app.db.BeginReadOnly
		pending = *preview
	}
	tx, err := begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck — откат при отказе и в контрольном прогоне
	if preview == nil {
		if err := tx.LockDesignations(ctx, string(kind), claims); err != nil {
			return 0, err
		}
		rev, err := tx.CatalogRevision(ctx)
		if err != nil {
			return 0, err
		}
		if rev != snap.Revision {
			snap, err = tx.LoadSnapshot(ctx)
			if err != nil {
				return 0, err
			}
		}
		if err := tx.LockSources(ctx, codes); err != nil {
			return 0, err
		}
	}
	// Во время проверки видны все обозначения группы и синонимы
	// предыдущих записей. Саму симуляцию изменяем только после успеха.
	prior := pending
	pending.Records = func(k domain.Kind, name string) bool {
		return k == kind && names[name] || prior.Records != nil && prior.Records(k, name)
	}
	pending.Created = pending.Records
	aliases := make(map[string]string)
	pending.Synonym = func(k domain.Kind, name string) (string, bool) {
		if owner, ok := aliases[name]; k == kind && ok {
			return owner, true
		}
		if prior.Synonym != nil {
			return prior.Synonym(k, name)
		}
		return "", false
	}
	sm := &stateMerger{snap: snap}
	for i := range batch {
		r := &batch[i]
		explicit, err := validateSections(r.in, r.p, snap)
		if err != nil {
			return i, err
		}
		dev, _, merged, analogs, refs, err := app.devices.readMerged(ctx, tx, sm, r.p, &r.in, explicit, pending, "")
		if err != nil {
			return i, err
		}
		if dev != nil {
			return i, domain.NewErrorf(domain.CodeRecordConflict, domain.MsgSvcRecordConflict)
		}
		if err := sm.validateDevice(r.p, merged); err != nil {
			return i, err
		}
		r.merged, r.analogs, r.refs = merged, analogs, refs
		for _, syn := range merged.synonyms {
			aliases[syn.Designation] = r.p.Designation
		}
	}
	if preview != nil {
		for _, r := range batch {
			pending.preview.save(r.p, &deviceState{}, r.merged, false)
		}
		return 0, nil
	}
	return writeAnalogCycle(ctx, tx, batch, snap)
}

// writeAnalogCycle получает все идентификаторы до записи ссылок.
// События публикуются только вместе с полными карточками.
func writeAnalogCycle(ctx context.Context, tx *storage.Tx, batch []cycleRecord, snap *catalog.Snapshot) (int, error) {
	ids := make(map[string]int64, len(batch))
	for i, r := range batch {
		id, inserted, err := tx.InsertDevice(ctx, r.p.Kind, r.p.System, r.p.Designation)
		if err != nil {
			return i, err
		}
		if !inserted {
			return i, domain.NewErrorf(domain.CodeRecordConflict, domain.MsgSvcRecordConflict)
		}
		ids[r.p.Designation] = id
	}
	for i, r := range batch {
		for j, a := range r.analogs {
			if a.id == 0 {
				r.analogs[j].id = ids[a.designation]
			}
		}
		if err := writeSections(ctx, tx, ids[r.p.Designation], r.p, r.in, r.merged, r.analogs, r.refs, snap); err != nil {
			return i, err
		}
	}
	for i, r := range batch {
		event := storage.ChangeEvent{Op: string(ChangeOpCreated), Kind: r.p.Kind, Designation: r.p.Designation, DeviceID: ids[r.p.Designation]}
		if err := tx.RecordChange(ctx, event); err != nil {
			return i, err
		}
	}
	return 0, tx.Commit()
}
