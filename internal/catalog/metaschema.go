package catalog

import (
	"slices"

	"github.com/billydos/components-catalog/internal/domain"
)

// ApplyCatalog применяет каталог in поверх снимка base и валидирует
// метасхему результата (план работ 2.4). Применение — upsert по коду
// (docs/plan/02-database.md §5.4): вставка новой строки либо обновление полей
// существующей; enum-значения, наборы условий и применимость к классам
// замещаются целиком; незаданные (нулевые) sort_order и пустые градации
// priority существующих строк сохраняются из снимка (FillDefaults); удаление
// строк каталога входом не поддерживается — только деактивация
// (is_active = 0). При пустом списке Problem результат пригоден к записи;
// непустой — вход отвергается целиком (частичное применение запрещено):
// проблемы самопроверки входа исключают и перенос строк в снимок, и проверку
// метасхемы — вердикт (непустой список проблем) от этого не меняется.
// base = nil означает пустой каталог (сидирование). Хранимые названия
// строк входа замещаются слитым набором (D14): группы снимка, перекрытые
// группами входа.
func ApplyCatalog(base *Snapshot, in Input) (*Snapshot, []Problem) {
	out := base.Clone()
	in, issues := ResolveEdits(base, in)
	if len(issues) > 0 {
		return out, issues
	}
	probs := validateInputSelf(in)
	probs = append(probs, validateNames(in)...)
	if len(probs) > 0 {
		return out, probs
	}
	in = FillDefaults(base, in)
	applyInput(out, in)
	applyNames(out, in)
	probs = validateMetaschema(base, out)
	if len(probs) == 0 {
		// Сначала сообщаем об ошибках самой строки, затем проверяем смену типа.
		probs = validateTypeChanges(base, in)
	}
	return out, probs
}

// metaProblem — проблема метасхемы: ошибка импорта каталога.
func metaProblem(id domain.MsgID, a ...any) Problem {
	return Problemf(domain.CodeInvalidImportFile, id, a...)
}

// validateInputSelf — внутренняя согласованность входа: непустые и
// уникальные коды в каждом разделе, отсутствие повторов в подсписках
// строки (условия одного набора, номера наборов условий, enum-значения,
// классы применимости — батч-вставки каталога пишут строки с уникальными
// ключами, провалидированное обязано совпадать с записанным), свобода
// секции класса от коллизий с ключами корня формата наполнения,
// известность правил, допустимость литеральных перечислений (типы
// значений, режимы условий).
func validateInputSelf(in Input) []Problem {
	var probs []Problem
	probs = append(probs, checkCodes("kinds", in.Kinds, func(r KindDef) string { return string(r.Code) })...)
	probs = append(probs, checkCodes("designation_systems", in.Systems, func(r SystemDef) string { return string(r.Code) })...)
	probs = append(probs, checkPairCodes("designation_system_kinds", in.SystemKinds,
		func(r SystemKindRef) string { return string(r.System) + "+" + string(r.Kind) })...)
	probs = append(probs, checkCodes("units", in.Units, func(r UnitDef) string { return r.Code })...)
	probs = append(probs, checkCodes("categories", in.Categories, func(r CategoryDef) string { return r.Code })...)
	probs = append(probs, checkCodes("source_types", in.SourceTypes, func(r SourceTypeDef) string { return r.Code })...)
	probs = append(probs, checkCodes("conditions", in.Conditions, func(r ConditionDef) string { return r.Code })...)
	probs = append(probs, checkCodes("parameter_groups", in.Groups, func(r GroupDef) string { return r.Code })...)
	probs = append(probs, checkCodes("parameters", in.Parameters, func(r ParameterDef) string { return r.Code })...)
	probs = append(probs, checkCodes("attributes", in.Attributes, func(r AttributeDef) string { return r.Code })...)
	probs = append(probs, checkCodes("validation_rules", in.Rules, func(r RuleDef) string { return r.Code })...)
	probs = append(probs, checkPairCodes("kind_validation_rules", in.KindRules,
		func(r KindRuleRef) string { return string(r.Kind) + "+" + r.Rule })...)

	for _, r := range in.Kinds {
		if r.Code == "" {
			continue
		}
		if RootSectionReserved(KindSection(r.Code)) {
			probs = append(probs, metaProblem(domain.MsgMetaKindSectionReserved,
				string(r.Code), KindSection(r.Code)))
		}
	}
	for _, r := range in.Rules {
		if r.Code == "" {
			continue
		}
		if _, ok := RuleByCode(r.Code); !ok {
			probs = append(probs, metaProblem(domain.MsgMetaRuleUnknownSection, r.Code))
		}
	}
	for i := range in.Parameters {
		p := &in.Parameters[i]
		if p.Code == "" {
			continue
		}
		if !p.ValueType.Valid() {
			probs = append(probs, metaProblem(domain.MsgMetaParamValueType, p.Code, string(p.ValueType)))
		}
		if p.Priority != "" && !p.Priority.Valid() {
			probs = append(probs, metaProblem(domain.MsgMetaParamPriorityUnknown, p.Code, string(p.Priority)))
		}
		if p.ValidationRule != "" {
			if _, ok := RuleByCode(p.ValidationRule); !ok {
				probs = append(probs, metaProblem(domain.MsgMetaParamRuleUnknown, p.Code, p.ValidationRule))
			}
		}
		if v, dup := firstDup(p.EnumValues); dup {
			probs = append(probs, metaProblem(domain.MsgMetaParamEnumDup, p.Code, v))
		}
		if k, dup := firstDup(p.Kinds); dup {
			probs = append(probs, metaProblem(domain.MsgMetaParamKindDup, p.Code, string(k)))
		}
		seenNo := make(map[int]bool, len(p.ConditionSets))
		for j := range p.ConditionSets {
			set := &p.ConditionSets[j]
			if seenNo[set.No] {
				probs = append(probs, metaProblem(domain.MsgMetaCondSetNumberDup, p.Code, set.No))
			}
			seenNo[set.No] = true
			seen := make(map[string]bool, len(set.Items))
			for _, it := range set.Items {
				if !it.Mode.Valid() {
					probs = append(probs, metaProblem(domain.MsgMetaCondModeUnknown,
						p.Code, set.No, string(it.Mode)))
				}
				if seen[it.Condition] {
					probs = append(probs, metaProblem(domain.MsgMetaCondSetDup,
						p.Code, set.No, it.Condition))
				}
				seen[it.Condition] = true
			}
		}
	}
	for i := range in.Attributes {
		a := &in.Attributes[i]
		if a.Code == "" {
			continue
		}
		if !a.Type.Valid() {
			probs = append(probs, metaProblem(domain.MsgMetaAttrValueType, a.Code, string(a.Type)))
		}
		if a.ValidationRule != "" {
			if _, ok := RuleByCode(a.ValidationRule); !ok {
				probs = append(probs, metaProblem(domain.MsgMetaAttrRuleUnknown, a.Code, a.ValidationRule))
			}
		}
		if v, dup := firstDup(a.EnumValues); dup {
			probs = append(probs, metaProblem(domain.MsgMetaAttrEnumDup, a.Code, v))
		}
		if k, dup := firstDup(a.Kinds); dup {
			probs = append(probs, metaProblem(domain.MsgMetaAttrKindDup, a.Code, string(k)))
		}
	}
	return probs
}

func checkCodes[T any](section string, rows []T, code func(T) string) []Problem {
	var probs []Problem
	seen := make(map[string]bool, len(rows))
	for _, r := range rows {
		c := code(r)
		if c == "" {
			probs = append(probs, metaProblem(domain.MsgMetaSectionNoCode, section))
			continue
		}
		if seen[c] {
			probs = append(probs, metaProblem(domain.MsgMetaSectionDupCode, section, c))
		}
		seen[c] = true
	}
	return probs
}

// checkPairCodes — контроль уникальности составных ключей
// (система+класс, семейство+класс, класс+правило).
func checkPairCodes[T any](section string, rows []T, key func(T) string) []Problem {
	return checkCodes(section, rows, key)
}

// firstDup — первый повторившийся элемент среза; false — повторов нет.
func firstDup[T comparable](rows []T) (T, bool) {
	seen := make(map[T]bool, len(rows))
	for _, v := range rows {
		if seen[v] {
			return v, true
		}
		seen[v] = true
	}
	var zero T
	return zero, false
}

// kindRuleKey — составной ключ привязки правила к классу
// (kind_validation_rules).
type kindRuleKey struct {
	kind domain.Kind
	rule string
}

// indexRows строит индекс «ключ → позиция строки» (при повторах ключа
// в снимке побеждает первое вхождение — как линейный поиск). Индексы
// применяются к строкам входа вместо линейного поиска на каждую строку:
// применение растёт как O(строк входа + снимок), а не O(строк×снимок).
func indexRows[K comparable, V any](rows []V, key func(V) K) map[K]int {
	idx := make(map[K]int, len(rows))
	for i := range rows {
		if _, ok := idx[key(rows[i])]; !ok {
			idx[key(rows[i])] = i
		}
	}
	return idx
}

// FillDefaults возвращает вход, в котором незаданные значения строк каталога
// (нулевой sort_order, пустая градация priority у parameters) с кодом, уже
// существующим в снимке base (parameter_groups, parameters, attributes),
// заполнены значениями снимка. Экспорт опускает нулевой sort_order и пустую
// градацию, поэтому «не задано» во входе — не «первая позиция» и не
// «secondary», а «сохранить действующее»: краткая строка расширения не
// сбивает порядок и градацию действующих строк каталога. То же — для
// хранимых названий (D14): группы названий строки без ключа во входе
// переписываются из снимка. Явно заданные значения и новые строки не
// затрагиваются; вход не мутируется — копируются только изменённые срезы.
func FillDefaults(base *Snapshot, in Input) Input {
	if len(in.Groups) > 0 {
		groups := append([]GroupDef(nil), in.Groups...)
		for i := range groups {
			if groups[i].SortOrder == 0 {
				if cur, ok := base.Group(groups[i].Code); ok {
					groups[i].SortOrder = cur.SortOrder
				}
			}
		}
		in.Groups = groups
	}
	if len(in.Parameters) > 0 {
		parameters := append([]ParameterDef(nil), in.Parameters...)
		for i := range parameters {
			if parameters[i].SortOrder == 0 || parameters[i].Priority == "" {
				if cur, ok := base.Parameter(parameters[i].Code); ok {
					if parameters[i].SortOrder == 0 {
						parameters[i].SortOrder = cur.SortOrder
					}
					if parameters[i].Priority == "" {
						parameters[i].Priority = cur.Priority
					}
				}
			}
		}
		in.Parameters = parameters
	}
	if len(in.Attributes) > 0 {
		attributes := append([]AttributeDef(nil), in.Attributes...)
		for i := range attributes {
			if attributes[i].SortOrder == 0 {
				if cur, ok := base.Attribute(attributes[i].Code); ok {
					attributes[i].SortOrder = cur.SortOrder
				}
			}
		}
		in.Attributes = attributes
	}
	return fillNameDefaults(base, in)
}

// applyInput — перенос строк входа в снимок (upsert по коду; при дубликатах
// в одном входе побеждает последняя строка — вход уже отвергнут проверкой).
// Вызывается только при пустом списке проблем validateInputSelf: дубликатов
// ключей во входе нет, поэтому индексы снимка, построенные до применения,
// эквивалентны поиску по текущему состоянию среза на каждом шаге.
func applyInput(out *Snapshot, in Input) {
	kinds := indexRows(out.Kinds, func(r KindDef) domain.Kind { return r.Code })
	systems := indexRows(out.Systems, func(r SystemDef) domain.System { return r.Code })
	sysKinds := indexRows(out.SystemKinds, func(r SystemKindRef) systemKindKey {
		return systemKindKey{system: r.System, kind: r.Kind}
	})
	units := indexRows(out.Units, func(r UnitDef) string { return r.Code })
	categories := indexRows(out.Categories, func(r CategoryDef) string { return r.Code })
	sourceTypes := indexRows(out.SourceTypes, func(r SourceTypeDef) string { return r.Code })
	conditions := indexRows(out.Conditions, func(r ConditionDef) string { return r.Code })
	groups := indexRows(out.Groups, func(r GroupDef) string { return r.Code })
	parameters := indexRows(out.Parameters, func(r ParameterDef) string { return r.Code })
	attributes := indexRows(out.Attributes, func(r AttributeDef) string { return r.Code })
	rules := indexRows(out.Rules, func(r RuleDef) string { return r.Code })
	kindRules := indexRows(out.KindRules, func(r KindRuleRef) kindRuleKey {
		return kindRuleKey{kind: r.Kind, rule: r.Rule}
	})

	for _, r := range in.Kinds {
		if i, ok := kinds[r.Code]; ok {
			out.Kinds[i] = r
		} else {
			out.Kinds = append(out.Kinds, r)
		}
	}
	for _, r := range in.Systems {
		if i, ok := systems[r.Code]; ok {
			out.Systems[i] = r
		} else {
			out.Systems = append(out.Systems, r)
		}
	}
	// Привязки систем и правил к классам — только добавление: убрать
	// существующую привязку импортом каталога нельзя (в отличие от
	// применимости параметров и атрибутов к классам — те замещаются
	// целиком по строке параметра/атрибута).
	for _, r := range in.SystemKinds {
		if _, ok := sysKinds[systemKindKey{system: r.System, kind: r.Kind}]; !ok {
			out.SystemKinds = append(out.SystemKinds, r)
		}
	}
	for _, r := range in.Units {
		if i, ok := units[r.Code]; ok {
			out.Units[i] = r
		} else {
			out.Units = append(out.Units, r)
		}
	}
	for _, r := range in.Categories {
		if i, ok := categories[r.Code]; ok {
			out.Categories[i] = r
		} else {
			out.Categories = append(out.Categories, r)
		}
	}
	for _, r := range in.SourceTypes {
		if i, ok := sourceTypes[r.Code]; ok {
			out.SourceTypes[i] = r
		} else {
			out.SourceTypes = append(out.SourceTypes, r)
		}
	}
	for _, r := range in.Conditions {
		if i, ok := conditions[r.Code]; ok {
			out.Conditions[i] = r
		} else {
			out.Conditions = append(out.Conditions, r)
		}
	}
	for _, r := range in.Groups {
		if i, ok := groups[r.Code]; ok {
			out.Groups[i] = r
		} else {
			out.Groups = append(out.Groups, r)
		}
	}
	for _, r := range in.Parameters {
		if i, ok := parameters[r.Code]; ok {
			out.Parameters[i] = r
		} else {
			out.Parameters = append(out.Parameters, r)
		}
	}
	for _, r := range in.Attributes {
		if i, ok := attributes[r.Code]; ok {
			out.Attributes[i] = r
		} else {
			out.Attributes = append(out.Attributes, r)
		}
	}
	for _, r := range in.Rules {
		if i, ok := rules[r.Code]; ok {
			out.Rules[i] = r
		} else {
			out.Rules = append(out.Rules, r)
		}
	}
	// Привязка правила к классу — только добавление (убрать существующую
	// привязку импортом каталога нельзя).
	for _, r := range in.KindRules {
		if _, ok := kindRules[kindRuleKey{kind: r.Kind, rule: r.Rule}]; !ok {
			out.KindRules = append(out.KindRules, r)
		}
	}
}

// validateMetaschema — валидация целостности определений каталога
// (docs/plan/03-data-model.md §12): ссылки (единицы/условия/группы/правила/
// классы) существуют, enum непуст для enum-типа, text/enum без единиц,
// наборы условий непусты и корректны, потолок положителен, порядок
// неотрицателен, правило подходит уровню привязки, коды условий и имена
// секций групп не совпадают с зарезервированными ключами формата
// наполнения.
func validateMetaschema(base, out *Snapshot) []Problem {
	var probs []Problem
	// Владельцы имён секций групп (контроль дублей одним проходом).
	sectionOwners := make(map[string]string, len(out.Groups))
	for i := range out.Kinds {
		r := &out.Kinds[i]
		if r.Code == "" {
			probs = append(probs, metaProblem(domain.MsgMetaSectionNoCode, "kinds"))
		}
	}
	for i := range out.Systems {
		r := &out.Systems[i]
		if r.Code == "" {
			probs = append(probs, metaProblem(domain.MsgMetaSectionNoCode, "designation_systems"))
		}
	}
	for i := range out.SystemKinds {
		r := &out.SystemKinds[i]
		if _, ok := out.System(r.System); !ok {
			probs = append(probs, metaProblem(domain.MsgMetaSystemRefMissing, string(r.System)))
		}
		if _, ok := out.Kind(r.Kind); !ok {
			probs = append(probs, metaProblem(domain.MsgMetaSystemKindMissing, string(r.Kind)))
		}
	}
	for i := range out.Units {
		r := &out.Units[i]
		if r.Code == "" {
			probs = append(probs, metaProblem(domain.MsgMetaSectionNoCode, "units"))
		}
	}
	for i := range out.Categories {
		r := &out.Categories[i]
		if r.Code == "" {
			probs = append(probs, metaProblem(domain.MsgMetaSectionNoCode, "categories"))
		}
	}
	for i := range out.SourceTypes {
		r := &out.SourceTypes[i]
		if r.Code == "" {
			probs = append(probs, metaProblem(domain.MsgMetaSectionNoCode, "source_types"))
		}
	}
	for i := range out.Conditions {
		r := &out.Conditions[i]
		if r.Code == "" {
			probs = append(probs, metaProblem(domain.MsgMetaSectionNoCode, "conditions"))
			continue
		}
		if ValueKeyReserved(r.Code) {
			probs = append(probs, metaProblem(domain.MsgMetaCondCodeReserved, r.Code))
		}
		if r.Unit != "" {
			if _, ok := out.Unit(r.Unit); !ok {
				probs = append(probs, metaProblem(domain.MsgMetaCondUnitMissing, r.Code, r.Unit))
			}
		}
	}
	for i := range out.Groups {
		r := &out.Groups[i]
		if r.Code == "" {
			probs = append(probs, metaProblem(domain.MsgMetaSectionNoCode, "parameter_groups"))
			continue
		}
		if r.SectionName == "" {
			probs = append(probs, metaProblem(domain.MsgMetaGroupNoSection, r.Code))
		}
		if reservedSectionName(out.Kinds, r.SectionName) || out.newEditCollision(base, *r) {
			probs = append(probs, metaProblem(domain.MsgMetaGroupSectionReserved, r.Code, r.SectionName))
		}
		if r.SortOrder < 0 {
			probs = append(probs, metaProblem(domain.MsgMetaGroupSortNegative, r.Code))
		}
		if seen, ok := sectionOwners[r.SectionName]; ok {
			probs = append(probs, metaProblem(domain.MsgMetaGroupSectionDup,
				r.Code, r.SectionName, seen))
		} else {
			sectionOwners[r.SectionName] = r.Code
		}
	}
	for i := range out.Rules {
		r := &out.Rules[i]
		if r.Code == "" {
			probs = append(probs, metaProblem(domain.MsgMetaSectionNoCode, "validation_rules"))
			continue
		}
		if _, ok := RuleByCode(r.Code); !ok {
			probs = append(probs, metaProblem(domain.MsgMetaRuleUnknown, r.Code))
		}
	}
	for i := range out.KindRules {
		r := &out.KindRules[i]
		if _, ok := out.Kind(r.Kind); !ok {
			probs = append(probs, metaProblem(domain.MsgMetaKindRuleKindMissing, string(r.Kind)))
		}
		reg, known := RuleByCode(r.Rule)
		if !known {
			probs = append(probs, metaProblem(domain.MsgMetaKindRuleUnknown, string(r.Kind), r.Rule))
			continue
		}
		if !slices.ContainsFunc(out.Rules, func(row RuleDef) bool { return row.Code == r.Rule }) {
			probs = append(probs, metaProblem(domain.MsgMetaKindRuleRowMissing, string(r.Kind), r.Rule))
		}
		if _, is := reg.(DeviceRule); !is {
			probs = append(probs, metaProblem(domain.MsgMetaKindRuleNotDevice, string(r.Kind), r.Rule))
		}
	}
	for i := range out.Parameters {
		p := &out.Parameters[i]
		if p.Code == "" {
			probs = append(probs, metaProblem(domain.MsgMetaSectionNoCode, "parameters"))
			continue
		}
		if _, ok := out.Group(p.Group); !ok {
			probs = append(probs, metaProblem(domain.MsgMetaParamGroupMissing, p.Code, p.Group))
		}
		if p.Unit != "" {
			if _, ok := out.Unit(p.Unit); !ok {
				probs = append(probs, metaProblem(domain.MsgMetaParamUnitMissing, p.Code, p.Unit))
			}
		}
		if !p.ValueType.Valid() {
			probs = append(probs, metaProblem(domain.MsgMetaParamValueType, p.Code, string(p.ValueType)))
		} else {
			if (p.ValueType == ValueText || p.ValueType == ValueEnum) && p.Unit != "" {
				probs = append(probs, metaProblem(domain.MsgMetaParamUnitForbidden, p.Code, string(p.ValueType)))
			}
			if p.ValueType == ValueEnum && len(p.EnumValues) == 0 {
				probs = append(probs, metaProblem(domain.MsgMetaParamEnumRequired, p.Code))
			}
			if p.ValueType != ValueEnum && len(p.EnumValues) > 0 {
				probs = append(probs, metaProblem(domain.MsgMetaParamEnumOnly, p.Code))
			}
		}
		if p.Priority != "" && !p.Priority.Valid() {
			probs = append(probs, metaProblem(domain.MsgMetaParamPriorityUnknown, p.Code, string(p.Priority)))
		}
		if p.Ceiling != nil {
			if !finite(*p.Ceiling) {
				probs = append(probs, metaProblem(domain.MsgMetaParamCeilingFinite, p.Code))
			} else if *p.Ceiling <= 0 {
				probs = append(probs, metaProblem(domain.MsgMetaParamCeiling, p.Code))
			}
		}
		if p.SortOrder < 0 {
			probs = append(probs, metaProblem(domain.MsgMetaParamSortNegative, p.Code))
		}
		for _, k := range p.Kinds {
			if _, ok := out.Kind(k); !ok {
				probs = append(probs, metaProblem(domain.MsgMetaParamKindMissing, p.Code, string(k)))
			}
		}
		if p.ValidationRule != "" {
			if !slices.ContainsFunc(out.Rules, func(row RuleDef) bool { return row.Code == p.ValidationRule }) {
				probs = append(probs, metaProblem(domain.MsgMetaParamRuleRowMissing, p.Code, p.ValidationRule))
			}
			if reg, ok := RuleByCode(p.ValidationRule); ok {
				if _, is := reg.(ParameterRule); !is {
					probs = append(probs, metaProblem(domain.MsgMetaParamRuleWrongLevel, p.Code, p.ValidationRule))
				}
			}
		}
		for j := range p.ConditionSets {
			set := &p.ConditionSets[j]
			if len(set.Items) == 0 {
				probs = append(probs, metaProblem(domain.MsgMetaCondSetEmpty, p.Code, set.No))
				continue
			}
			for _, it := range set.Items {
				if _, ok := out.Condition(it.Condition); !ok {
					probs = append(probs, metaProblem(domain.MsgMetaCondMissing, p.Code, set.No, it.Condition))
				}
				if it.FixedValue != nil && it.Mode != ModeRequired {
					probs = append(probs, metaProblem(domain.MsgMetaCondFixedOptional, p.Code, set.No, it.Condition))
				}
				if it.FixedValue != nil && !finite(*it.FixedValue) {
					probs = append(probs, metaProblem(domain.MsgMetaCondFixedFinite, p.Code, set.No, it.Condition))
				}
			}
		}
	}
	for i := range out.Attributes {
		a := &out.Attributes[i]
		if a.Code == "" {
			probs = append(probs, metaProblem(domain.MsgMetaSectionNoCode, "attributes"))
			continue
		}
		if a.Unit != "" {
			if _, ok := out.Unit(a.Unit); !ok {
				probs = append(probs, metaProblem(domain.MsgMetaAttrUnitMissing, a.Code, a.Unit))
			}
		}
		if !a.Type.Valid() {
			probs = append(probs, metaProblem(domain.MsgMetaAttrValueType, a.Code, string(a.Type)))
		} else {
			if (a.Type.Localizable() || a.Type == AttrText || a.Type == AttrTextList ||
				a.Type == AttrEnum) && a.Unit != "" {
				probs = append(probs, metaProblem(domain.MsgMetaAttrUnitForbidden, a.Code, string(a.Type)))
			}
			if a.Type == AttrEnum && len(a.EnumValues) == 0 {
				probs = append(probs, metaProblem(domain.MsgMetaAttrEnumRequired, a.Code))
			}
			if a.Type != AttrEnum && len(a.EnumValues) > 0 {
				probs = append(probs, metaProblem(domain.MsgMetaAttrEnumOnly, a.Code))
			}
		}
		if a.SortOrder < 0 {
			probs = append(probs, metaProblem(domain.MsgMetaAttrSortNegative, a.Code))
		}
		for _, k := range a.Kinds {
			if _, ok := out.Kind(k); !ok {
				probs = append(probs, metaProblem(domain.MsgMetaAttrKindMissing, a.Code, string(k)))
			}
		}
		if a.ValidationRule != "" {
			if !slices.ContainsFunc(out.Rules, func(row RuleDef) bool { return row.Code == a.ValidationRule }) {
				probs = append(probs, metaProblem(domain.MsgMetaAttrRuleRowMissing, a.Code, a.ValidationRule))
			}
			if reg, ok := RuleByCode(a.ValidationRule); ok {
				if _, is := reg.(AttributeRule); !is {
					probs = append(probs, metaProblem(domain.MsgMetaAttrRuleWrongLevel, a.Code, a.ValidationRule))
				}
			}
		}
	}
	return probs
}
