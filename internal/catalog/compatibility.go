package catalog

import (
	"maps"
	"slices"
	"strings"

	"github.com/billydos/components-catalog/internal/domain"
)

// ValidationChanges перечисляет коды, у которых изменились правила
// проверки сохранённых значений. Новые коды ещё не имеют значений.
// Привязка правила к классу может затронуть любую запись этого класса.
func ValidationChanges(cur, out *Snapshot) (parameters, attributes, kinds, conditions []string) {
	for _, p := range out.Parameters {
		old, ok := cur.Parameter(p.Code)
		if !ok {
			continue
		}
		if old.Unit != p.Unit || !parameterRulesEqual(*old, p) || conditionsChanged(cur, out, p) {
			parameters = append(parameters, p.Code)
		}
	}
	for _, a := range out.Attributes {
		old, ok := cur.Attribute(a.Code)
		if !ok {
			continue
		}
		if old.Unit != a.Unit || !attributeRulesEqual(*old, a) {
			attributes = append(attributes, a.Code)
		}
	}
	for _, k := range cur.Kinds {
		if !setsEqual(cur.RulesForKind(k.Code), out.RulesForKind(k.Code)) {
			kinds = append(kinds, string(k.Code))
		}
	}
	// В старой базе явное условие могло остаться в записи после
	// удаления всех упоминаний этого условия из наборов параметра.
	for _, c := range out.Conditions {
		if old, ok := cur.Condition(c.Code); ok && old.Unit != c.Unit {
			conditions = append(conditions, c.Code)
		}
	}
	return parameters, attributes, kinds, conditions
}

func conditionsChanged(cur, out *Snapshot, p ParameterDef) bool {
	for _, set := range p.ConditionSets {
		for _, item := range set.Items {
			old, _ := cur.Condition(item.Condition)
			next, _ := out.Condition(item.Condition)
			if old != next {
				return true
			}
		}
	}
	return false
}

// Compatibility собирает новые нарушения по записям. Одна и та же
// причина у нескольких исполнений учитывается один раз на запись.
type Compatibility struct {
	before, after *Engine
	byReason      map[string]*conflict
	ordered       []*conflict
}

type conflict struct {
	reason   Problem
	count    int
	examples []string
}

// NewCompatibility сравнивает действующие и итоговые правила каталога.
func NewCompatibility(cur, out *Snapshot) *Compatibility {
	return &Compatibility{
		before:   &Engine{snap: cur, checkStored: true},
		after:    &Engine{snap: out, checkStored: true},
		byReason: make(map[string]*conflict),
	}
}

// Check проверяет одну запись вместе с исполнениями. Передавать каждую
// запись нужно один раз, с секциями по итоговому каталогу.
func (cc *Compatibility) Check(d *Device) {
	problems := cc.newViolations(d)
	problems = cc.checkMeaning(problems, d.Values, d.Attributes)
	for _, v := range d.Variants {
		problems = cc.checkMeaning(problems, v.Values, v.Attributes)
	}
	seen := make(map[string]bool)
	for _, p := range problems {
		if seen[p.Message] {
			continue
		}
		seen[p.Message] = true
		c := cc.byReason[p.Message]
		if c == nil {
			c = &conflict{reason: p}
			cc.byReason[p.Message] = c
			cc.ordered = append(cc.ordered, c)
		}
		c.count++
		if len(c.examples) < 3 {
			example := d.Designation
			if p.conditions != "" {
				example += " [" + strings.ReplaceAll(p.conditions, ";", ", ") + "]"
			}
			c.examples = append(c.examples, example)
		}
	}
}

func (cc *Compatibility) newViolations(d *Device) []Problem {
	problems := cc.after.ValidateDevice(d)
	if len(problems) == 0 {
		return nil
	}
	// Базы прежних версий могут уже содержать нарушения. Они не должны
	// мешать независимым правкам или постепенному восстановлению каталога.
	existing := make(map[violation]bool)
	for _, p := range cc.before.ValidateDevice(d) {
		existing[violationOf(p)] = true
	}
	violations := problems[:0]
	for _, p := range problems {
		if existing[violationOf(p)] {
			continue
		}
		violations = append(violations, p)
	}
	return violations
}

// violation отличает новое нарушение от старого на том же месте записи.
// Например, повышение потолка может исправить только часть значений.
// Сам потолок и перечень допустимых значений в ключ не входят.
type violation struct {
	variant, value int
	id             domain.MsgID
	field          string
}

func violationOf(p Problem) violation {
	k := violation{variant: p.variant, value: p.value, id: p.MsgID}
	switch p.MsgID {
	case domain.MsgValueKeyCeiling:
		k.field = p.Args[1].(string) // min, max или value
	case domain.MsgEngineAttrEnumInvalid, domain.MsgValueEnumInvalid:
		k.field = p.Args[0].(string)
	case domain.MsgCondFixed, domain.MsgCondNotAllowed, domain.MsgCondSetMismatch:
		// В каждом случае для данного значения нет подходящего набора.
		k.id = domain.MsgCondSetMismatch
	default:
		k.field = p.Message
	}
	return k
}

// Problems возвращает по одной проблеме на причину в порядке обнаружения.
func (cc *Compatibility) Problems() []Problem {
	out := make([]Problem, 0, len(cc.ordered))
	for _, c := range cc.ordered {
		p := c.reason
		code := domain.CodeInvalidImportFile
		if p.Code == domain.CodeFixedValueChanged || p.Code == domain.CodeUnitChanged {
			code = p.Code
		}
		out = append(out, Problemf(code, domain.MsgMetaStoredConflict,
			domain.MsgArg(p.MsgID, p.Args...), c.count, strings.Join(c.examples, ", ")))
	}
	return out
}

// checkMeaning выявляет изменения, при которых сами числа остаются
// допустимыми, но их физический смысл меняется.
func (cc *Compatibility) checkMeaning(probs []Problem, values []ParameterValue, attrs []AttributeValue) []Problem {
	cur, out := cc.before.snap, cc.after.snap
	for _, a := range attrs {
		old, ok := cur.Attribute(a.Attribute)
		next, found := out.Attribute(a.Attribute)
		if ok && found && old.Unit != next.Unit {
			probs = append(probs, unitChange(domain.MsgMetaAttributeUnitChanged, a.Attribute, old.Unit, next.Unit))
		}
	}
	for _, v := range values {
		old, ok := cur.Parameter(v.Parameter)
		next, found := out.Parameter(v.Parameter)
		if !ok || !found {
			continue
		}
		if old.Unit != next.Unit {
			probs = append(probs, unitChange(domain.MsgMetaParameterUnitChanged, v.Parameter, old.Unit, next.Unit))
		}
		if len(v.Conditions) == 0 && len(old.ConditionSets) == 0 && len(next.ConditionSets) == 0 {
			continue
		}
		explicit := make(map[string]float64, len(v.Conditions))
		used := make(map[string]bool, len(v.Conditions))
		for _, cv := range v.Conditions {
			explicit[cv.Condition] = cv.Value
			used[cv.Condition] = true
		}
		before := implicitConditions(old, explicit, used)
		after := implicitConditions(next, explicit, used)
		// Отсутствие подходящего набора проверяет движок. Исправление
		// прежнего нарушения не требует подтверждения смены константы.
		if len(before) > 0 && len(after) > 0 && !slices.Equal(before, after) {
			probs = append(probs, Problemf(domain.CodeFixedValueChanged, domain.MsgMetaFixedValueChanged,
				v.Parameter, strings.Join(before, " | "), strings.Join(after, " | ")))
		}
		for _, code := range slices.Sorted(maps.Keys(used)) {
			a, ok := cur.Condition(code)
			b, found := out.Condition(code)
			if ok && found && a.Unit != b.Unit {
				probs = append(probs, unitChange(domain.MsgMetaConditionUnitChanged, code, a.Unit, b.Unit))
			}
		}
	}
	return probs
}

func unitChange(id domain.MsgID, code, before, after string) Problem {
	if before == "" {
		before = "∅"
	}
	if after == "" {
		after = "∅"
	}
	return Problemf(domain.CodeUnitChanged, id, code, before, after)
}

// implicitConditions возвращает все различные сочетания пропущенных
// констант. {} означает подходящий набор без пропущенных констант.
// Номер набора и порядок условий не участвуют в сравнении.
func implicitConditions(p *ParameterDef, explicit map[string]float64, used map[string]bool) []string {
	if len(p.ConditionSets) == 0 && len(explicit) == 0 {
		return []string{"{}"}
	}
	var alternatives []string
	for _, set := range p.ConditionSets {
		if !conditionSetMatches(set, explicit) {
			continue
		}
		var implied []ConditionValue
		for _, item := range set.Items {
			if _, present := explicit[item.Condition]; !present && item.FixedValue != nil {
				used[item.Condition] = true
				implied = append(implied, ConditionValue{Condition: item.Condition, Value: *item.FixedValue})
			}
		}
		alternatives = append(alternatives, "{"+conditionKey(implied)+"}")
	}
	slices.Sort(alternatives)
	return slices.Compact(alternatives)
}
