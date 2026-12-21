package catalog_test

import (
	"math"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

func TestImplicitConditions(t *testing.T) {
	snap := seedSnapshot(t)
	param, _ := snap.Parameter("hfe")
	set := func(voltage float64) catalog.ConditionSet {
		return catalog.ConditionSet{Items: []catalog.ConditionSetItem{
			{Condition: "Ic", Mode: catalog.ModeRequired},
			{Condition: "Vce", Mode: catalog.ModeRequired, FixedValue: f(voltage)},
		}}
	}
	optional := set(0)
	optional.Items[1] = catalog.ConditionSetItem{Condition: "Vce", Mode: catalog.ModeOptional}
	unused := set(15)
	unused.Items[0].Condition = "Ie"
	withSets := func(sets ...catalog.ConditionSet) *catalog.Snapshot {
		t.Helper()
		p := *param
		for i := range sets {
			sets[i].No = i + 1
		}
		p.ConditionSets = sets
		out, probs := catalog.ApplyCatalog(snap, catalog.Input{Parameters: []catalog.ParameterDef{p}})
		if len(probs) > 0 {
			t.Fatal(probs)
		}
		return out
	}
	before := withSets(set(10), unused)
	for _, tc := range []struct {
		name     string
		after    *catalog.Snapshot
		explicit bool
		conflict bool
	}{
		{"Changed", withSets(set(5)), false, true},
		{"Removed", withSets(optional), false, true},
		{"Ambiguous", withSets(set(10), set(5)), false, true},
		{"AlternativeWithoutConstant", withSets(set(10), optional), false, true},
		{"Reordered", withSets(unused, set(10)), false, false},
		{"UnusedRemoved", withSets(set(10)), false, false},
		{"ExplicitStillValid", withSets(optional), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := catalog.ParameterValue{Parameter: "hfe", Section: "parameters", Min: f(40),
				Conditions: []catalog.ConditionValue{{Condition: "Ic", Value: 1}}}
			if tc.explicit {
				v.Conditions = append(v.Conditions, catalog.ConditionValue{Condition: "Vce", Value: 10})
			}
			check := catalog.NewCompatibility(before, tc.after)
			check.Check(&catalog.Device{Kind: domain.KindTransistor, Designation: "КТ315А", Values: []catalog.ParameterValue{v}})
			probs := check.Problems()
			if tc.conflict && (len(probs) != 1 || probs[0].Code != domain.CodeFixedValueChanged) || !tc.conflict && len(probs) != 0 {
				t.Fatalf("проблемы: %v", probs)
			}
		})
	}
}

func TestImplicitConditionsWithSeparators(t *testing.T) {
	snap := seedSnapshot(t)
	param, _ := snap.Parameter("hfe")
	const code = "Ic=1;Vce"
	withItems := func(items ...catalog.ConditionSetItem) *catalog.Snapshot {
		t.Helper()
		p := *param
		p.ConditionSets = []catalog.ConditionSet{{No: 1, Items: items}}
		out, probs := catalog.ApplyCatalog(snap, catalog.Input{
			Conditions: []catalog.ConditionDef{{Code: code}},
			Parameters: []catalog.ParameterDef{p},
		})
		if len(probs) > 0 {
			t.Fatal(probs)
		}
		return out
	}
	before := withItems(
		catalog.ConditionSetItem{Condition: "Ic", Mode: catalog.ModeRequired, FixedValue: f(1)},
		catalog.ConditionSetItem{Condition: "Vce", Mode: catalog.ModeRequired, FixedValue: f(10)},
	)
	after := withItems(catalog.ConditionSetItem{Condition: code, Mode: catalog.ModeRequired, FixedValue: f(10)})
	check := catalog.NewCompatibility(before, after)
	check.Check(&catalog.Device{Kind: domain.KindTransistor, Designation: "КТ315А", Values: []catalog.ParameterValue{
		{Parameter: "hfe", Section: "parameters", Min: f(40)},
	}})
	if problems := check.Problems(); len(problems) != 1 || problems[0].Code != domain.CodeFixedValueChanged {
		t.Fatalf("одно условие принято за два: %v", problems)
	}
}

func TestStoredValueViolations(t *testing.T) {
	snap := seedSnapshot(t)
	param, _ := snap.Parameter("hfe")
	withLimit := func(limit float64) *catalog.Snapshot {
		p := *param
		p.Ceiling = f(limit)
		out, probs := catalog.ApplyCatalog(snap, catalog.Input{Parameters: []catalog.ParameterDef{p}})
		if len(probs) > 0 {
			t.Fatal(probs)
		}
		return out
	}
	d := &catalog.Device{Kind: domain.KindTransistor, Designation: "КТ315А", Values: []catalog.ParameterValue{
		{Parameter: "hfe", Section: "parameters", Min: f(40), Conditions: []catalog.ConditionValue{{Condition: "Ic", Value: 1}}},
		{Parameter: "hfe", Section: "parameters", Min: f(60), Conditions: []catalog.ConditionValue{{Condition: "Ic", Value: 2}}},
	}}
	check := catalog.NewCompatibility(withLimit(20), withLimit(50))
	check.Check(d)
	if probs := check.Problems(); len(probs) > 0 {
		t.Fatalf("частичное исправление старой базы: %v", probs)
	}
	check = catalog.NewCompatibility(withLimit(50), withLimit(20))
	check.Check(d)
	if probs := check.Problems(); len(probs) != 1 {
		t.Fatalf("новое нарушение потолка: %v", probs)
	}

	// Старое нарушение применимости к классу не отменяет проверку условий.
	before := snap.Clone()
	p, _ := before.Parameter("hfe")
	p.Kinds = []domain.Kind{domain.KindDiode}
	after := before.Clone()
	p, _ = after.Parameter("hfe")
	p.ConditionSets = nil
	check = catalog.NewCompatibility(before, after)
	check.Check(d)
	if probs := check.Problems(); len(probs) != 1 || probs[0].Code != domain.CodeInvalidImportFile {
		t.Fatalf("пропущено удаление наборов: %v", probs)
	}

	after = snap.Clone()
	p, _ = after.Parameter("hfe")
	for _, set := range p.ConditionSets {
		for _, item := range set.Items {
			if item.Condition == "Vce" && item.FixedValue != nil && *item.FixedValue == 0 {
				*item.FixedValue = math.Copysign(0, -1)
			}
		}
	}
	check = catalog.NewCompatibility(snap, after)
	check.Check(d)
	if probs := check.Problems(); len(probs) > 0 {
		t.Fatalf("знак нуля изменил смысл: %v", probs)
	}
}

func TestStoredVariantViolation(t *testing.T) {
	// Одинаковая ошибка формы корпуса переходит с одного исполнения на другое.
	snap := seedSnapshot(t)
	withRule := func(code string) *catalog.Snapshot {
		in := catalog.Input{}
		for _, key := range []string{"height", "x", "y"} {
			p := catalog.ParameterDef{Code: key, Group: "electrical", ValueType: catalog.ValueExact, Active: true}
			if key == code {
				p.ValidationRule = catalog.RuleCapDimensionsForm
			}
			in.Parameters = append(in.Parameters, p)
		}
		out, probs := catalog.ApplyCatalog(snap, in)
		if len(probs) > 0 {
			t.Fatal(probs)
		}
		return out
	}
	variant := func(label string, power float64) catalog.Variant {
		return catalog.Variant{Label: label, Values: []catalog.ParameterValue{
			{Parameter: "Pnom", Section: "ratings", Exact: f(power)},
			{Parameter: "height", Section: "parameters", Exact: f(1)},
			{Parameter: label, Section: "parameters", Exact: f(1)},
		}}
	}
	check := catalog.NewCompatibility(withRule("x"), withRule("y"))
	check.Check(&catalog.Device{Kind: domain.KindResistor, Designation: "СП3-33",
		Variants: []catalog.Variant{variant("x", 1), variant("y", 2)}})
	if probs := check.Problems(); len(probs) != 1 {
		t.Fatalf("нарушение в другом исполнении: %v", probs)
	}
}

func TestNonFiniteNumbers(t *testing.T) {
	snap := seedSnapshot(t)
	for _, n := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		p := catalog.ParameterDef{Code: "hfe", Group: "electrical", ValueType: catalog.ValueLimits,
			Ceiling: f(n), ConditionSets: []catalog.ConditionSet{{No: 1, Items: []catalog.ConditionSetItem{
				{Condition: "Vce", Mode: catalog.ModeRequired, FixedValue: f(n)},
			}}}}
		_, probs := catalog.ApplyCatalog(snap, catalog.Input{Parameters: []catalog.ParameterDef{p}})
		if len(probs) != 2 || probs[0].MsgID != domain.MsgMetaParamCeilingFinite || probs[1].MsgID != domain.MsgMetaCondFixedFinite {
			t.Fatalf("каталог с %v: %v", n, probs)
		}
		probs = catalog.NewEngine(snap).ValidateDevice(&catalog.Device{
			Kind: domain.KindTransistor, Designation: "КТ315А",
			Attributes: []catalog.AttributeValue{{Attribute: "yearFrom", Num: f(n)}},
			Values: []catalog.ParameterValue{{Parameter: "hfe", Section: "parameters", Min: f(n),
				Conditions: []catalog.ConditionValue{{Condition: "Ic", Value: 1}, {Condition: "Vce", Value: n}}}},
		})
		found := make(map[domain.MsgID]bool)
		for _, p := range probs {
			found[p.MsgID] = true
		}
		for _, id := range []domain.MsgID{domain.MsgEngineAttrFinite, domain.MsgValueKeyFinite, domain.MsgCondFinite} {
			if !found[id] {
				t.Fatalf("запись с %v: пропущено нарушение %s: %v", n, id, probs)
			}
		}
	}
}
