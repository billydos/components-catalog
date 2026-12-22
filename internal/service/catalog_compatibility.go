package service

import (
	"context"
	"slices"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/storage"
)

// PreviewCatalog проверяет секцию каталога по согласованному снимку базы.
// Возвращает снимок для чтения записей файла, при нарушениях оставляет
// действующий каталог. Предупреждения выдаёт отдельно, без вызова
// обработчика для зафиксированных изменений.
func (app *App) PreviewCatalog(ctx context.Context, in catalog.Input, opts CatalogImportOptions) (
	snap *catalog.Snapshot, problems, warnings []catalog.Problem, err error) {
	view, err := app.ReadView(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	defer view.Close()
	cur := view.Snapshot
	out, _, problems := prepareCatalog(cur, in, catalogImportFill)
	if len(problems) == 0 {
		problems, warnings, err = checkStoredValues(ctx, view.tx, cur, out, opts)
		if err != nil {
			return nil, nil, nil, err
		}
	}
	if len(problems) > 0 {
		return cur, problems, nil, nil
	}
	return out, nil, warnings, nil
}

func (opts CatalogImportOptions) notify(warnings []catalog.Problem) {
	if opts.OnWarning != nil {
		for _, w := range warnings {
			opts.OnWarning(w)
		}
	}
}

func checkStoredValues(ctx context.Context, tx *storage.Tx, cur, out *catalog.Snapshot,
	opts CatalogImportOptions) (issues, warnings []catalog.Problem, err error) {
	parameters, attributes, kinds, conditions := catalog.ValidationChanges(cur, out)
	ids, err := tx.CatalogDeviceIDs(ctx, parameters, attributes, kinds, conditions)
	if err != nil {
		return nil, nil, err
	}
	check := catalog.NewCompatibility(cur, out)
	merger := &stateMerger{snap: out}
	for batch := range slices.Chunk(ids, 200) {
		if err := merger.checkBatch(ctx, tx, batch, check); err != nil {
			return nil, nil, err
		}
	}
	for _, p := range check.Problems() {
		if opts.Force && (p.Code == domain.CodeFixedValueChanged || p.Code == domain.CodeUnitChanged) {
			warnings = append(warnings, p)
		} else {
			issues = append(issues, p)
		}
	}
	return issues, warnings, nil
}

// checkBatch читает все значения затронутых записей, поскольку именованные
// правила могут связывать разные параметры и исполнения.
func (sm *stateMerger) checkBatch(ctx context.Context, tx *storage.Tx, ids []int64, check *catalog.Compatibility) error {
	devices, err := tx.FindDevicesByIDs(ctx, ids)
	if err != nil {
		return err
	}
	attrs, err := tx.LoadAttributesByIDs(ctx, ids)
	if err != nil {
		return err
	}
	values, err := tx.LoadValuesByIDs(ctx, ids)
	if err != nil {
		return err
	}
	variants, err := tx.LoadVariantsByIDs(ctx, ids)
	if err != nil {
		return err
	}
	var variantIDs []int64
	for _, rows := range variants {
		variantIDs = append(variantIDs, variantIDsOf(rows)...)
	}
	variantAttrs, err := tx.LoadVariantAttributesByIDs(ctx, variantIDs)
	if err != nil {
		return err
	}
	for _, row := range devices {
		st := sm.valueState(attrs[row.ID], values[row.ID], variants[row.ID], variantAttrs)
		dev := sm.toCatalogDevice(domain.ParsedDesignation{
			Kind: row.Kind, System: row.System, Designation: row.Designation,
		}, st)
		check.Check(&dev)
	}
	return nil
}
