package importer

import (
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/service"
)

// splitEdits передаёт обычные секции и добавления одному читателю.
// Селекторы удаления имеют отдельную, более узкую форму.
func (r *reader) splitEdits(v value, variant bool) (plain, add, remove value) {
	plain, add, remove = object(), object(), object()
	for _, m := range v.members {
		base, plus := strings.CutSuffix(m.name, "_add")
		if !plus {
			base, _ = strings.CutSuffix(m.name, "_remove")
		}
		_, group := r.snap.GroupBySection(base)
		_, existing := r.snap.GroupBySection(m.name)
		allowed := group || base == "attributes" || (!variant && catalog.RecordKeyReserved(base) && base != "system" && base != "name")
		if !variant && m.name == "variants_update" && !existing {
			continue
		}
		if !allowed || m.name == base || existing {
			plain.members = append(plain.members, m)
		} else if m.value.kind != kindNull {
			if plus {
				add.members = append(add.members, pair(base, m.value))
			} else {
				remove.members = append(remove.members, pair(base, m.value))
			}
		}
	}
	return plain, add, remove
}

func (r *reader) recordEdits(rec *Record, v value) (value, bool) {
	plain, add, remove := r.splitEdits(v, false)
	in := &rec.Input
	// Пустая операция сохраняет систему обозначений. При null отмечаем
	// наличие операций без заявки на изменение конкретной секции.
	if len(plain.members) != len(v.members) && len(add.members)+len(remove.members) == 0 {
		if updates, _ := v.has("variants_update"); updates.kind == kindNull {
			in.SectionsAdd = []service.SectionInput{}
		}
	}
	if len(add.members) > 0 {
		copyRec := *rec
		added, ok := r.recordSections(&copyRec, add)
		if !ok {
			return value{}, false
		}
		in.AttributesAdd = added.Attributes
		in.SectionsAdd = added.Sections
		if added.Fields != nil {
			in.FieldsAdd = *added.Fields
		}
		if added.Manufacturers != nil {
			in.ManufacturersAdd = *added.Manufacturers
		}
		if added.Analogs != nil {
			in.AnalogsAdd = *added.Analogs
		}
		if added.Synonyms != nil {
			in.SynonymsAdd = *added.Synonyms
		}
		if added.Sources != nil {
			in.SourcesAdd = *added.Sources
		}
		if added.Variants != nil {
			in.VariantsAdd = *added.Variants
		}
	}
	for _, m := range remove.members {
		if m.value.kind != kindArray {
			r.recFail(rec, domain.MsgImportSectionArray, m.name+"_remove")
			return value{}, false
		}
		switch m.name {
		case "variants":
			in.VariantsRemove = make([]service.VariantSelector, 0, len(m.value.items))
			for i, item := range m.value.items {
				sel, ok := r.variantSelector(rec, i, item)
				if !ok {
					return value{}, false
				}
				in.VariantsRemove = append(in.VariantsRemove, sel)
			}
		case "attributes", "fields", "manufacturers", "analogs", "synonyms", "sources":
			list, ok := r.removeKeys(rec, m)
			if !ok {
				return value{}, false
			}
			switch m.name {
			case "attributes":
				in.AttributesRemove = list
			case "fields":
				in.FieldsRemove = list
			case "manufacturers":
				in.ManufacturersRemove = list
			case "analogs":
				in.AnalogsRemove = list
			case "synonyms":
				in.SynonymsRemove = list
			case "sources":
				in.SourcesRemove = list
			}
		default:
			if !r.removeSection(rec, m, &in.SectionsRemove) {
				return value{}, false
			}
		}
	}
	if updates, ok := v.has("variants_update"); ok && updates.kind != kindNull {
		if _, group := r.snap.GroupBySection("variants_update"); group {
			return plain, true
		}
		if updates.kind != kindArray {
			r.recFail(rec, domain.MsgImportSectionArray, "variants_update")
			return value{}, false
		}
		in.VariantsUpdate = make([]service.VariantUpdate, 0, len(updates.items))
		for i, item := range updates.items {
			up, ok := r.variantUpdate(rec, i, item)
			if !ok {
				return value{}, false
			}
			in.VariantsUpdate = append(in.VariantsUpdate, up)
		}
	}
	return plain, true
}

func (r *reader) removeKeys(rec *Record, m member) ([]string, bool) {
	keys := make([]string, 0, len(m.value.items))
	for _, item := range m.value.items {
		if item.kind != kindString {
			r.recFail(rec, domain.MsgEditInvalid, m.name+"_remove")
			return nil, false
		}
		// В attributes ключ объекта сохраняется дословно. Обработка
		// пробелов при удалении могла бы выбрать другой атрибут.
		key := item.str
		if m.name != "attributes" {
			key = strings.TrimSpace(key)
		}
		keys = append(keys, key)
	}
	return keys, true
}

func (r *reader) removeSection(rec *Record, m member, dst *[]service.SectionInput) bool {
	sec := service.SectionInput{Section: m.name}
	for i, item := range m.value.items {
		v, ok := r.parameterValue(rec, m.name+"_remove", i, item)
		if !ok {
			return false
		}
		sec.Values = append(sec.Values, v)
	}
	*dst = append(*dst, sec)
	return true
}

func (r *reader) variantUpdate(rec *Record, i int, item value) (service.VariantUpdate, bool) {
	var up service.VariantUpdate
	if item.kind != kindObject {
		r.recFail(rec, domain.MsgEditInvalid, "variants_update")
		return up, false
	}
	plain, add, remove := r.splitEdits(item, true)
	v, ok := r.variant(rec, i, plain)
	if !ok {
		return up, false
	}
	up.Label, up.Sections, up.Attributes = v.Label, v.Sections, v.Attributes
	plus, ok := r.variant(rec, i, add)
	if !ok {
		return up, false
	}
	up.SectionsAdd, up.AttributesAdd = plus.Sections, plus.Attributes
	for _, m := range remove.members {
		if m.value.kind != kindArray {
			r.recFail(rec, domain.MsgImportSectionArray, m.name+"_remove")
			return up, false
		}
		if m.name == "attributes" {
			up.AttributesRemove, ok = r.removeKeys(rec, m)
			if !ok {
				return up, false
			}
		} else if !r.removeSection(rec, m, &up.SectionsRemove) {
			return up, false
		}
	}
	return up, true
}

func (r *reader) variantSelector(rec *Record, i int, item value) (service.VariantSelector, bool) {
	var sel service.VariantSelector
	if item.kind == kindString {
		sel.Label = strings.TrimSpace(item.str)
		return sel, true
	}
	if item.kind != kindObject {
		r.recFail(rec, domain.MsgEditInvalid, "variants_remove")
		return sel, false
	}
	for _, m := range item.members {
		switch {
		case m.name == "label" && m.value.kind == kindString:
			sel.Label = strings.TrimSpace(m.value.str)
		case m.name == "expect" && m.value.kind == kindObject && len(m.value.members) > 0:
			for _, e := range m.value.members {
				val := object(pair("parameter", str(e.name)))
				if e.value.kind == kindObject {
					for _, f := range e.value.members {
						if f.name != "min" && f.name != "max" && f.name != "value" {
							r.recFail(rec, domain.MsgEditInvalid, "variants_remove.expect")
							return sel, false
						}
						val.members = append(val.members, f)
					}
				} else {
					val.members = append(val.members, pair("value", e.value))
				}
				pv, ok := r.parameterValue(rec, "variants_remove.expect", i, val)
				if !ok {
					return sel, false
				}
				sel.Expect = append(sel.Expect, pv)
			}
		default:
			r.recFail(rec, domain.MsgEditInvalid, "variants_remove")
			return sel, false
		}
	}
	return sel, true
}
