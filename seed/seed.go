// Package seed — стартовые сиды каталога (docs/plan/03-data-model.md §3–§11):
// единицы, условия, группы параметров, именованные правила, системы
// обозначений и применимость к классам, параметры и атрибуты пяти
// классов с применимостью (parameter_kinds/attribute_kinds — D7).
// Применяются при EnsureCreated на пустую базу
// (docs/plan/02-database.md §5); состав синхронизирован с реестрами internal/
// domain и реестром правил internal/catalog пин-тестами (seed/seed_test.go).
package seed

import (
	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

// Catalog возвращает стартовый каталог целиком (одним применением
// поверх пустого снимка — ApplyCatalog(nil, seed.Catalog())).
func Catalog() catalog.Input {
	kinds := make([]catalog.KindDef, 0, len(domain.Kinds()))
	for _, k := range domain.Kinds() {
		kinds = append(kinds, catalog.KindDef{Code: k})
	}

	systems := make([]catalog.SystemDef, 0, len(domain.Systems()))
	for _, s := range domain.Systems() {
		systems = append(systems, catalog.SystemDef{Code: s})
	}

	systemKinds := make([]catalog.SystemKindRef, 0, 16)
	for _, s := range domain.Systems() {
		for _, k := range domain.Kinds() {
			if domain.SystemAppliesToKind(s, k) {
				systemKinds = append(systemKinds, catalog.SystemKindRef{System: s, Kind: k})
			}
		}
	}

	rules := make([]catalog.RuleDef, 0, 8)
	for _, r := range catalog.Rules() {
		rules = append(rules, catalog.RuleDef{Code: r.Code()})
	}

	return catalog.Input{
		Kinds:       kinds,
		Systems:     systems,
		SystemKinds: systemKinds,
		Units:       units(),
		Categories:  categories(),
		SourceTypes: sourceTypes(),
		Conditions:  conditions(),
		Groups:      groups(),
		Parameters:  parameters(),
		Attributes:  attributes(),
		Rules:       rules,
		KindRules:   kindRules(),
		Names:       enumNames(),
	}
}

// enumNames — названия enum-значений сидовых атрибутов по языкам (D14:
// названия enum-значений — только данными, в бандлы не попадают): значения-
// нотации (контактные группы IEC, буквы ГОСТ) получают читаемое название,
// код остаётся каноническим значением. Полнота по реестру языков —
// пин-тестом (seed/seed_test.go).
func enumNames() map[catalog.NameKey]catalog.Localized {
	names := map[string]map[string][2]string{
		"relayType": {
			"electromagnetic": {"electromagnetic", "электромагнитное"},
			"polarized":       {"polarized", "поляризованное"},
			"reed":            {"reed", "герконовое"},
			"solid_state":     {"solid state", "твердотельное"},
			"latching":        {"latching", "с фиксацией"},
		},
		"shaftEnd": {
			"slotted":  {"slotted", "под шлиц"},
			"flatted":  {"flatted", "под лыску"},
			"plain":    {"plain", "гладкий"},
			"threaded": {"threaded", "резьбовой"},
		},
		"functionalChar": {
			"А":               {"linear", "линейная"},
			"Б":               {"non-linear, close to logarithmic", "нелинейная, близкая к логарифмической"},
			"В":               {"non-linear, close to inverse logarithmic", "нелинейная, близкая к обратной логарифмической"},
			"linear":          {"linear", "линейная"},
			"logarithmic":     {"logarithmic", "логарифмическая"},
			"antilogarithmic": {"inverse logarithmic", "обратная логарифмическая"},
		},
		"contactForm": {
			"1З": {"1 make (NO)", "1 замыкающий"},
			"1Р": {"1 break (NC)", "1 размыкающий"},
			"1П": {"1 changeover", "1 переключающий"},
			"2З": {"2 make (NO)", "2 замыкающих"},
			"2Р": {"2 break (NC)", "2 размыкающих"},
			"2П": {"2 changeover", "2 переключающих"},
			"3П": {"3 changeover", "3 переключающих"},
			"4П": {"4 changeover", "4 переключающих"},
			"1A": {"1 make (NO)", "1 замыкающий"},
			"1B": {"1 break (NC)", "1 размыкающий"},
			"1C": {"1 changeover", "1 переключающий"},
			"2A": {"2 make (NO)", "2 замыкающих"},
			"2B": {"2 break (NC)", "2 размыкающих"},
			"2C": {"2 changeover", "2 переключающих"},
			"3C": {"3 changeover", "3 переключающих"},
			"4C": {"4 changeover", "4 переключающих"},
		},
	}
	out := make(map[catalog.NameKey]catalog.Localized, len(names))
	for attr, values := range names {
		for value, pair := range values {
			out[catalog.NameKey{
				Entity: catalog.NameAttributes, Code: attr, Value: value, Field: catalog.NameField,
			}] = catalog.Localized{"en": pair[0], "ru": pair[1]}
		}
	}
	return out
}

// units — канонический справочник единиц (docs/plan/03-data-model.md §3).
// Коды — латиница, locale-neutral (D9); названия и символы по локалям —
// бандлы internal/i18n. Производные единицы отображения (мкФ, МОм, кГц) не
// хранятся — их форматирует слой вывода.
func units() []catalog.UnitDef {
	codes := []string{
		"V", "mV", "uV", "mA", "uA", "nA", "A",
		"Hz", "dB", "pct", "W", "mW", "var",
		"ohm", "mA_per_V", "uS", "pF", "fC", "uH", "ps", "ns", "us", "ms", "s",
		"degC", "degC_per_W", "ppm_per_degC", "pct_per_degC",
		"uV_per_degC", "nA_per_degC", "nV_per_sqrtHz",
		"g", "mm", "nm", "mcd",
		"deg", "h", "mN_m", "yr", "V_per_us",
	}
	out := make([]catalog.UnitDef, 0, len(codes))
	for _, c := range codes {
		out = append(out, catalog.UnitDef{Code: c})
	}
	return out
}

// categories — стартовый словарь категорий (поле классификации category:
// применение/характеристика прибора, ортогональная подклассу — функции
// перехода). Коды — латиница (D9); названия — бандлы internal/i18n
// (category.<код>), расширения каталога данными без записи в бандле
// отображаются кодом.
func categories() []catalog.CategoryDef {
	codes := []string{
		"general_purpose", "power", "high_voltage", "switching", "pulse",
		"rf", "audio", "lownoise", "fast", "precision", "composite",
		"emi_suppression",
	}
	out := make([]catalog.CategoryDef, 0, len(codes))
	for _, c := range codes {
		out = append(out, catalog.CategoryDef{Code: c})
	}
	return out
}

// sourceTypes — стартовый словарь типов источников данных записи
// (план 03 §13, D13). Коды — латиница (D9); названия — бандлы
// internal/i18n (sourcetype.<код>), расширения каталога данными без
// записи в бандле отображаются кодом.
func sourceTypes() []catalog.SourceTypeDef {
	codes := []string{
		"book", "handbook", "journal", "standard", "spec", "datasheet", "web",
	}
	out := make([]catalog.SourceTypeDef, 0, len(codes))
	for _, c := range codes {
		out = append(out, catalog.SourceTypeDef{Code: c})
	}
	return out
}

// conditions — стартовый набор условий измерения (docs/plan/03-data-model.md
// §4): положительные, кроме temp и Vgs (AllowNegative).
func conditions() []catalog.ConditionDef {
	return []catalog.ConditionDef{
		{Code: "Vce", Unit: "V"},
		{Code: "Vcb", Unit: "V"},
		{Code: "Veb", Unit: "V"},
		{Code: "Ic", Unit: "mA"},
		{Code: "Ie", Unit: "mA"},
		{Code: "Ib", Unit: "mA"},
		{Code: "Vds", Unit: "V"},
		{Code: "Vgs", Unit: "V", AllowNegative: true},
		{Code: "Id", Unit: "mA"},
		// Сборки и однопереходные (part4): напряжение между коллекторами
		// двух транзисторов сборки и межбазовое напряжение.
		{Code: "Vc1c2", Unit: "V"},
		{Code: "Vbb", Unit: "V"},
		{Code: "Vr", Unit: "V"},
		{Code: "Vf", Unit: "V"},
		{Code: "If", Unit: "mA"},
		{Code: "Iz", Unit: "mA"},
		{Code: "Vnom", Unit: "V"},
		{Code: "Rg", Unit: "ohm"},
		{Code: "Rbe", Unit: "ohm"},
		{Code: "Rload", Unit: "ohm"},
		{Code: "freq", Unit: "Hz"},
		{Code: "pulse_duration", Unit: "us"},
		{Code: "temp", Unit: "degC", AllowNegative: true},
	}
}

// groups — группы параметров: секции файла наполнения и REST
// (docs/plan/03-data-model.md §5).
func groups() []catalog.GroupDef {
	return []catalog.GroupDef{
		{Code: "electrical", SectionName: "parameters", SortOrder: 10},
		{Code: "limiting", SectionName: "ratings", SortOrder: 20},
		{Code: "dimensional", SectionName: "dimensions", SortOrder: 30},
	}
}

// kindRules — привязка именованных правил к классам записей
// (docs/plan/03-data-model.md §11).
func kindRules() []catalog.KindRuleRef {
	return []catalog.KindRuleRef{
		{Kind: domain.KindCapacitor, Rule: catalog.RuleCapVariantMatrix},
		{Kind: domain.KindRelay, Rule: catalog.RuleRelayVariantCoil},
		{Kind: domain.KindResistor, Rule: catalog.RuleResistorVariantPower},
	}
}

// Помощники построения строк каталога.

func req(code string) catalog.ConditionSetItem {
	return catalog.ConditionSetItem{Condition: code, Mode: catalog.ModeRequired}
}

func opt(code string) catalog.ConditionSetItem {
	return catalog.ConditionSetItem{Condition: code, Mode: catalog.ModeOptional}
}

func fixed(code string, value float64) catalog.ConditionSetItem {
	return catalog.ConditionSetItem{Condition: code, Mode: catalog.ModeRequired, FixedValue: &value}
}

func set(no int, items ...catalog.ConditionSetItem) catalog.ConditionSet {
	return catalog.ConditionSet{No: no, Items: items}
}

func ceiling(v float64) *float64 { return &v }

// parameters — стартовые каталоги параметров пяти классов
// (docs/plan/03-data-model.md §6; номенклатура — по терминологии НТД,
// выверка — docs/plan/07-r1-verification.md §9). Применимость вне разделов
// §6.2/§6.4/§6.6/§6.10–§6.11 — пустая (все классы, D7).
func parameters() []catalog.ParameterDef {
	tr := []domain.Kind{domain.KindTransistor}
	di := []domain.Kind{domain.KindDiode}
	re := []domain.Kind{domain.KindResistor}
	rl := []domain.Kind{domain.KindRelay}
	trDiReRl := []domain.Kind{domain.KindTransistor, domain.KindDiode, domain.KindResistor, domain.KindRelay}
	reCa := []domain.Kind{domain.KindResistor, domain.KindCapacitor}
	reCaRl := []domain.Kind{domain.KindResistor, domain.KindCapacitor, domain.KindRelay}
	trDiReCa := []domain.Kind{domain.KindTransistor, domain.KindDiode, domain.KindResistor, domain.KindCapacitor}
	ruleDims := catalog.RuleCapDimensionsForm

	return []catalog.ParameterDef{
		// Транзисторы — электрические параметры (§6.1); состав наборов
		// условий — схемы Uкэ+Iк, Uкб+Iэ, Uкэ+Iэ, Uкб+Iк, константа
		// Uкэ=0, температурные строки — опц. temp, модуль |h21э| — опц. freq.
		{Code: "hfe", Group: "electrical",
			ValueType: catalog.ValueLimits, Priority: catalog.PriorityPrimary, SortOrder: 10, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vce"), req("Ic"), opt("freq"), opt("temp")),
				set(2, req("Vcb"), req("Ie"), opt("freq"), opt("temp")),
				set(3, req("Vce"), req("Ie"), opt("freq"), opt("temp")),
				set(4, req("Vcb"), req("Ic"), opt("freq"), opt("temp")),
				set(5, fixed("Vce", 0), req("Ie"), opt("freq"), opt("temp")),
				set(6, fixed("Vce", 0), req("Ic"), opt("freq"), opt("temp")),
			}},
		{Code: "hfb", Group: "electrical",
			ValueType: catalog.ValueAtLeast, SortOrder: 20, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vcb"), req("Ie"))}},
		{Code: "fT", Group: "electrical", Unit: "Hz",
			ValueType: catalog.ValueLimits, Priority: catalog.PriorityPrimary, SortOrder: 30, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vce"), req("Ic")),
				set(2, req("Vcb"), req("Ie")),
				set(3, req("Vcb"), req("Ic")),
				set(4, req("Vce"), req("Ie")),
				// Строки без условий (2Т126, 2Т127, ГТ115, ГТ328: «не
				// более» — односторонняя норма того же кода).
				set(5, opt("Ic"), opt("Vce"), opt("Ie"), opt("Vcb")),
			}},
		{Code: "VceCutoff", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueLimits, SortOrder: 40, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Ic"), opt("temp")),
				set(2, req("Ie"), opt("temp")),
				set(3, req("Ib"), opt("temp")),
			}},
		{Code: "VceSat", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityPrimary, SortOrder: 50, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Ic"), opt("temp")),
				set(2, req("Ie"), opt("temp")),
			}},
		{Code: "VbeSat", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtMost, SortOrder: 60, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Ic"), opt("temp")),
				set(2, req("Ie"), opt("temp")),
			}},
		// Пороговое/отпирающее напряжение база—эмиттер («напряжение
		// отпирания» у 2Т318/КТ318, «напряжение отпускания» у КТ336);
		// limits — односторонние нормы и диапазон одним кодом (part4).
		{Code: "VbeTh", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueLimits, SortOrder: 70, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vcb"), req("Ie"), opt("temp")),
				set(2, req("Vce"), req("Ib"), opt("temp")),
				set(3, req("Ie"), opt("temp")),
				set(4, req("Ic"), opt("temp")),
			}},
		{Code: "Icbo", Group: "electrical", Unit: "uA",
			ValueType: catalog.ValueAtMost, SortOrder: 80, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vcb"), opt("temp"))}},
		{Code: "Iebo", Group: "electrical", Unit: "uA",
			ValueType: catalog.ValueAtMost, SortOrder: 90, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Veb"), opt("temp")),
				// Однопереходные: обратный ток эмиттера при межбазовом
				// напряжении вместо Veb (part4).
				set(2, req("Vbb"), opt("temp")),
			}},
		{Code: "Iceo", Group: "electrical", Unit: "uA",
			ValueType: catalog.ValueAtMost, SortOrder: 100, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vce"), opt("temp"))}},
		{Code: "Icer", Group: "electrical", Unit: "uA",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 110, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vce"), req("Rbe"))}},
		{Code: "h11", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueLimits, SortOrder: 120, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vce"), req("Ic"), opt("freq")),
				set(2, req("Vcb"), req("Ie"), opt("freq")),
				set(3, req("Vce"), req("Ie"), opt("freq")),
			}},
		// h22 — выходная полная проводимость в схеме с общей базой (h22б).
		{Code: "h22", Group: "electrical", Unit: "uS",
			ValueType: catalog.ValueAtMost, SortOrder: 130, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vcb"), req("Ie"), opt("freq")),
				set(2, req("Vcb"), req("Ic"), opt("freq")),
			}},
		{Code: "Cobo", Group: "electrical", Unit: "pF",
			ValueType: catalog.ValueAtMost, SortOrder: 140, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vcb")),
				set(2, fixed("Vcb", 0)),
			}},
		{Code: "Cibo", Group: "electrical", Unit: "pF",
			ValueType: catalog.ValueAtMost, SortOrder: 150, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Veb"), opt("temp")),
				set(2, fixed("Veb", 0), opt("temp")),
			}},
		{Code: "Tauc", Group: "electrical", Unit: "ps",
			ValueType: catalog.ValueAtMost, SortOrder: 160, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vcb"), req("Ie")),
				set(2, req("Vcb"), req("Ie"), opt("freq")),
				set(3, req("Vcb"), req("Ic")),
			}},
		{Code: "Ton", Group: "electrical", Unit: "ns",
			ValueType: catalog.ValueAtMost, SortOrder: 170, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ic"), req("Ib"))}},
		{Code: "Toff", Group: "electrical", Unit: "ns",
			ValueType: catalog.ValueAtMost, SortOrder: 180, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ic"), req("Ib"))}},
		// Время рассасывания (2Т205, 2Т301, 2Т312, 2Т314, 2Т317, 2Т333,
		// 2Т336, 2Т348, 2Т202, 1ТМ115, …).
		{Code: "ts", Group: "electrical", Unit: "ns",
			ValueType: catalog.ValueAtMost, SortOrder: 190, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Ic"), req("Ib")),
				set(2, req("Vcb"), req("Ic")),
			}},
		// Коэффициент шума — единственная величина с наборами схем и
		// биполярных (Vce/Vcb, Ic/Ie), и полевых (Vds+Vgs=0, Vds+Id).
		{Code: "NF", Group: "electrical", Unit: "dB",
			ValueType: catalog.ValueAtMost, SortOrder: 200, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vce"), req("Ic"), req("freq"), opt("Rg")),
				set(2, req("Vcb"), req("Ie"), req("freq"), opt("Rg")),
				set(3, req("Vce"), req("Ie"), req("freq"), opt("Rg")),
				set(4, req("Vcb"), req("Ic"), req("freq"), opt("Rg")),
				set(5, req("Vds"), fixed("Vgs", 0), req("freq"), opt("Rg")),
				set(6, req("Vds"), req("Id"), req("freq"), opt("Rg")),
			}},
		{Code: "Pout", Group: "electrical", Unit: "W",
			ValueType: catalog.ValueAtLeast, Priority: catalog.PriorityPrimary, SortOrder: 210, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("freq"), opt("Vce"), opt("Ic"))}},
		{Code: "Gp", Group: "electrical", Unit: "dB",
			ValueType: catalog.ValueAtLeast, SortOrder: 220, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("freq"), opt("Vce"), opt("Ic")),
				// Нормирование по Uкб (part4, вместо отдельного кода).
				set(2, req("Vcb"), req("freq"), opt("Ic")),
			}},
		{Code: "Eta", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtLeast, Ceiling: ceiling(100), SortOrder: 230, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("freq"), opt("Vce"), opt("Ic"))}},

		// Транзисторы — расширение part4 (справочник «Полупроводниковые
		// приборы. Транзисторы малой мощности», 1989): малосигнальные
		// h-величины, коммутационные и ключевые величины, однопереходные,
		// подобранные пары/сборки, СВЧ. Конфигурация схемы (ОБ/ОЭ) —
		// наборами условий, по образцу h11.
		{Code: "h12", Group: "electrical",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 711, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Ie"), req("Vcb"), opt("freq")),
				set(2, req("Ic"), req("Vce"), opt("freq")),
			}},
		// h22э — выходная проводимость схемы ОЭ; сидовый h22 — схемы ОБ.
		{Code: "h22e", Group: "electrical", Unit: "uS",
			ValueType: catalog.ValueAtMost, SortOrder: 716, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ic"), req("Vce"), opt("freq"))}},
		{Code: "Cce", Group: "electrical", Unit: "pF",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 721, Active: true, Kinds: tr},
		{Code: "Llead", Group: "electrical", Unit: "uH",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityTertiary, SortOrder: 726, Active: true, Kinds: tr},
		{Code: "fOpMax", Group: "electrical", Unit: "Hz",
			ValueType: catalog.ValueExact, SortOrder: 731, Active: true, Kinds: tr},
		{Code: "IeOpt", Group: "electrical", Unit: "mA",
			ValueType: catalog.ValueRange, SortOrder: 736, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vcb"), req("freq"))}},
		{Code: "GpAgc", Group: "electrical", Unit: "dB",
			ValueType: catalog.ValueAtLeast, SortOrder: 741, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vcb"), req("freq"))}},
		// Шумовое напряжение (интегральное); спектральная плотность —
		// VnDensity (полевые), коэффициент шума — NF.
		{Code: "Vn", Group: "electrical", Unit: "uV",
			ValueType: catalog.ValueAtMost, SortOrder: 746, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vds"), req("Id")),
				set(2, req("Vce"), req("Ic")),
			}},
		{Code: "tSettle", Group: "electrical", Unit: "ns",
			ValueType: catalog.ValueAtMost, SortOrder: 751, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ic"), req("Ib"))}},
		{Code: "tr", Group: "electrical", Unit: "ns",
			ValueType: catalog.ValueAtMost, SortOrder: 756, Active: true, Kinds: tr},
		{Code: "tf", Group: "electrical", Unit: "ns",
			ValueType: catalog.ValueAtMost, SortOrder: 761, Active: true, Kinds: tr},
		{Code: "td", Group: "electrical", Unit: "ns",
			ValueType: catalog.ValueAtMost, SortOrder: 766, Active: true, Kinds: tr},
		{Code: "RinPulse", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueRange, Priority: catalog.PriorityTertiary, SortOrder: 771, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vce"), req("Ic"))}},
		{Code: "linearity", Group: "electrical",
			ValueType: catalog.ValueRange, SortOrder: 776, Active: true, Kinds: tr},
		{Code: "VebForward", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtMost, SortOrder: 781, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ie"))}},
		{Code: "Rb", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtMost, SortOrder: 786, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, opt("Vcb"), opt("Ie"), opt("freq"))}},
		{Code: "Vbrceo", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtLeast, SortOrder: 791, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ic"))}},
		{Code: "Vbrebo", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtLeast, SortOrder: 796, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ie"))}},
		{Code: "VbrAvalanche", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtLeast, SortOrder: 801, Active: true, Kinds: tr},
		// Короткозамкнутая цепь база-эмиттер (JEDEC s), ср. Icer (r).
		{Code: "Ices", Group: "electrical", Unit: "uA",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 806, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vce"), opt("temp"))}},
		{Code: "Rcb", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtMost, SortOrder: 811, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vcb"), req("Ie"), opt("freq"))}},
		// Однопереходные транзисторы (η, межбазовые величины, токи
		// включения/выключения).
		{Code: "EtaUjt", Group: "electrical",
			ValueType: catalog.ValueLimits, Priority: catalog.PriorityPrimary, SortOrder: 816, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, opt("temp"))}},
		{Code: "fGen", Group: "electrical", Unit: "Hz",
			ValueType: catalog.ValueAtLeast, SortOrder: 821, Active: true, Kinds: tr},
		{Code: "Veb1Sat", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtMost, SortOrder: 826, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ie"), opt("temp"))}},
		{Code: "Ipeak", Group: "electrical", Unit: "uA",
			ValueType: catalog.ValueLimits, SortOrder: 831, Active: true, Kinds: tr},
		{Code: "Ivalley", Group: "electrical", Unit: "uA",
			ValueType: catalog.ValueLimits, SortOrder: 836, Active: true, Kinds: tr},
		{Code: "Rbb", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueRange, Priority: catalog.PriorityPrimary, SortOrder: 841, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, opt("temp"))}},
		{Code: "Imod", Group: "electrical", Unit: "mA",
			ValueType: catalog.ValueAtLeast, SortOrder: 846, Active: true, Kinds: tr},
		{Code: "TCRbb", Group: "electrical", Unit: "pct_per_degC",
			ValueType: catalog.ValueLimits, AllowNegative: true, Priority: catalog.PriorityTertiary, SortOrder: 851, Active: true, Kinds: tr},
		{Code: "tOnUjt", Group: "electrical", Unit: "ns",
			ValueType: catalog.ValueAtMost, SortOrder: 856, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, opt("temp"))}},
		// Ключевые (переключательные) транзисторы и монолитные структуры.
		{Code: "ROn", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtMost, SortOrder: 861, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Ic"), req("Ib"), opt("temp")),
				set(2, req("Ie"), req("Ib"), opt("temp")),
			}},
		{Code: "RonMismatch", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtMost, SortOrder: 866, Active: true, Kinds: tr},
		{Code: "tOnKey", Group: "electrical", Unit: "ns",
			ValueType: catalog.ValueAtMost, SortOrder: 871, Active: true, Kinds: tr},
		{Code: "tOffKey", Group: "electrical", Unit: "ns",
			ValueType: catalog.ValueAtMost, SortOrder: 876, Active: true, Kinds: tr},
		{Code: "VonKey", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtMost, SortOrder: 881, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ib"), opt("Ic"), opt("temp"))}},
		{Code: "IoffKey", Group: "electrical", Unit: "uA",
			ValueType: catalog.ValueAtMost, SortOrder: 886, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, opt("temp"))}},
		// Управляющие переходы монолитной структуры 2Т118/КТ118.
		{Code: "Vcontrol", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtMost, SortOrder: 891, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ib"), opt("temp"))}},
		// Подобранные пары и сборки: разности, отношения, температурные
		// уходы разностей.
		{Code: "hfeRatio", Group: "electrical",
			ValueType: catalog.ValueLimits, SortOrder: 896, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Ic"), req("Vce"), opt("temp")),
				set(2, req("Ie"), req("Vce"), opt("temp")),
				set(3, req("Ie"), req("Vcb"), opt("temp")),
				set(4, req("Ic"), req("Vcb"), opt("temp")),
			}},
		{Code: "VbeDiff", Group: "electrical", Unit: "mV",
			ValueType: catalog.ValueAtMost, SortOrder: 901, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Ic"), req("Vce"), opt("temp")),
				set(2, req("Ie"), req("Vce"), opt("temp")),
				set(3, req("Ic"), req("Vcb"), opt("temp")),
				set(4, req("Ie"), req("Vcb"), opt("temp")),
			}},
		{Code: "VcbDiff", Group: "electrical", Unit: "mV",
			ValueType: catalog.ValueAtMost, SortOrder: 906, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ic"), opt("temp"))}},
		{Code: "TCVbeDiff", Group: "electrical", Unit: "uV_per_degC",
			ValueType: catalog.ValueAtMost, AllowNegative: true, SortOrder: 911, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Ic"), req("Vce")),
				set(2, req("Ie"), req("Vcb")),
			}},
		{Code: "TCVcbDiff", Group: "electrical", Unit: "uV_per_degC",
			ValueType: catalog.ValueAtMost, AllowNegative: true, SortOrder: 916, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Ic"))}},
		{Code: "TCIbDiff", Group: "electrical", Unit: "nA_per_degC",
			ValueType: catalog.ValueAtMost, AllowNegative: true, SortOrder: 921, Active: true, Kinds: tr},
		{Code: "IccLeak", Group: "electrical", Unit: "nA",
			ValueType: catalog.ValueAtMost, SortOrder: 926, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vc1c2"), opt("temp"))}},
		// Порог сжатия усиления входной СВЧ-мощности.
		{Code: "PinOverloadMin", Group: "electrical", Unit: "mW",
			ValueType: catalog.ValueAtLeast, SortOrder: 931, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, opt("freq"), opt("temp"))}},

		// Диоды — электрические параметры (§6.3).
		{Code: "Vf", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityPrimary, SortOrder: 240, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("If"))}},
		{Code: "Ir", Group: "electrical", Unit: "uA",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityPrimary, SortOrder: 250, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vr"), opt("temp"))}},
		{Code: "Ctot", Group: "electrical", Unit: "pF",
			ValueType: catalog.ValueAtMost, SortOrder: 260, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vr"), opt("freq"))}},
		{Code: "Cratio", Group: "electrical",
			ValueType: catalog.ValueAtLeast, Priority: catalog.PriorityPrimary, SortOrder: 270, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vr"))}},
		{Code: "trr", Group: "electrical", Unit: "ns",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityPrimary, SortOrder: 280, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("If"))}},
		{Code: "Vz", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueRange, Priority: catalog.PriorityPrimary, SortOrder: 290, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("Iz"))}},
		{Code: "Rdiff", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtMost, SortOrder: 300, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("Iz"))}},
		{Code: "AlphaVz", Group: "electrical", Unit: "pct_per_degC",
			ValueType: catalog.ValueLimits, AllowNegative: true, SortOrder: 310, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("Iz"))}},
		{Code: "Gconv", Group: "electrical", Unit: "dB",
			ValueType: catalog.ValueAtMost, SortOrder: 320, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("freq"))}},
		{Code: "Iv", Group: "electrical", Unit: "mcd",
			ValueType: catalog.ValueRange, Priority: catalog.PriorityPrimary, SortOrder: 330, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("If"))}},
		{Code: "Lambda", Group: "electrical", Unit: "nm",
			ValueType: catalog.ValueRange, Priority: catalog.PriorityPrimary, SortOrder: 340, Active: true, Kinds: di},

		// Резисторы — электрические параметры (§6.5); Tolerance, nominalRow и Rins
		// применимы также к конденсаторам (D7), Rins — также к реле (§6.10).
		{Code: "Rnom", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueRange, Priority: catalog.PriorityPrimary, SortOrder: 350, Active: true, Kinds: re},
		{Code: "Tolerance", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueLimits, AllowNegative: true, Priority: catalog.PriorityPrimary, SortOrder: 360, Active: true, Kinds: reCa},
		{Code: "nominalRow", Group: "electrical",
			ValueType: catalog.ValueEnum, SortOrder: 365, Active: true, Kinds: reCa,
			EnumValues: []string{
				// Ряды предпочтительных величин (ГОСТ 28884-90 / МЭК 60063).
				"E3", "E6", "E12", "E24", "E48", "E96", "E192",
			}},
		{Code: "TCR", Group: "electrical", Unit: "ppm_per_degC",
			ValueType: catalog.ValueLimits, AllowNegative: true, SortOrder: 370, Active: true, Kinds: re},
		{Code: "Vnoise", Group: "electrical",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 380, Active: true, Kinds: re},
		{Code: "Rins", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtLeast, SortOrder: 390, Active: true, Kinds: reCaRl,
			// Опц. Vnom — нормирование по классам номинального напряжения (WIMA).
			ConditionSets: []catalog.ConditionSet{set(1, opt("Vnom"))}},

		// Конденсаторы — характеристики (§6.8).
		{Code: "Cnom", Group: "electrical", Unit: "pF",
			ValueType: catalog.ValueRange, Priority: catalog.PriorityPrimary, SortOrder: 400, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "TCC", Group: "electrical",
			ValueType: catalog.ValueEnum, SortOrder: 410, Active: true, Kinds: []domain.Kind{domain.KindCapacitor},
			EnumValues: []string{
				// Нормируемый ТКЕ (линейный), 10⁻⁶/°C.
				"П100", "П120", "П60", "П33", "МП0", "М33", "М47", "М75",
				"М150", "М220", "М330", "М470", "М750", "М700", "М1500", "М1300", "М2200",
				// Ненормируемый (сегнетокерамика), %.
				"Н10", "Н20", "Н30", "Н50", "Н70", "Н90",
				// Группы ТКЕ слюдяных, 10⁻⁶/°C, дословно по справочнику
				// («Справочник по электрическим конденсаторам», 1983);
				// комбинированный допуск К31-10 — как в источнике.
				"±50", "±100", "±200", "+(33±30)",
				// Международные коды EIA RS-198: класс 1 — линейный ТКЕ
				// (10⁻⁶/°C), класс 2 — буква нижней границы диапазона +
				// цифра верхней + буква предела изменения ёмкости (S9).
				"C0G", "NP0", "U2J", "X5R", "X6S", "X7R", "X7S", "X8R", "Y5V", "Z5U",
			}},
		{Code: "Vnom", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 420, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "DF", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueLimits, Priority: catalog.PriorityPrimary, SortOrder: 430, Active: true, Kinds: []domain.Kind{domain.KindCapacitor},
			// Набор 2 — нормирование на заданной частоте (WIMA: 1/10/100 кГц).
			ConditionSets: []catalog.ConditionSet{
				set(1, opt("temp")),
				set(2, req("freq"), opt("temp")),
			}},
		{Code: "Ileak", Group: "electrical", Unit: "uA",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityPrimary, SortOrder: 440, Active: true, Kinds: []domain.Kind{domain.KindCapacitor},
			ConditionSets: []catalog.ConditionSet{set(1, req("Vnom"), opt("temp"))}},
		{Code: "Esr", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityPrimary, SortOrder: 450, Active: true, Kinds: []domain.Kind{domain.KindCapacitor},
			ConditionSets: []catalog.ConditionSet{
				// Набор 1 — каноническое измерение 100 кГц (частота в строке
				// записи опускается); набор 2 — низкотемпературный ЭПС;
				// набор 3 — произвольная частота без температуры.
				set(1, fixed("freq", 100000)),
				set(2, req("temp"), opt("freq")),
				set(3, req("freq")),
			}},
		{Code: "Iripple", Group: "electrical", Unit: "mA",
			ValueType: catalog.ValueAtMost, SortOrder: 460, Active: true, Kinds: []domain.Kind{domain.KindCapacitor},
			ConditionSets: []catalog.ConditionSet{set(1, req("freq"), opt("temp"))}},
		{Code: "opTemp", Group: "electrical", Unit: "degC",
			ValueType: catalog.ValueLimits, AllowNegative: true,
			Priority: catalog.PriorityPrimary, SortOrder: 470, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},

		// Конденсаторы — дополнительные характеристики и импульсный режим
		// (§6.8; расширение по выверке сканов справочника).
		{Code: "Z", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtMost, SortOrder: 720, Active: true, Kinds: []domain.Kind{domain.KindCapacitor},
			ConditionSets: []catalog.ConditionSet{set(1, req("freq"))}},
		{Code: "TauIns", Group: "electrical", Unit: "s",
			ValueType: catalog.ValueAtLeast, SortOrder: 730, Active: true, Kinds: []domain.Kind{domain.KindCapacitor},
			// Опц. Vnom — нормирование по классам напряжения (WIMA).
			ConditionSets: []catalog.ConditionSet{set(1, opt("Vnom"))}},
		{Code: "Vpeak", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 740, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "fPulse", Group: "electrical", Unit: "Hz",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 750, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "IPulseMax", Group: "electrical", Unit: "A",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 760, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "Rdis", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityTertiary, SortOrder: 770, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "DeltaV", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 780, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "tCharge", Group: "electrical", Unit: "s",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityTertiary, SortOrder: 790, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "tDischarge", Group: "electrical", Unit: "s",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityTertiary, SortOrder: 800, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "tWork", Group: "electrical", Unit: "s",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 810, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "tPause", Group: "electrical", Unit: "s",
			ValueType: catalog.ValueAtLeast, Priority: catalog.PriorityTertiary, SortOrder: 820, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "tHold", Group: "electrical", Unit: "h",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 830, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "endurancePulse", Group: "electrical",
			ValueType: catalog.ValueAtLeast, Priority: catalog.PriorityTertiary, SortOrder: 840, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},

		// Конденсаторы — параметры по выверке «Справочника по электрическим
		// конденсаторам» 1983 (work/catalog-extension/part1/CONSOLIDATED-NEW-CODES.md).
		{Code: "Qreact", Group: "electrical", Unit: "var",
			ValueType: catalog.ValueExact, SortOrder: 850, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "Lnom", Group: "electrical", Unit: "uH",
			ValueType: catalog.ValueAtLeast, Priority: catalog.PriorityTertiary, SortOrder: 860, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "IthroughMax", Group: "electrical", Unit: "A",
			ValueType: catalog.ValueExact, SortOrder: 870, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "RinsCase", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtLeast, Priority: catalog.PriorityTertiary, SortOrder: 880, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "CnomTotal", Group: "electrical", Unit: "pF",
			ValueType: catalog.ValueRange, SortOrder: 890, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "VnomAc", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 900, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "VacMax", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtMost, SortOrder: 910, Active: true, Kinds: []domain.Kind{domain.KindCapacitor},
			ConditionSets: []catalog.ConditionSet{set(1, req("freq"))}},
		{Code: "Z0", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityTertiary, SortOrder: 920, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "Rcoupling", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtLeast, Priority: catalog.PriorityTertiary, SortOrder: 930, Active: true, Kinds: []domain.Kind{domain.KindCapacitor},
			ConditionSets: []catalog.ConditionSet{set(1, req("freq"))}},
		{Code: "AlphaC", Group: "electrical", Unit: "ppm_per_degC",
			ValueType: catalog.ValueLimits, AllowNegative: true, SortOrder: 940, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "fMax", Group: "electrical", Unit: "Hz",
			ValueType: catalog.ValueExact, SortOrder: 950, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "DeltaClife", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueLimits, AllowNegative: true, Priority: catalog.PriorityTertiary, SortOrder: 960, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "DeltaCshelf", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueLimits, AllowNegative: true, Priority: catalog.PriorityTertiary, SortOrder: 970, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},

		// Конденсаторы — пост-тестовые значения и низкотемпературный
		// импеданс по выверке даташитов мировых серий
		// (work/catalog-extension/part2). Режим испытания Life-кодов —
		// operatingLife записи/варианта (часы + опц. temp, §6.12);
		// длительность и температура shelf-теста — notes: рейтинг shelfLife
		// в годах ему не тождествен.
		{Code: "DFLife", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 435, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "DFShelf", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 437, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "IleakLife", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 445, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "IleakShelf", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 447, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "EsrLife", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 455, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "EsrShelf", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 457, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "Zratio", Group: "electrical",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 725, Active: true, Kinds: []domain.Kind{domain.KindCapacitor},
			ConditionSets: []catalog.ConditionSet{set(1, req("temp"), opt("freq"))}},

		// Конденсаторы — скорость нарастания напряжения в импульсном
		// режиме плёночных по каталогу WIMA Main Catalogue 2026
		// (work/catalog-extension/part3): допустимое dV/dt, вариантная
		// (зависит от Vnom и Cnom исполнения).
		{Code: "dVdt", Group: "electrical", Unit: "V_per_us",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 765, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},

		// Полевые транзисторы — электрические параметры (§6.1): собственные
		// коды, величины биполярных не дублируются — пересечений с разделом
		// §6.1 биполярных нет (мощность стока — PdMax §6.2, не PcMax);
		// условия измерения — Vds/Vgs/Id, наборы условий — схемы полевых
		// (исключение по наборам — NF, см. выше). Температурные строки
		// (2П103, КП302, КП303, КП305, 2П337, КП322, …) — опц. temp.
		{Code: "Idss", Group: "electrical", Unit: "mA",
			ValueType: catalog.ValueLimits, Priority: catalog.PriorityPrimary, SortOrder: 490, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vds"), fixed("Vgs", 0), opt("temp")),
			}},
		{Code: "gfs", Group: "electrical", Unit: "mA_per_V",
			ValueType: catalog.ValueAtLeast, Priority: catalog.PriorityPrimary, SortOrder: 500, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vds"), fixed("Vgs", 0), opt("temp")),
				set(2, req("Vds"), req("Id"), opt("temp")),
			}},
		// Активная составляющая выходной проводимости (2П103, КП201, КП307,
		// КП308, КП350); частота — комментарием к значению.
		{Code: "Gos", Group: "electrical", Unit: "uS",
			ValueType: catalog.ValueAtMost, SortOrder: 510, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vds"), fixed("Vgs", 0)),
				set(2, req("Vds"), req("Id")),
			}},
		{Code: "VgsOff", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueLimits, AllowNegative: true,
			Priority: catalog.PriorityPrimary, SortOrder: 520, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Id"), opt("Vds"), opt("temp"))}},
		{Code: "VgsTh", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueLimits, AllowNegative: true,
			Priority: catalog.PriorityPrimary, SortOrder: 530, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Id"), opt("Vds"))}},
		{Code: "Igss", Group: "electrical", Unit: "nA",
			ValueType: catalog.ValueAtMost, SortOrder: 540, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vgs"), opt("temp"))}},
		{Code: "Ciss", Group: "electrical", Unit: "pF",
			ValueType: catalog.ValueAtMost, SortOrder: 550, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vds"), opt("Vgs")),
				set(2, fixed("Vds", 0), opt("Vgs")),
			}},
		{Code: "Crss", Group: "electrical", Unit: "pF",
			ValueType: catalog.ValueAtMost, SortOrder: 560, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vds"), opt("Vgs")),
				set(2, fixed("Vds", 0), opt("Vgs")),
			}},
		{Code: "Coss", Group: "electrical", Unit: "pF",
			ValueType: catalog.ValueAtMost, SortOrder: 570, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), opt("Vgs"))}},
		// Нормируется и при Uси+Uзи=0 без тока стока (2П302/КП302,
		// 2П303/КП303, 2П308/КП308).
		{Code: "RdsOn", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityPrimary, SortOrder: 580, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Id"), req("Vgs")),
				set(2, req("Vds"), fixed("Vgs", 0), opt("temp")),
			}},

		// Полевые транзисторы — расширение part4: высокочастотные
		// проводимости, шум, двухзатворные и подобранные пары.
		{Code: "Vgs", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueRange, AllowNegative: true, SortOrder: 936, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Id"), opt("Vds"))}},
		{Code: "VgsDiff", Group: "electrical", Unit: "mV",
			ValueType: catalog.ValueAtMost, SortOrder: 941, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), req("Id"), opt("temp"))}},
		{Code: "TCVgsDiff", Group: "electrical", Unit: "uV_per_degC",
			ValueType: catalog.ValueAtMost, AllowNegative: true, SortOrder: 946, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vds"), req("Id")),
				set(2, opt("Vds"), opt("Id")),
			}},
		{Code: "IdOff", Group: "electrical", Unit: "mA",
			ValueType: catalog.ValueLimits, SortOrder: 951, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), req("Vgs"))}},
		{Code: "IdTh", Group: "electrical", Unit: "uA",
			ValueType: catalog.ValueAtLeast, SortOrder: 956, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vgs"), req("Vds"))}},
		{Code: "VnDensity", Group: "electrical", Unit: "nV_per_sqrtHz",
			ValueType: catalog.ValueAtMost, SortOrder: 961, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), fixed("Vgs", 0), req("freq"))}},
		{Code: "Qn", Group: "electrical", Unit: "fC",
			ValueType: catalog.ValueAtMost, SortOrder: 966, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Vds"), fixed("Vgs", 0)),
				set(2, req("Vds"), req("Id"), opt("temp")),
			}},
		{Code: "RinsChannel", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtLeast, SortOrder: 971, Active: true, Kinds: tr},
		{Code: "Yin", Group: "electrical", Unit: "uS",
			ValueType: catalog.ValueAtMost, SortOrder: 976, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), req("Id"), req("freq"))}},
		{Code: "Yout", Group: "electrical", Unit: "uS",
			ValueType: catalog.ValueAtMost, SortOrder: 981, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), req("Id"), req("freq"))}},
		{Code: "Rin", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueLimits, SortOrder: 986, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), req("Vgs"), req("Id"), req("freq"))}},
		{Code: "VgsQuadratic", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueLimits, AllowNegative: true, Priority: catalog.PriorityTertiary, SortOrder: 991, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), req("Vgs"), opt("Id"), opt("freq"))}},
		// Двухзатворные (тетроды).
		{Code: "gfs2", Group: "electrical", Unit: "mA_per_V",
			ValueType: catalog.ValueAtLeast, SortOrder: 996, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), req("Id"), opt("temp"))}},
		// Подобранные пары полевых: разности и отношения.
		{Code: "gfsMismatch", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtMost, SortOrder: 1001, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), fixed("Vgs", 0))}},
		{Code: "IdssMismatch", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtMost, SortOrder: 1006, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), fixed("Vgs", 0))}},
		{Code: "VgsOffMismatch", Group: "electrical", Unit: "pct",
			ValueType: catalog.ValueAtMost, SortOrder: 1011, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Id"), req("Vds"))}},
		{Code: "IdssRatio", Group: "electrical",
			ValueType: catalog.ValueAtLeast, SortOrder: 1016, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), fixed("Vgs", 0))}},
		{Code: "gfsRatio", Group: "electrical",
			ValueType: catalog.ValueAtLeast, SortOrder: 1021, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("Vds"), fixed("Vgs", 0))}},

		// Транзисторы — предельные эксплуатационные данные (§6.2).
		{Code: "VceoMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 10, Active: true, Kinds: tr},
		{Code: "VcbMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 20, Active: true, Kinds: tr},
		{Code: "VebMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 30, Active: true, Kinds: tr},
		{Code: "IcMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 40, Active: true, Kinds: tr},
		{Code: "IbMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 50, Active: true, Kinds: tr},
		// Наибольший постоянный ток эмиттера (2Т118/КТ118 «ток каждого
		// эмиттера», 2Т203/КТ203, КТ209 «ток эмиттера»).
		{Code: "IeMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 60, Active: true, Kinds: tr},
		{Code: "PcMax", Group: "limiting", Unit: "mW",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 70, Active: true, Kinds: tr},
		{Code: "VdsMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 80, Active: true, Kinds: tr},
		{Code: "IdMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 90, Active: true, Kinds: tr},
		{Code: "IcPulseMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 100, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},
		{Code: "PcPulseMax", Group: "limiting", Unit: "mW",
			ValueType: catalog.ValueExact, SortOrder: 110, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},
		// Импульсные предельные напряжения (ГТ108, ГТ109, 1ТМ115/1Т115,
		// 1Т116, КТ314); tи — pulse_duration, Rбэ («при Rбэ») — Rbe.
		{Code: "VcbPulseMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityTertiary, SortOrder: 120, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"), opt("Rbe"))}},
		{Code: "VcePulseMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityTertiary, SortOrder: 130, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"), opt("Rbe"))}},
		{Code: "VebPulseMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityTertiary, SortOrder: 140, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},

		// Общие предельные данные (§6.2/§6.4/§6.6): транзисторы, диоды,
		// резисторы; Temp — диапазон рабочих температур, также реле (§6.11).
		{Code: "Temp", Group: "limiting", Unit: "degC",
			ValueType: catalog.ValueLimits, AllowNegative: true,
			Priority: catalog.PriorityPrimary, SortOrder: 150, Active: true, Kinds: trDiReRl},
		{Code: "TempJunctionMax", Group: "limiting", Unit: "degC",
			ValueType: catalog.ValueExact, SortOrder: 170, Active: true, Kinds: trDiReCa},
		{Code: "Rth", Group: "limiting", Unit: "degC_per_W",
			ValueType: catalog.ValueExact, SortOrder: 180, Active: true, Kinds: trDiReCa},

		// Диоды — предельные эксплуатационные данные (§6.4).
		{Code: "VrMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 190, Active: true, Kinds: di},
		{Code: "VrPulseMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 200, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},
		{Code: "IfMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 210, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, opt("temp"))}},
		{Code: "IfPulseMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 220, Active: true, Kinds: di,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},
		{Code: "Pmax", Group: "limiting", Unit: "mW",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 230, Active: true, Kinds: di},
		{Code: "IzMin", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 240, Active: true, Kinds: di},
		{Code: "IzMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 250, Active: true, Kinds: di},

		// Резисторы — предельные эксплуатационные данные (§6.6); мощности —
		// вариантные параметры (D6, правило resistor_variant_power).
		{Code: "Pnom", Group: "limiting", Unit: "W",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 260, Active: true, Kinds: re},
		{Code: "Vmax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 270, Active: true, Kinds: re},
		{Code: "VPulseMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 280, Active: true, Kinds: re,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},

		// Полевые транзисторы — предельные данные (§6.2): величины стока и
		// затвора — собственные коды, у биполярных им соответствуют PcMax
		// (мощность коллектора) и IcPulseMax/PcPulseMax (импульсные величины
		// коллектора); пересечений кодов нет.
		{Code: "VgsMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, AllowNegative: true,
			SortOrder: 290, Active: true, Kinds: tr},
		{Code: "PdMax", Group: "limiting", Unit: "mW",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 300, Active: true, Kinds: tr},
		{Code: "IdPulseMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 310, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},

		// Транзисторы — предельные данные, расширение part4 (справочник
		// 1989): напряжение с сопротивлением в цепи база-эмиттер (V_CER),
		// подложка/второй затвор, СВЧ-мощности, сборки и однопереходные.
		{Code: "VcerMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 420, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{
				set(1, req("Rbe"), opt("Vce")),
				set(2, opt("Rbe"), opt("Vce")),
			}},
		{Code: "VcerPulseMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityTertiary, SortOrder: 425, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"), opt("Rbe"))}},
		{Code: "VgdMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 430, Active: true, Kinds: tr},
		{Code: "VgsMin", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, AllowNegative: true, SortOrder: 435, Active: true, Kinds: tr},
		{Code: "IcSatMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 440, Active: true, Kinds: tr},
		{Code: "IcAvgMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 445, Active: true, Kinds: tr},
		{Code: "IbPulseMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 450, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},
		{Code: "IePulseMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 455, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},
		// Однопереходные: мощность эмиттера, межбазовое напряжение.
		{Code: "PeMax", Group: "limiting", Unit: "mW",
			ValueType: catalog.ValueExact, SortOrder: 460, Active: true, Kinds: tr},
		{Code: "VbbMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 495, Active: true, Kinds: tr},
		// Полевые: импульсные величины стока и затвора, подложка,
		// второй затвор, прямой ток затвора.
		{Code: "PdPulseMax", Group: "limiting", Unit: "mW",
			ValueType: catalog.ValueExact, SortOrder: 465, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},
		{Code: "VdsPulseMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityTertiary, SortOrder: 470, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},
		{Code: "VgsPulseMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, AllowNegative: true, Priority: catalog.PriorityTertiary, SortOrder: 475, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"))}},
		{Code: "IgfMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 540, Active: true, Kinds: tr},
		{Code: "VsbMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 545, Active: true, Kinds: tr},
		{Code: "VdSubMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 550, Active: true, Kinds: tr},
		{Code: "VggMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 555, Active: true, Kinds: tr},
		// Тепловые сопротивления с точкой отсчёта (уточняют Rth) и
		// температура корпуса.
		{Code: "RthCase", Group: "limiting", Unit: "degC_per_W",
			ValueType: catalog.ValueExact, SortOrder: 480, Active: true, Kinds: tr},
		{Code: "RthAmbient", Group: "limiting", Unit: "degC_per_W",
			ValueType: catalog.ValueExact, SortOrder: 485, Active: true, Kinds: tr},
		{Code: "TempCaseMax", Group: "limiting", Unit: "degC",
			ValueType: catalog.ValueExact, SortOrder: 490, Active: true, Kinds: tr},
		// Монолитные переключательные структуры: управляющие переходы.
		{Code: "VcbControlMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 500, Active: true, Kinds: tr},
		{Code: "VeeoMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, SortOrder: 505, Active: true, Kinds: tr},
		// СВЧ: входные мощности и мощности цепи эмиттер-база.
		{Code: "PebCwMax", Group: "limiting", Unit: "mW",
			ValueType: catalog.ValueExact, SortOrder: 510, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, opt("freq"), opt("temp"))}},
		{Code: "PebPulseMax", Group: "limiting", Unit: "mW",
			ValueType: catalog.ValueExact, SortOrder: 515, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"), opt("temp"))}},
		{Code: "PinMax", Group: "limiting", Unit: "mW",
			ValueType: catalog.ValueAtMost, SortOrder: 520, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, opt("freq"), opt("temp"))}},
		{Code: "PinPulseMax", Group: "limiting", Unit: "mW",
			ValueType: catalog.ValueAtMost, SortOrder: 525, Active: true, Kinds: tr,
			ConditionSets: []catalog.ConditionSet{set(1, req("pulse_duration"), opt("freq"), opt("temp"))}},
		// Лавинный режим и сборки.
		{Code: "IcAvalancheMax", Group: "limiting", Unit: "mA",
			ValueType: catalog.ValueExact, SortOrder: 530, Active: true, Kinds: tr},
		{Code: "Vc1c2Max", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 535, Active: true, Kinds: tr},

		// Реле — электрические параметры (§6.10): обмотка, контакты,
		// времена, изоляция, износостойкость; безусловные (контекст
		// измерения расширяется данными).
		{Code: "VcoilNom", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 590, Active: true, Kinds: rl},
		{Code: "Rcoil", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueRange, SortOrder: 600, Active: true, Kinds: rl},
		{Code: "Pcoil", Group: "electrical", Unit: "W",
			ValueType: catalog.ValueAtMost, SortOrder: 610, Active: true, Kinds: rl},
		{Code: "Vpickup", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtMost, SortOrder: 620, Active: true, Kinds: rl},
		{Code: "Vdropout", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtLeast, SortOrder: 630, Active: true, Kinds: rl},
		{Code: "Ipickup", Group: "electrical", Unit: "mA",
			ValueType: catalog.ValueAtMost, SortOrder: 640, Active: true, Kinds: rl},
		{Code: "Rcontact", Group: "electrical", Unit: "ohm",
			ValueType: catalog.ValueAtMost, SortOrder: 650, Active: true, Kinds: rl},
		{Code: "tOperate", Group: "electrical", Unit: "ms",
			ValueType: catalog.ValueAtMost, SortOrder: 660, Active: true, Kinds: rl},
		{Code: "tRelease", Group: "electrical", Unit: "ms",
			ValueType: catalog.ValueAtMost, SortOrder: 670, Active: true, Kinds: rl},
		{Code: "tBounce", Group: "electrical", Unit: "ms",
			ValueType: catalog.ValueAtMost, SortOrder: 680, Active: true, Kinds: rl},
		{Code: "Vtest", Group: "electrical", Unit: "V",
			ValueType: catalog.ValueAtLeast, SortOrder: 690, Active: true, Kinds: rl},
		{Code: "enduranceElec", Group: "electrical",
			ValueType: catalog.ValueAtLeast, SortOrder: 700, Active: true, Kinds: rl},
		{Code: "enduranceMech", Group: "electrical",
			ValueType: catalog.ValueAtLeast, SortOrder: 710, Active: true, Kinds: rl},

		// Реле — предельные данные (§6.11): коммутируемая способность
		// контактов (ток — в А, в отличие от полупроводниковых мА).
		{Code: "VswitchMax", Group: "limiting", Unit: "V",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 320, Active: true, Kinds: rl},
		{Code: "IswitchMax", Group: "limiting", Unit: "A",
			ValueType: catalog.ValueExact, Priority: catalog.PriorityPrimary, SortOrder: 330, Active: true, Kinds: rl},

		// Резисторы — предельные данные переменных/подстроечных и
		// многосекционных (§6.6): механика подвижной системы и климат.
		// Применимость к переменным/многосекционным — регламент наполнения,
		// межполевого правила нет.
		{Code: "imbalance", Group: "limiting", Unit: "dB",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 340, Active: true, Kinds: re},
		{Code: "endurance", Group: "limiting",
			ValueType: catalog.ValueAtLeast, SortOrder: 350, Active: true, Kinds: reCa},
		{Code: "rotationAngle", Group: "limiting", Unit: "deg",
			ValueType: catalog.ValueAtLeast, SortOrder: 360, Active: true, Kinds: reCa},
		{Code: "switchAngle", Group: "limiting", Unit: "deg",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 370, Active: true, Kinds: re},
		{Code: "staticFrictionTorque", Group: "limiting", Unit: "mN_m",
			ValueType: catalog.ValueAtMost, Priority: catalog.PriorityTertiary, SortOrder: 380, Active: true, Kinds: reCa},
		{Code: "humidity", Group: "limiting", Unit: "pct",
			ValueType: catalog.ValueAtMost, SortOrder: 390, Active: true, Kinds: re,
			ConditionSets: []catalog.ConditionSet{set(1, opt("temp"))}},

		// Общие предельные данные надёжности (§6.12) — применимость пустая
		// (все классы, D7); у конденсаторов — единственные представители
		// секции ratings.
		{Code: "operatingLife", Group: "limiting", Unit: "h",
			ValueType: catalog.ValueAtLeast, SortOrder: 400, Active: true,
			ConditionSets: []catalog.ConditionSet{set(1, opt("temp"))}},
		{Code: "shelfLife", Group: "limiting", Unit: "yr",
			ValueType: catalog.ValueAtLeast, SortOrder: 410, Active: true,
			ConditionSets: []catalog.ConditionSet{set(1, opt("temp"))}},

		// Массогабаритные данные (§6.7) — все классы.
		{Code: "massMax", Group: "dimensional", Unit: "g",
			ValueType: catalog.ValueExact, ValidationRule: ruleDims, SortOrder: 10, Active: true},
		{Code: "length", Group: "dimensional", Unit: "mm",
			ValueType: catalog.ValueExact, ValidationRule: ruleDims, SortOrder: 20, Active: true},
		{Code: "width", Group: "dimensional", Unit: "mm",
			ValueType: catalog.ValueExact, ValidationRule: ruleDims, SortOrder: 30, Active: true},
		{Code: "height", Group: "dimensional", Unit: "mm",
			ValueType: catalog.ValueExact, ValidationRule: ruleDims, SortOrder: 40, Active: true},
		{Code: "diameter", Group: "dimensional", Unit: "mm",
			ValueType: catalog.ValueExact, ValidationRule: ruleDims, SortOrder: 50, Active: true},
		{Code: "leadLength", Group: "dimensional", Unit: "mm",
			ValueType: catalog.ValueExact, ValidationRule: ruleDims, SortOrder: 60, Active: true},
		{Code: "leadPitch", Group: "dimensional", Unit: "mm",
			ValueType: catalog.ValueExact, ValidationRule: ruleDims, SortOrder: 70, Active: true},
		{Code: "leadDiameter", Group: "dimensional", Unit: "mm",
			ValueType: catalog.ValueExact, ValidationRule: ruleDims, SortOrder: 80, Active: true},
		{Code: "shaftDiameter", Group: "dimensional", Unit: "mm",
			ValueType: catalog.ValueExact, ValidationRule: ruleDims, SortOrder: 90, Active: true},
		{Code: "shaftLength", Group: "dimensional", Unit: "mm",
			ValueType: catalog.ValueExact, ValidationRule: ruleDims, SortOrder: 100, Active: true},
	}
}

// attributes — стартовый набор атрибутов (docs/plan/03-data-model.md §10).
// Применимость без пометки — все классы (D7). Типы ltext/ltext_list —
// тексты для чтения, которые могут иметь переводы (D14): значение без
// языка либо варианты по языкам; text/text_list — нотация и идентификаторы
// (ТУ, заказные коды, варианты исполнения), перевод не предполагается.
func attributes() []catalog.AttributeDef {
	trDi := []domain.Kind{domain.KindTransistor, domain.KindDiode}
	return []catalog.AttributeDef{
		{Code: "description", Type: catalog.AttrLText, SortOrder: 10, Active: true},
		{Code: "structure", Type: catalog.AttrLText,
			SortOrder: 20, Active: true, Kinds: trDi},
		{Code: "polarized", Type: catalog.AttrBool,
			SortOrder: 30, Active: true, Kinds: []domain.Kind{domain.KindCapacitor}},
		{Code: "functionalChar",
			Type: catalog.AttrEnum, SortOrder: 40, Active: true,
			Kinds: []domain.Kind{domain.KindResistor}, EnumValues: []string{
				// Функциональная характеристика переменных резисторов
				// (ГОСТ 10318): А линейная, Б нелинейная (близка
				// к логарифмической), В нелинейная (близка к обратной
				// логарифмической). Международная номенклатура — слова
				// (по образцу ТКЕ §6.8 обе номенклатуры в одном
				// словаре); буквы A/B/C неприменимы: внешне совпадают
				// с кириллицей и противоречат ГОСТ (в маркировке
				// США/Азии A — логарифмическая (audio), B — линейная).
				"А", "Б", "В",
				"linear", "logarithmic", "antilogarithmic",
			}},
		{Code: "technology", Type: catalog.AttrLText, SortOrder: 50, Active: true},
		{Code: "package", Type: catalog.AttrLText, SortOrder: 60, Active: true},
		{Code: "packageMaterial", Type: catalog.AttrLText, SortOrder: 70, Active: true},
		{Code: "colorMarking", Type: catalog.AttrLText, SortOrder: 80, Active: true},
		{Code: "pinout", Type: catalog.AttrLText, SortOrder: 90, Active: true},
		{Code: "esdSensitive", Type: catalog.AttrBool,
			SortOrder: 100, Active: true},
		{Code: "militaryGrade", Type: catalog.AttrBool,
			SortOrder: 110, Active: true},
		{Code: "radiationHardened", Type: catalog.AttrBool,
			SortOrder: 120, Active: true},
		{Code: "spec", Type: catalog.AttrTextList, SortOrder: 130, Active: true},
		{Code: "notes", Type: catalog.AttrLTextList, SortOrder: 140, Active: true},
		{Code: "yearFrom", Type: catalog.AttrInt,
			ValidationRule: catalog.RuleYearRange, SortOrder: 150, Active: true},
		{Code: "yearTo", Type: catalog.AttrInt,
			ValidationRule: catalog.RuleYearRange, SortOrder: 160, Active: true},
		// datasheetUrl упразднён (D13, схема v13): указатели на
		// документацию несут источники типа datasheet (urls).
		{Code: "relayType", Type: catalog.AttrEnum, SortOrder: 180, Active: true,
			Kinds: []domain.Kind{domain.KindRelay}, EnumValues: []string{
				// Тип реле по принципу действия (03-data-model.md §10).
				"electromagnetic", "polarized", "reed", "solid_state", "latching",
			}},
		{Code: "contactForm", Type: catalog.AttrEnum, SortOrder: 190, Active: true,
			Kinds: []domain.Kind{domain.KindRelay}, EnumValues: []string{
				// Контактная группа по НТД: число контактов + функция
				// (З замыкающий, Р размыкающий, П переключающий);
				// международные формы IEC — те же группы латиницей
				// (A = З, B = Р, C = П), по образцу ТКЕ §6.8 обе
				// номенклатуры в одном словаре.
				"1З", "1Р", "1П", "2З", "2Р", "2П", "3П", "4П",
				"1A", "1B", "1C", "2A", "2B", "2C", "3C", "4C",
			}},
		{Code: "sections", Type: catalog.AttrInt, SortOrder: 200, Active: true,
			Kinds: []domain.Kind{domain.KindResistor, domain.KindCapacitor}},
		{Code: "shaftEnd", Type: catalog.AttrEnum, SortOrder: 210, Active: true,
			Kinds: []domain.Kind{domain.KindResistor}, EnumValues: []string{
				// Вид конца вала переменного резистора (03 §10):
				// нейтральные коды (как relayType) для терминов НТД —
				// slotted шлиц, flatted лыска, plain гладкий,
				// threaded резьбовой.
				"slotted", "flatted", "plain", "threaded",
			}},
		{Code: "caseVariant", Type: catalog.AttrText, SortOrder: 220, Active: true,
			// Вариант конструктивного исполнения по ТУ («1», «1а» у
			// К73-17; 03 §7/§10): различает матрицы исполнений одного
			// типа — уровни записи/исполнения; входит в ключ
			// уникальности ячейки cap_variant_matrix.
			Kinds: []domain.Kind{domain.KindCapacitor, domain.KindResistor}},
		{Code: "orderCode", Type: catalog.AttrText, SortOrder: 230, Active: true,
			// Заказной код производителя для исполнения (WIMA; уровень
			// исполнения — 03 §7/§10). Отображение и экспорт; поиск по
			// атрибутам — вне текущего релиза.
			Kinds: []domain.Kind{domain.KindCapacitor}},
	}
}
