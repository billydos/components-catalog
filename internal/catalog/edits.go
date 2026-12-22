package catalog

import (
	"maps"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/domain"
)

// DefinitionEdit меняет перечисленные поля существующего определения.
// Остальные поля берутся из текущей ревизии каталога.
type DefinitionEdit struct {
	Entity                                               NameEntity
	Code                                                 string
	Kinds, KindsAdd, KindsRemove                         []domain.Kind
	EnumValues, EnumValuesAdd, EnumValuesRemove          []string
	ConditionSets, ConditionSetsAdd, ConditionSetsRemove []ConditionSet
	Names                                                []NameEdit
	Unit, Group, Rule, Section                           *string
	ValueType                                            *ValueType
	Type                                                 *AttrType
	AllowNegative, Active                                *bool
	Ceiling                                              *float64
	Priority                                             *Priority
	SortOrder                                            *int
}

// NameEdit меняет переводы поля определения или одного значения enum.
type NameEdit struct {
	Field, Value string
	Add          Localized
	Remove       []string
}

// ResolveEdits разворачивает изменения в обычные строки для общей
// проверки метасхемы, проверки сохранённых данных и записи.
func ResolveEdits(base *Snapshot, in Input) (Input, []Problem) {
	if len(in.Edits) == 0 {
		return in, nil
	}
	in.Names = maps.Clone(in.Names)
	if in.Names == nil {
		in.Names = make(map[NameKey]Localized)
	}
	// append не должен писать в срез вызывающего при повторе транзакции.
	in.Kinds = slices.Clip(in.Kinds)
	in.Systems = slices.Clip(in.Systems)
	in.Units = slices.Clip(in.Units)
	in.Categories = slices.Clip(in.Categories)
	in.SourceTypes = slices.Clip(in.SourceTypes)
	in.Conditions = slices.Clip(in.Conditions)
	in.Groups = slices.Clip(in.Groups)
	in.Parameters = slices.Clip(in.Parameters)
	in.Attributes = slices.Clip(in.Attributes)
	in.Rules = slices.Clip(in.Rules)
	for _, edit := range in.Edits {
		if err := edit.apply(base, &in); err != nil {
			de, ok := domain.AsError(err)
			if !ok {
				return Input{}, []Problem{metaProblem(domain.MsgEditInvalid, edit.Code)}
			}
			return Input{}, []Problem{Problemf(de.Code, de.MsgID, de.Args...)}
		}
	}
	in.Edits = nil
	return in, nil
}

func (ed DefinitionEdit) validFields() bool {
	parameter, attribute := ed.Entity == NameParameters, ed.Entity == NameAttributes
	condition, group := ed.Entity == NameConditions, ed.Entity == NameGroups
	if !parameter && (ed.ConditionSets != nil || ed.ConditionSetsAdd != nil || ed.ConditionSetsRemove != nil ||
		ed.ValueType != nil || ed.Ceiling != nil || ed.Priority != nil) {
		return false
	}
	if (!attribute && ed.Type != nil) || (!group && ed.Section != nil) {
		return false
	}
	if !parameter && !condition && ed.AllowNegative != nil {
		return false
	}
	if parameter || attribute {
		return true
	}
	return ed.Kinds == nil && ed.KindsAdd == nil && ed.KindsRemove == nil &&
		ed.EnumValues == nil && ed.EnumValuesAdd == nil && ed.EnumValuesRemove == nil &&
		ed.Group == nil && ed.Rule == nil && ed.Active == nil &&
		(group || ed.SortOrder == nil) && (condition || ed.Unit == nil)
}

func (ed DefinitionEdit) apply(base *Snapshot, in *Input) error {
	code := ed.Code
	name := DefinitionName(ed.Entity, code, NameField)
	if isDictionary(ed.Entity) || !base.HasNameObject(name) {
		return domain.NewErrorf(domain.CodeInvalidImportFile, domain.MsgEditMissing, string(ed.Entity)+"."+code)
	}
	if !ed.validFields() {
		return domain.InvalidEdit(code)
	}
	keepName := false
	for _, n := range ed.Names {
		key := NameKey{Entity: ed.Entity, Code: code, Value: n.Value, Field: n.Field}
		if _, ok := in.Names[key]; ok {
			return domain.InvalidEdit(code + "." + n.Field)
		}
		texts := base.NamesOf(key)
		if texts == nil {
			texts = make(Localized)
		}
		seen := make(map[string]bool)
		for _, lang := range n.Remove {
			if _, both := n.Add[lang]; both || seen[lang] || !domain.Language(lang).IsValid() {
				return domain.InvalidEdit(code + "." + n.Field + "." + lang)
			}
			seen[lang] = true
			delete(texts, lang)
		}
		for _, lang := range slices.Sorted(maps.Keys(n.Add)) {
			// NameRows обрезает пробелы при записи, в том числе для Go API.
			text := strings.TrimSpace(n.Add[lang])
			if s, ok := texts[lang]; ok && s != text {
				return domain.NewErrorf(domain.CodeAddConflict, domain.MsgEditConflict, code+"."+n.Field, lang)
			}
			texts[lang] = text
		}
		in.Names[key] = texts
		if key == name {
			keepName = maps.Equal(texts, base.NamesOf(key))
		}
	}
	// В старой базе название может быть без en. CheckImportNames
	// требует английский перевод только при фактической замене названия.
	if keepName {
		delete(in.Names, name)
	}
	switch ed.Entity {
	case NameKinds:
		in.Kinds = append(in.Kinds, KindDef{Code: domain.Kind(code)})
	case NameSystems:
		in.Systems = append(in.Systems, SystemDef{Code: domain.System(code)})
	case NameUnits:
		in.Units = append(in.Units, UnitDef{Code: code})
	case NameCategories:
		in.Categories = append(in.Categories, CategoryDef{Code: code})
	case NameSourceTypes:
		in.SourceTypes = append(in.SourceTypes, SourceTypeDef{Code: code})
	case NameRules:
		in.Rules = append(in.Rules, RuleDef{Code: code})
	case NameConditions:
		d, _ := base.Condition(code)
		assign(&d.Unit, ed.Unit)
		assign(&d.AllowNegative, ed.AllowNegative)
		in.Conditions = append(in.Conditions, d)
	case NameGroups:
		g, _ := base.Group(code)
		assign(&g.SectionName, ed.Section)
		assign(&g.SortOrder, ed.SortOrder)
		in.Groups = append(in.Groups, g)
	case NameParameters:
		old, _ := base.Parameter(code)
		p := *old
		assign(&p.Unit, ed.Unit)
		assign(&p.Group, ed.Group)
		assign(&p.ValueType, ed.ValueType)
		assign(&p.AllowNegative, ed.AllowNegative)
		assign(&p.ValidationRule, ed.Rule)
		assign(&p.Priority, ed.Priority)
		assign(&p.SortOrder, ed.SortOrder)
		assign(&p.Active, ed.Active)
		if ed.Ceiling != nil {
			p.Ceiling = ed.Ceiling
		}
		if err := ed.lists(base, in, &p.Kinds, &p.EnumValues); err != nil {
			return err
		}
		if err := ed.sets(base, &p); err != nil {
			return err
		}
		in.Parameters = append(in.Parameters, p)
	case NameAttributes:
		old, _ := base.Attribute(code)
		a := *old
		assign(&a.Unit, ed.Unit)
		assign(&a.GroupName, ed.Group)
		assign(&a.Type, ed.Type)
		assign(&a.ValidationRule, ed.Rule)
		assign(&a.SortOrder, ed.SortOrder)
		assign(&a.Active, ed.Active)
		if err := ed.lists(base, in, &a.Kinds, &a.EnumValues); err != nil {
			return err
		}
		in.Attributes = append(in.Attributes, a)
	}
	return nil
}

func assign[T any](dst *T, src *T) {
	if src != nil {
		*dst = *src
	}
}

func (ed DefinitionEdit) lists(base *Snapshot, in *Input, kinds *[]domain.Kind, enums *[]string) error {
	if ed.EnumValues != nil {
		if ed.EnumValuesAdd != nil || ed.EnumValuesRemove != nil {
			return domain.InvalidEdit("enum_values")
		}
		*enums = ed.EnumValues
	} else if ed.EnumValuesAdd != nil || ed.EnumValuesRemove != nil {
		vals, err := domain.EditStrings(ed.Code+".enum_values", *enums, ed.EnumValuesAdd, ed.EnumValuesRemove)
		if err != nil {
			return err
		}
		*enums = vals
	}
	// Удаление отсутствующего перевода ничего не меняет. Если удалено
	// само значение, fillNameDefaults уберёт все его переводы.
	for _, n := range ed.Names {
		if n.Field == NameField && n.Value != "" && len(n.Add) == 0 && !slices.Contains(*enums, n.Value) {
			delete(in.Names, EnumValueName(ed.Entity, ed.Code, n.Value))
		}
	}
	if ed.Kinds != nil {
		if ed.KindsAdd != nil || ed.KindsRemove != nil {
			return domain.InvalidEdit("kinds")
		}
		*kinds = ed.Kinds
		return nil
	}
	if ed.KindsAdd == nil && ed.KindsRemove == nil {
		return nil
	}
	list, err := domain.EditStrings(ed.Code+".kinds", *kinds, ed.KindsAdd, ed.KindsRemove)
	if err != nil {
		return err
	}
	for _, k := range slices.Concat(ed.KindsAdd, ed.KindsRemove) {
		if _, ok := base.Kind(k); !ok && !slices.ContainsFunc(in.Kinds, func(d KindDef) bool { return d.Code == k }) {
			return domain.InvalidEdit(ed.Code + ".kinds." + string(k))
		}
	}
	if len(*kinds) == 0 && len(ed.KindsRemove) > 0 || len(*kinds) > 0 && len(list) == 0 {
		return domain.NewErrorf(domain.CodeInvalidImportFile, domain.MsgEditKinds, ed.Code)
	}
	if len(*kinds) > 0 {
		*kinds = list
	}
	return nil
}

func (ed DefinitionEdit) sets(base *Snapshot, p *ParameterDef) error {
	if ed.ConditionSetsAdd == nil && ed.ConditionSetsRemove == nil {
		if ed.ConditionSets != nil {
			p.ConditionSets = ed.ConditionSets
		}
		return nil
	}
	field := ed.Code + ".condition_sets"
	if ed.ConditionSets != nil {
		return domain.InvalidEdit(field)
	}
	var seen []ConditionSet
	for _, set := range slices.Concat(ed.ConditionSetsAdd, ed.ConditionSetsRemove) {
		if len(set.Items) == 0 || hasSet(seen, set) {
			return domain.InvalidEdit(field)
		}
		codes := make(map[string]bool)
		for _, it := range set.Items {
			if strings.TrimSpace(it.Condition) == "" || codes[it.Condition] || !it.Mode.Valid() || it.FixedValue != nil && (it.Mode != ModeRequired || !finite(*it.FixedValue)) {
				return domain.InvalidEdit(field)
			}
			codes[it.Condition] = true
		}
		seen = append(seen, set)
	}
	for _, set := range ed.ConditionSetsRemove {
		for _, it := range set.Items {
			if _, ok := base.Condition(it.Condition); !ok {
				return domain.InvalidEdit(field + "." + it.Condition)
			}
		}
	}
	sets := slices.DeleteFunc(slices.Clone(p.ConditionSets), func(set ConditionSet) bool { return hasSet(ed.ConditionSetsRemove, set) })
	for _, set := range ed.ConditionSetsAdd {
		if !hasSet(sets, set) {
			sets = append(sets, set)
		}
	}
	if len(sets) != len(p.ConditionSets) || !slices.EqualFunc(sets, p.ConditionSets, conditionSetsEqual) {
		for i := range sets {
			sets[i].No = i + 1
		}
		p.ConditionSets = sets
	}
	return nil
}

func hasSet(sets []ConditionSet, want ConditionSet) bool {
	return slices.ContainsFunc(sets, func(s ConditionSet) bool { return conditionSetsEqual(s, want) })
}
