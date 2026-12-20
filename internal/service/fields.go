package service

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

// Явные поля записи (секция fields формата наполнения;
// docs/plan/03-data-model.md §2.5). Валидация — после разбора обозначения
// (известен класс и система записи): допустимы только классификационные
// поля, применимые к классу и не устанавливаемые парсером системы самосто-
// ятельно; для записей other (разбора нет) — дополнительно грамматические
// поля series/dev_number/letters (бывшие продукты системы series, D10).
// Значения — коды словарей (материалы/подклассы/подстройки — domain;
// категории — каталожный словарь снимка). Возвращает нормализованный
// набор (отсортирован по имени поля — каноническое сравнение состояний
// и round-trip экспорт).

// carryFields сохраняет явные поля, которые действуют при новом разборе.
// Продукты прежней грамматики не становятся явными полями.
func carryFields(fields []domain.Field, old domain.System, p domain.ParsedDesignation, snap *catalog.Snapshot) ([]domain.Field, error) {
	kept := slices.DeleteFunc(slices.Clone(fields), func(f domain.Field) bool {
		return domain.ParserFieldKnown(old, p.Kind, f.Name) ||
			domain.ParserFieldKnown(p.System, p.Kind, f.Name) ||
			(p.System != domain.SystemOther && domain.OtherFieldKnown(f.Name))
	})
	return validateExplicitFields(p, kept, snap)
}

// validateExplicitFields проверяет и нормализует набор явных полей.
func validateExplicitFields(p domain.ParsedDesignation, fields []domain.Field,
	snap *catalog.Snapshot) ([]domain.Field, error) {
	seen := make(map[string]bool, len(fields))
	out := make([]domain.Field, 0, len(fields))
	for _, f := range fields {
		// base (тип записи) производно всегда — разбором обозначения
		// (строгие системы) либо по явным series/dev_number (other):
		// явное задание невозможно ни в одной системе.
		if f.Name == domain.FieldBase {
			return nil, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcFieldBaseDerived)
		}
		otherField := p.System == domain.SystemOther && domain.OtherFieldKnown(f.Name)
		if !classificationField(f.Name) && !otherField {
			// Известное грамматическое поле, устанавливаемое парсером
			// системы записи, точнее диагностируется как продукт разбора.
			if domain.KnownDesignationField(f.Name) && domain.ParserFieldKnown(p.System, p.Kind, f.Name) {
				return nil, domain.NewErrorf(domain.CodeValidationFailed,
					domain.MsgSvcFieldParserOwned, f.Name, string(p.System))
			}
			return nil, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcFieldUnknown, f.Name)
		}
		if seen[f.Name] {
			return nil, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcFieldDuplicate, f.Name)
		}
		seen[f.Name] = true
		if !otherField && !domain.ClassificationFieldAppliesTo(f.Name, p.Kind) {
			return nil, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcFieldNotApplicable, f.Name, string(p.Kind))
		}
		if domain.ParserFieldKnown(p.System, p.Kind, f.Name) {
			return nil, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcFieldParserOwned, f.Name, string(p.System))
		}
		if otherField {
			norm, err := normalizeOtherField(f)
			if err != nil {
				return nil, err
			}
			out = append(out, norm)
			continue
		}
		if f.IsNum && f.Name != "assembly" {
			return nil, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcFieldTextExpected, f.Name)
		}
		switch f.Name {
		case "material":
			if _, ok := domain.MaterialByCode(f.Text); !ok {
				return nil, domain.NewErrorf(domain.CodeValidationFailed,
					domain.MsgUnknownMaterial, f.Text)
			}
		case "subclass":
			if _, ok := domain.SubclassByCode(f.Text); !ok {
				return nil, domain.NewErrorf(domain.CodeValidationFailed,
					domain.MsgUnknownSubclass, f.Text,
					strings.Join(domain.SubclassCodes(), ", "))
			}
		case "adjustment":
			if _, ok := domain.AdjustmentByCode(f.Text); !ok {
				return nil, domain.NewErrorf(domain.CodeValidationFailed,
					domain.MsgUnknownAdjust, f.Text,
					strings.Join(domain.AdjustmentCodes(), ", "))
			}
		case "category":
			if _, ok := snap.Category(f.Text); !ok {
				return nil, domain.NewErrorf(domain.CodeValidationFailed,
					domain.MsgUnknownCategory, f.Text,
					strings.Join(snap.CategoryCodes(), ", "))
			}
		case "assembly":
			if !f.IsNum || (f.Num != 0 && f.Num != 1) {
				return nil, domain.NewErrorf(domain.CodeValidationFailed,
					domain.MsgSvcFieldAssemblyRange)
			}
		}
		out = append(out, f)
	}
	slices.SortStableFunc(out, func(a, b domain.Field) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// normalizeOtherField проверяет и канонизирует грамматическое поле
// записи other: series/letters — непустой текст в верхнем регистре
// (каноническая форма, как у продуктов разбора), dev_number —
// положительное целое.
func normalizeOtherField(f domain.Field) (domain.Field, error) {
	switch f.Name {
	case "series", "letters":
		s := strings.ToUpper(strings.TrimSpace(f.Text))
		if f.IsNum || s == "" {
			return domain.Field{}, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcFieldTextExpected, f.Name)
		}
		return domain.TextField(f.Name, s), nil
	case "dev_number":
		if !f.IsNum || f.Num <= 0 || math.IsInf(f.Num, 0) || f.Num != math.Trunc(f.Num) {
			return domain.Field{}, domain.NewErrorf(domain.CodeValidationFailed,
				domain.MsgSvcFieldDevNumber)
		}
		return domain.NumField(f.Name, f.Num), nil
	}
	return f, nil
}

// classificationField сообщает, входит ли имя в реестр классификационных
// полей (domain.ClassificationFieldCodes).
func classificationField(name string) bool {
	return slices.Contains(domain.ClassificationFieldCodes, name)
}

// explicitFieldsOf вычисляет явные классификационные поля из хранимых:
// поля записи минус продукты разбора обозначения (импортёр запрещает
// совпадения, разность всегда определена) минус производное поле base
// (продукт парсеров строгих систем; для other вычисляется сервисом по
// явным series/dev_number — план 03 §2.6); порядок — хранимый, поле
// ORDER BY field.
func explicitFieldsOf(stored, parsed []domain.Field) []domain.Field {
	var out []domain.Field
	for _, f := range stored {
		if f.Name == domain.FieldBase {
			continue
		}
		if slices.ContainsFunc(parsed, func(pf domain.Field) bool { return pf.Name == f.Name }) {
			continue
		}
		out = append(out, f)
	}
	return out
}
