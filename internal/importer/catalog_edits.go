package importer

import (
	"maps"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

func editKey(key string) bool {
	return strings.HasSuffix(key, "_add") || strings.HasSuffix(key, "_remove")
}

func (r *catReader) definitionEdit(section string, row value) {
	code, ok := r.str(row, section, "", "code", true)
	if !ok {
		return
	}
	ed := catalog.DefinitionEdit{Entity: catalog.NameEntity(section), Code: code}
	lists := withNameKeys(section)
	allowed := []string{"code"}
	switch section {
	case "parameters", "attributes":
		lists = append(lists, "kinds", "enum_values")
		allowed = append(allowed, "unit", "group", "rule", "sort_order", "is_active")
		if section == "parameters" {
			lists = append(lists, "condition_sets")
			allowed = append(allowed, "value_type", "allow_negative", "ceiling", "priority")
		} else {
			allowed = append(allowed, "type")
		}
	case "conditions":
		allowed = append(allowed, "unit", "allow_negative")
	case "parameter_groups":
		allowed = append(allowed, "section", "sort_order")
	}
	for _, key := range lists {
		allowed = append(allowed, key, key+"_add", key+"_remove")
		plain, _ := row.has(key)
		add, _ := row.has(key + "_add")
		remove, _ := row.has(key + "_remove")
		if plain.kind != kindNull && (add.kind != kindNull || remove.kind != kindNull) {
			r.fail(domain.MsgEditInvalid, code+"."+key)
			return
		}
	}
	if !r.checkKeys(section, row, code, allowed...) {
		return
	}
	for _, m := range row.members {
		if m.value.kind == kindNull {
			continue
		}
		switch m.name {
		case "group", "unit", "rule", "section", "type", "value_type", "priority":
			s, ok := r.str(row, section, code, m.name, true)
			if !ok {
				return
			}
			switch m.name {
			case "group":
				ed.Group = &s
			case "unit":
				ed.Unit = &s
			case "rule":
				ed.Rule = &s
			case "section":
				ed.Section = &s
			case "type":
				t := catalog.AttrType(s)
				ed.Type = &t
			case "value_type":
				t := catalog.ValueType(s)
				ed.ValueType = &t
			case "priority":
				p := catalog.Priority(s)
				ed.Priority = &p
			}
		case "is_active", "allow_negative":
			b, ok := r.boolean(row, section, code, m.name)
			if !ok {
				return
			}
			if m.name == "is_active" {
				ed.Active = &b
			} else {
				ed.AllowNegative = &b
			}
		case "ceiling":
			ed.Ceiling, ok = r.num(row, section, code, m.name)
			if !ok {
				return
			}
		case "sort_order":
			n, ok := r.integer(row, section, code, m.name)
			if !ok {
				return
			}
			ed.SortOrder = &n
		case "kinds", "kinds_add", "kinds_remove":
			vals, ok := r.strSlice(row, section, code, m.name)
			if !ok {
				return
			}
			kinds := make([]domain.Kind, len(vals))
			for i, s := range vals {
				kinds[i] = domain.Kind(s)
			}
			switch m.name {
			case "kinds":
				ed.Kinds = kinds
			case "kinds_add":
				ed.KindsAdd = kinds
			case "kinds_remove":
				ed.KindsRemove = kinds
			}
		case "enum_values", "enum_values_add", "enum_values_remove":
			vals, ok := r.strSlice(row, section, code, m.name)
			if !ok {
				return
			}
			switch m.name {
			case "enum_values":
				ed.EnumValues = vals
			case "enum_values_add":
				ed.EnumValuesAdd = vals
			case "enum_values_remove":
				ed.EnumValuesRemove = vals
			}
		case "condition_sets", "condition_sets_add", "condition_sets_remove":
			sets, ok := r.conditionSets(object(pair("condition_sets", m.value)), code)
			if !ok {
				return
			}
			if sets == nil {
				sets = []catalog.ConditionSet{}
			}
			switch m.name {
			case "condition_sets":
				ed.ConditionSets = sets
			case "condition_sets_add":
				ed.ConditionSetsAdd = sets
			case "condition_sets_remove":
				ed.ConditionSetsRemove = sets
			}
		}
	}
	if !r.nameEdits(row, section, &ed) {
		return
	}
	r.in.Edits = append(r.in.Edits, ed)
}

func (r *catReader) nameEdits(row value, section string, ed *catalog.DefinitionEdit) bool {
	for _, suffix := range []string{"", "_add"} {
		v := object()
		for _, k := range withNameKeys(section) {
			if val, has := row.has(k + suffix); has {
				v.members = append(v.members, pair(k, val))
			}
		}
		names, ok := r.names(v, section, ed.Code)
		if !ok {
			return false
		}
		enums, ok := r.enumNames(v, section, ed.Code)
		if !ok {
			return false
		}
		for _, group := range []map[catalog.NameKey]catalog.Localized{names, enums} {
			if suffix == "" {
				r.addNames(group)
				continue
			}
			for _, key := range slices.SortedFunc(maps.Keys(group), catalog.CompareNameKeys) {
				ed.Names = append(ed.Names, catalog.NameEdit{Field: key.Field, Value: key.Value, Add: group[key]})
			}
		}
	}
	for _, key := range withNameKeys(section) {
		val, _ := row.has(key + "_remove")
		if val.kind == kindNull {
			continue
		}
		if key != "enum_names" {
			if !r.removeLanguages(ed, key, "", val) {
				return false
			}
			continue
		}
		if val.kind != kindObject {
			r.fail(domain.MsgEditInvalid, key+"_remove")
			return false
		}
		seen := make(map[string]bool)
		for _, m := range val.members {
			name := strings.TrimSpace(m.name)
			if name == "" || seen[name] {
				r.fail(domain.MsgEditInvalid, key+"_remove")
				return false
			}
			seen[name] = true
			if !r.removeLanguages(ed, catalog.NameField, name, m.value) {
				return false
			}
		}
	}
	return true
}

func (r *catReader) removeLanguages(ed *catalog.DefinitionEdit, field, enum string, val value) bool {
	if val.kind != kindArray {
		r.fail(domain.MsgEditInvalid, field+"_remove")
		return false
	}
	var langs []string
	for _, item := range val.items {
		if item.kind != kindString {
			r.fail(domain.MsgEditInvalid, field+"_remove")
			return false
		}
		langs = append(langs, item.str)
	}
	for i, n := range ed.Names {
		if n.Field == field && n.Value == enum {
			ed.Names[i].Remove = langs
			return true
		}
	}
	ed.Names = append(ed.Names, catalog.NameEdit{Field: field, Value: enum, Remove: langs})
	return true
}
