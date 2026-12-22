package service

import (
	"math"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

// expandEdits строит полные секции из состояния текущей транзакции.
// Оригинал запроса остаётся у вызывающего до повторного чтения под блокировкой.
func (sm *stateMerger) expandEdits(in *DeviceInput, cur *deviceState, p domain.ParsedDesignation) error {
	if in.FieldsAdd != nil || in.FieldsRemove != nil {
		if in.Fields != nil {
			return domain.InvalidEdit("fields")
		}
		for _, key := range in.FieldsRemove {
			if domain.ParserFieldKnown(p.System, p.Kind, key) || !classificationField(key) && !(p.System == domain.SystemOther && domain.OtherFieldKnown(key)) {
				return domain.InvalidEdit("fields_remove." + key)
			}
		}
		add, err := validateExplicitFields(p, in.FieldsAdd, sm.snap)
		if err != nil {
			return err
		}
		fields, err := domain.EditList("fields", cur.fields, add, in.FieldsRemove, func(f domain.Field) string { return f.Name }, func(a, b domain.Field) bool { return a == b }, false)
		if err != nil {
			return err
		}
		fields, err = validateExplicitFields(p, fields, sm.snap)
		if err != nil {
			return err
		}
		in.Fields = &fields
	}
	if in.ManufacturersAdd != nil || in.ManufacturersRemove != nil {
		if in.Manufacturers != nil {
			return domain.InvalidEdit("manufacturers")
		}
		names, err := domain.EditStrings("manufacturers", cur.manufacturers, trimList(in.ManufacturersAdd), trimList(in.ManufacturersRemove))
		if err != nil {
			return err
		}
		in.Manufacturers = &names
	}
	if err := editLinks(in, cur); err != nil {
		return err
	}
	if err := editAttributes(&in.Attributes, cur.attributes, in.AttributesAdd, in.AttributesRemove); err != nil {
		return err
	}
	if err := sm.editSections(&in.Sections, cur.groupValues, in.SectionsAdd, in.SectionsRemove); err != nil {
		return err
	}
	return sm.editVariants(in, cur.variants, p)
}

func trimList(list []string) []string {
	out := slices.Clone(list)
	for i, v := range out {
		out[i] = strings.TrimSpace(v)
	}
	return out
}

func editLinks(in *DeviceInput, cur *deviceState) error {
	if in.AnalogsAdd != nil || in.AnalogsRemove != nil {
		if in.Analogs != nil {
			return domain.InvalidEdit("analogs")
		}
		old := make([]AnalogInput, len(cur.analogs))
		for i, v := range cur.analogs {
			old[i] = AnalogInput{Designation: v.Designation, Note: v.Note}
		}
		add := slices.Clone(in.AnalogsAdd)
		for i := range add {
			name, err := domain.Canonicalize(add[i].Designation)
			if err != nil {
				return err
			}
			add[i].Designation = name
			add[i].Note = strings.TrimSpace(add[i].Note)
		}
		remove, err := canonicalNames(in.AnalogsRemove)
		if err != nil {
			return err
		}
		list, err := domain.EditList("analogs", old, add, remove, func(v AnalogInput) string { return v.Designation }, func(a, b AnalogInput) bool { return a == b }, false)
		if err != nil {
			return err
		}
		in.Analogs = &list
	}
	if in.SynonymsAdd != nil || in.SynonymsRemove != nil {
		if in.Synonyms != nil {
			return domain.InvalidEdit("synonyms")
		}
		old := make([]SynonymInput, len(cur.synonyms))
		for i, v := range cur.synonyms {
			old[i] = SynonymInput(v)
		}
		add := slices.Clone(in.SynonymsAdd)
		for i := range add {
			name, err := domain.Canonicalize(add[i].Designation)
			if err != nil {
				return err
			}
			add[i].Designation = name
			add[i].Note = strings.TrimSpace(add[i].Note)
		}
		remove, err := canonicalNames(in.SynonymsRemove)
		if err != nil {
			return err
		}
		list, err := domain.EditList("synonyms", old, add, remove, func(v SynonymInput) string { return v.Designation }, func(a, b SynonymInput) bool {
			return a.Note == b.Note && intPtrEqual(a.YearFrom, b.YearFrom) && intPtrEqual(a.YearTo, b.YearTo)
		}, false)
		if err != nil {
			return err
		}
		in.Synonyms = &list
	}
	if in.SourcesAdd != nil || in.SourcesRemove != nil {
		if in.Sources != nil {
			return domain.InvalidEdit("sources")
		}
		old := make([]SourceRefInput, len(cur.sources))
		for i, v := range cur.sources {
			old[i] = SourceRefInput(v)
		}
		list, err := domain.EditList("sources", old, in.SourcesAdd, in.SourcesRemove, func(v SourceRefInput) string { return v.Code }, func(a, b SourceRefInput) bool { return a == b }, false)
		if err != nil {
			return err
		}
		in.Sources = &list
	}
	return nil
}

func canonicalNames(names []string) ([]string, error) {
	out := make([]string, len(names))
	for i, s := range names {
		name, err := domain.Canonicalize(s)
		if err != nil {
			return nil, err
		}
		out[i] = name
	}
	return out, nil
}

func editAttributes(dst *[]catalog.AttributeValue, cur, add []catalog.AttributeValue, remove []string) error {
	if add == nil && remove == nil {
		return nil
	}
	if *dst != nil {
		return domain.InvalidEdit("attributes")
	}
	attrs, err := domain.EditList("attributes", cur, normalizeAttrs(add), remove, func(a catalog.AttributeValue) string { return a.Attribute }, attrEqual, false)
	if err != nil {
		return err
	}
	*dst = attrs
	return nil
}

// checkEditSections запрещает два разных адреса одного значения в Go API.
// После слияния у значения остаётся только имя внешней секции.
func checkEditSections(sections []SectionInput) error {
	for _, sec := range sections {
		for _, v := range sec.Values {
			if v.Section != "" && v.Section != sec.Section {
				return domain.InvalidEdit(sec.Section + "." + v.Parameter)
			}
		}
	}
	return nil
}

func (sm *stateMerger) editSections(dst *[]SectionInput, cur map[string][]stateValue, add, remove []SectionInput) error {
	if len(add)+len(remove) == 0 {
		return nil
	}
	type changes struct{ add, remove []catalog.ParameterValue }
	edits := make(map[string]changes)
	for i, list := range [][]SectionInput{add, remove} {
		if err := checkEditSections(list); err != nil {
			return err
		}
		seen := make(map[string]bool)
		for _, sec := range list {
			if seen[sec.Section] || slices.ContainsFunc(*dst, func(s SectionInput) bool { return s.Section == sec.Section }) {
				return domain.InvalidEdit(sec.Section)
			}
			seen[sec.Section] = true
			if _, ok := sm.snap.GroupBySection(sec.Section); !ok {
				return domain.NewErrorf(domain.CodeValidationFailed, domain.MsgSvcSectionUnknown, sec.Section)
			}
			change := edits[sec.Section]
			if i == 0 {
				change.add = sec.Values
			} else {
				change.remove = sec.Values
			}
			edits[sec.Section] = change
		}
	}
	sections := slices.Clone(*dst)
	for _, g := range sm.snap.Groups {
		change, ok := edits[g.SectionName]
		if !ok {
			continue
		}
		plus, minus := change.add, change.remove
		keys := make([]string, len(minus))
		for i, v := range minus {
			p, ok := sm.snap.Parameter(v.Parameter)
			if !ok || p.Group != g.Code || v.Exact != nil || v.Min != nil || v.Max != nil ||
				(p.ValueType == catalog.ValueEnum) != (v.Text != nil) ||
				(v.Text != nil && strings.TrimSpace(*v.Text) == "") {
				return domain.InvalidEdit(g.SectionName + "_remove")
			}
			seen := make(map[string]bool, len(v.Conditions))
			for _, c := range v.Conditions {
				if _, ok := sm.snap.Condition(c.Condition); !ok || seen[c.Condition] ||
					math.IsNaN(c.Value) || math.IsInf(c.Value, 0) {
					return domain.InvalidEdit(g.SectionName + "_remove")
				}
				seen[c.Condition] = true
			}
			keys[i] = sm.snap.ValueKey(v)
		}
		old := make([]catalog.ParameterValue, len(cur[g.Code]))
		for i, v := range cur[g.Code] {
			old[i] = stateToParameterValue(g.SectionName, v)
		}
		vals, err := domain.EditList(g.SectionName, old, plus, keys, sm.snap.ValueKey, parameterEqual, true)
		if err != nil {
			return err
		}
		sections = append(sections, SectionInput{Section: g.SectionName, Values: vals})
	}
	*dst = sections
	return nil
}

func parameterEqual(a, b catalog.ParameterValue) bool {
	return a.Parameter == b.Parameter && numPtrEqual(a.Exact, b.Exact) &&
		numPtrEqual(a.Min, b.Min) && numPtrEqual(a.Max, b.Max) &&
		strPtrEqual(a.Text, b.Text) && condsEqual(a.Conditions, b.Conditions)
}
