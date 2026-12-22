package service

import (
	"math"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

func (sm *stateMerger) editVariants(in *DeviceInput, cur []stateVariant, p domain.ParsedDesignation) error {
	kind := p.Kind
	if in.VariantsAdd == nil && in.VariantsRemove == nil && in.VariantsUpdate == nil {
		return nil
	}
	if in.Variants != nil {
		return domain.InvalidEdit("variants")
	}
	if len(in.VariantsAdd)+len(in.VariantsRemove)+len(in.VariantsUpdate) == 0 {
		return nil
	}
	if !catalog.NewEngine(sm.snap).KindAllowsVariants(kind) {
		return domain.NewErrorf(domain.CodeValidationFailed, domain.MsgEngineKindNoVariants, string(kind))
	}
	// Метка нужна только адресуемым исполнениям. Безымянные строки
	// прежних файлов проходят через изменение соседних строк без потерь.
	index := make(map[string]int, len(cur))
	for i, v := range cur {
		label := strings.TrimSpace(v.Label)
		if label == "" {
			continue
		}
		if _, ok := index[label]; ok {
			index[label] = -1
		} else {
			index[label] = i
		}
	}
	used := make(map[string]bool)
	claim := func(label string) (int, bool, error) {
		if label == "" {
			return 0, false, domain.NewErrorf(domain.CodeValidationFailed, domain.MsgVariantLabelRequired)
		}
		i, found := index[label]
		if used[label] || i < 0 {
			return 0, false, domain.InvalidEdit("variants." + label)
		}
		used[label] = true
		return i, found, nil
	}
	remove := make(map[int]bool)
	for _, sel := range in.VariantsRemove {
		label := strings.TrimSpace(sel.Label)
		i, found, err := claim(label)
		if err != nil {
			return err
		}
		if err := sm.checkExpected(sel.Expect); err != nil {
			return err
		}
		if !found {
			continue
		}
		for _, want := range sel.Expect {
			if !slices.ContainsFunc(cur[i].Values, func(v stateValue) bool { return parameterEqual(stateToParameterValue(v.Section, v), want) }) {
				return domain.NewErrorf(domain.CodeVariantConflict, domain.MsgVariantConflict, label)
			}
		}
		remove[i] = true
	}
	variants := make([]VariantInput, len(cur))
	for i, v := range cur {
		variants[i] = variantInput(v)
	}
	for _, up := range in.VariantsUpdate {
		label := strings.TrimSpace(up.Label)
		i, found, err := claim(label)
		if err != nil {
			return err
		}
		if !found {
			return domain.NewErrorf(domain.CodeVariantNotFound, domain.MsgVariantMissing, label)
		}
		if err := sm.updateVariant(&variants[i], cur[i], up); err != nil {
			return err
		}
	}
	out := make([]VariantInput, 0, len(cur)+len(in.VariantsAdd))
	for i, v := range variants {
		if !remove[i] {
			out = append(out, v)
		}
	}
	for _, v := range in.VariantsAdd {
		v.Label = strings.TrimSpace(v.Label)
		i, found, err := claim(v.Label)
		if err != nil {
			return err
		}
		if err := checkEditSections(v.Sections); err != nil {
			return err
		}
		if !found {
			out = append(out, v)
			continue
		}
		tmp := DeviceInput{Variants: &[]VariantInput{v}}
		if err := validateInputShape(&tmp); err != nil {
			return err
		}
		if _, err := validateSections(tmp, domain.ParsedDesignation{Kind: kind}, sm.snap); err != nil {
			return err
		}
		old := cur[i]
		old.Label = strings.TrimSpace(old.Label)
		if !variantsEqual([]stateVariant{old}, sm.merge(&deviceState{}, &tmp, nil, nil, nil, nil).variants) {
			return domain.NewErrorf(domain.CodeVariantConflict, domain.MsgVariantConflict, v.Label)
		}
	}
	in.Variants = &out
	if err := validateInputShape(in); err != nil {
		return err
	}
	_, err := validateSections(*in, p, sm.snap)
	return err
}

func (sm *stateMerger) checkExpected(expect []catalog.ParameterValue) error {
	if expect != nil && len(expect) == 0 {
		return domain.InvalidEdit("variants_remove.expect")
	}
	seen := make(map[string]bool, len(expect))
	for _, v := range expect {
		p, ok := sm.snap.Parameter(v.Parameter)
		ranged := v.Min != nil || v.Max != nil
		if !ok || seen[v.Parameter] || len(v.Conditions) > 0 || v.Text != nil || (v.Exact != nil) == ranged {
			return domain.InvalidEdit("variants_remove.expect")
		}
		if v.Section != "" {
			if group, ok := sm.snap.GroupBySection(v.Section); !ok || group.Code != p.Group {
				return domain.InvalidEdit("variants_remove.expect")
			}
		}
		for _, x := range []*float64{v.Exact, v.Min, v.Max} {
			if x != nil && (math.IsNaN(*x) || math.IsInf(*x, 0)) {
				return domain.InvalidEdit("variants_remove.expect")
			}
		}
		if v.Min != nil && v.Max != nil && *v.Min > *v.Max {
			return domain.InvalidEdit("variants_remove.expect")
		}
		seen[v.Parameter] = true
	}
	return nil
}

func variantInput(v stateVariant) VariantInput {
	out := VariantInput{Label: v.Label, Attributes: v.Attributes}
	for _, val := range v.Values {
		n := slices.IndexFunc(out.Sections, func(s SectionInput) bool { return s.Section == val.Section })
		if n < 0 {
			n = len(out.Sections)
			out.Sections = append(out.Sections, SectionInput{Section: val.Section})
		}
		sec := &out.Sections[n]
		sec.Values = append(sec.Values, stateToParameterValue(val.Section, val))
	}
	return out
}

func (sm *stateMerger) updateVariant(dst *VariantInput, old stateVariant, up VariantUpdate) error {
	if err := checkEditSections(up.Sections); err != nil {
		return err
	}
	if err := editAttributes(&up.Attributes, old.Attributes, up.AttributesAdd, up.AttributesRemove); err != nil {
		return err
	}
	if up.Attributes != nil {
		dst.Attributes = up.Attributes
	}
	byGroup := make(map[string][]stateValue)
	for _, v := range old.Values {
		g, _ := sm.snap.GroupBySection(v.Section)
		byGroup[g.Code] = append(byGroup[g.Code], v)
	}
	if err := sm.editSections(&up.Sections, byGroup, up.SectionsAdd, up.SectionsRemove); err != nil {
		return err
	}
	dst.Sections = slices.DeleteFunc(dst.Sections, func(sec SectionInput) bool {
		return slices.ContainsFunc(up.Sections, func(s SectionInput) bool { return sec.Section == s.Section })
	})
	dst.Sections = append(dst.Sections, up.Sections...)
	return nil
}
