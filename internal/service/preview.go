package service

import (
	"context"

	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/storage"
)

type previewKey struct {
	kind domain.Kind
	name string
}

type previewRecord struct {
	system domain.System
	state  *deviceState
}

type devicePreview struct {
	records      map[previewKey]previewRecord
	synonyms     map[previewKey]string
	sourceDelta  map[string]int
	sourceCounts map[string]int
	pruned       map[string]bool
}

// NewImportPreview создаёт состояние одного контрольного прогона.
// Следующая операция над той же записью видит результат предыдущей.
func NewImportPreview(sources map[string]bool) PendingDesignations {
	sim := &devicePreview{records: make(map[previewKey]previewRecord), synonyms: make(map[previewKey]string),
		sourceDelta: make(map[string]int), sourceCounts: make(map[string]int), pruned: make(map[string]bool),
	}
	exists := func(kind domain.Kind, name string) bool {
		_, ok := sim.records[previewKey{kind, name}]
		return ok
	}
	return PendingDesignations{
		preview: sim, Records: exists, Created: exists,
		Sources: func(code string) bool { return sources[code] },
		Synonym: func(kind domain.Kind, name string) (string, bool) {
			owner, ok := sim.synonyms[previewKey{kind, name}]
			return owner, ok
		},
	}
}

func (pd PendingDesignations) superseded(kind domain.Kind, name string) bool {
	if pd.preview == nil {
		return false
	}
	_, ok := pd.preview.records[previewKey{kind, name}]
	return ok
}

// checkSources учитывает очистку реестра при полной замене ссылок.
// Число ссылок из базы запрашиваем только при возможном удалении.
// Изменения счётчиков вступают в силу после проверки всей записи.
func (sim *devicePreview) checkSources(ctx context.Context, tx *storage.Tx, old []stateSource) error {
	for _, ref := range old {
		if _, ok := sim.sourceCounts[ref.Code]; ok {
			continue
		}
		n, err := tx.SourceRefCount(ctx, ref.Code)
		if err != nil {
			return err
		}
		sim.sourceCounts[ref.Code] = n
	}
	return nil
}

func (sim *devicePreview) save(p domain.ParsedDesignation, cur, merged *deviceState, prune bool) {
	for _, ref := range merged.sources {
		sim.sourceDelta[ref.Code]++
	}
	for _, ref := range cur.sources {
		sim.sourceDelta[ref.Code]--
		if prune && sim.sourceCounts[ref.Code]+sim.sourceDelta[ref.Code] == 0 {
			sim.pruned[ref.Code] = true
		}
	}
	key := previewKey{p.Kind, p.Designation}
	for _, s := range cur.synonyms {
		delete(sim.synonyms, previewKey{key.kind, s.Designation})
	}
	sim.records[key] = previewRecord{p.System, merged}
	for _, s := range merged.synonyms {
		sim.synonyms[previewKey{p.Kind, s.Designation}] = p.Designation
	}
}
