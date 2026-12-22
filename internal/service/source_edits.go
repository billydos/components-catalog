package service

import (
	"context"
	"slices"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/storage"
)

// HasEdits сообщает, нужно ли дополнить определение данными текущей строки.
func (src SourceInput) HasEdits() bool {
	return src.Partial || src.AuthorsAdd != nil || src.AuthorsRemove != nil ||
		src.EditorsAdd != nil || src.EditorsRemove != nil ||
		src.URLsAdd != nil || src.URLsRemove != nil
}

// Preview проверяет определения по текущему содержимому реестра без записи.
func (svc *SourceService) Preview(ctx context.Context, defs []SourceInput, snap *catalog.Snapshot) error {
	if _, err := sourceCodes(defs); err != nil {
		return err
	}
	if !slices.ContainsFunc(defs, SourceInput.HasEdits) {
		return validateSourceFields(defs, snap)
	}
	tx, err := svc.app.db.BeginReadOnly(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck — откат транзакции чтения
	_, err = resolveSourceEdits(ctx, tx, defs, snap)
	return err
}

func resolveSourceEdits(ctx context.Context, tx *storage.Tx, defs []SourceInput, snap *catalog.Snapshot) ([]SourceInput, error) {
	out := slices.Clone(defs)
	for i, d := range defs {
		if !d.HasEdits() {
			continue
		}
		row, err := tx.LoadSourceByCode(ctx, d.Code)
		if err != nil {
			return nil, err
		}
		if row == nil {
			return nil, domain.NewErrorf(domain.CodeUnknownSource, domain.MsgEditMissing, "sources."+d.Code)
		}
		old := sourceInputOf(*row)
		if d.Title != "" {
			old.Title = d.Title
		}
		if d.Type != "" {
			old.Type = d.Type
		}
		if d.Edition != "" {
			old.Edition = d.Edition
		}
		if d.Publisher != "" {
			old.Publisher = d.Publisher
		}
		if d.ISBN != "" {
			old.ISBN = d.ISBN
		}
		if d.Year != nil {
			old.Year = d.Year
		}
		for _, list := range []struct {
			name              string
			dst               *[]string
			full, add, remove []string
		}{
			{"authors", &old.Authors, d.Authors, d.AuthorsAdd, d.AuthorsRemove},
			{"editors", &old.Editors, d.Editors, d.EditorsAdd, d.EditorsRemove},
			{"urls", &old.URLs, d.URLs, d.URLsAdd, d.URLsRemove},
		} {
			if list.full != nil {
				if list.add != nil || list.remove != nil {
					return nil, domain.InvalidEdit(d.Code + "." + list.name)
				}
				*list.dst = list.full
				continue
			}
			next, err := domain.EditStrings(d.Code+"."+list.name, *list.dst, list.add, list.remove)
			if err != nil {
				return nil, err
			}
			*list.dst = next
		}
		out[i] = old
	}
	return out, validateSourceFields(out, snap)
}
