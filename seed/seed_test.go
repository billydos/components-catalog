package seed_test

import (
	"slices"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
	"github.com/billydos/components-catalog/seed"
)

// Сиды применяются к пустому каталогу без нарушений метасхемы.
func TestSeedAppliesCleanly(t *testing.T) {
	snap, probs := catalog.ApplyCatalog(nil, seed.Catalog())
	if len(probs) != 0 {
		for _, p := range probs {
			t.Errorf("проблема: %s", p.Message)
		}
		t.Fatal("стартовый каталог не проходит метасхему")
	}
	if len(snap.Parameters) != 246 || len(snap.Attributes) != 22 ||
		len(snap.Units) != 40 || len(snap.Conditions) != 22 {
		t.Fatalf("состав каталога: параметры %d, атрибуты %d, единицы %d, условия %d",
			len(snap.Parameters), len(snap.Attributes), len(snap.Units), len(snap.Conditions))
	}
	// Словарь типов источников (D13): семь стартовых кодов.
	if len(snap.SourceTypes) != 7 {
		t.Fatalf("типы источников: %d, ожидалось 7", len(snap.SourceTypes))
	}
}

// Реестры классов и систем обозначений — код ⇄ сиды (пин-тест матрицы
// 03 §1.1–1.2).
func TestSeedKindsAndSystemsPin(t *testing.T) {
	in := seed.Catalog()

	wantKinds := []domain.Kind{domain.KindTransistor, domain.KindDiode, domain.KindResistor, domain.KindCapacitor, domain.KindRelay}
	gotKinds := make([]domain.Kind, 0, len(in.Kinds))
	for _, k := range in.Kinds {
		gotKinds = append(gotKinds, k.Code)
	}
	if !slices.Equal(gotKinds, wantKinds) {
		t.Fatalf("классы сидов: %v", gotKinds)
	}

	wantSystems := domain.Systems()
	gotSystems := make([]domain.System, 0, len(in.Systems))
	for _, s := range in.Systems {
		gotSystems = append(gotSystems, s.Code)
	}
	if !slices.Equal(gotSystems, wantSystems) {
		t.Fatalf("системы сидов: %v", gotSystems)
	}

	// Применимость систем к классам — вся матрица.
	if len(in.SystemKinds) != 16 {
		t.Fatalf("привязок систем: %d, ожидалось 16", len(in.SystemKinds))
	}
	for _, s := range wantSystems {
		for _, k := range wantKinds {
			want := domain.SystemAppliesToKind(s, k)
			got := slices.ContainsFunc(in.SystemKinds, func(r catalog.SystemKindRef) bool {
				return r.System == s && r.Kind == k
			})
			if got != want {
				t.Errorf("привязка %s→%s: сиды %v, реестр %v", string(s), string(k), got, want)
			}
		}
	}
}

// Строки validation_rules — пин кодов реестра правил (описания — бандлы
// internal/i18n: rule.<код>, D9).
func TestSeedRulesPin(t *testing.T) {
	in := seed.Catalog()
	want := []catalog.RuleDef{
		{Code: "cap_dimensions_form"},
		{Code: "cap_variant_matrix"},
		{Code: "relay_variant_coil"},
		{Code: "resistor_variant_power"},
		{Code: "year_range"},
	}
	if !slices.Equal(in.Rules, want) {
		t.Fatalf("правила сидов:\n got:  %v\n want: %v", in.Rules, want)
	}
	kindRules := []catalog.KindRuleRef{
		{Kind: domain.KindCapacitor, Rule: "cap_variant_matrix"},
		{Kind: domain.KindRelay, Rule: "relay_variant_coil"},
		{Kind: domain.KindResistor, Rule: "resistor_variant_power"},
	}
	if !slices.Equal(in.KindRules, kindRules) {
		t.Fatalf("привязки правил классов: %v", in.KindRules)
	}
}

// Enum ТКЕ (TCC) — выверенная таблица (03 §6.8, 07 §6): нормируемый и
// ненормируемый ряды, варианты написания — отдельные значения;
// международные коды EIA (класс 1 и класс 2, 07 §6/S9).
func TestSeedTCCEnum(t *testing.T) {
	snap, probs := catalog.ApplyCatalog(nil, seed.Catalog())
	if len(probs) != 0 {
		t.Fatalf("проблемы применения сидов: %v", probs)
	}
	p, ok := snap.Parameter("TCC")
	if !ok {
		t.Fatal("TCC отсутствует")
	}
	want := []string{
		"П100", "П120", "П60", "П33", "МП0", "М33", "М47", "М75",
		"М150", "М220", "М330", "М470", "М750", "М700", "М1500", "М1300", "М2200",
		"Н10", "Н20", "Н30", "Н50", "Н70", "Н90",
		"±50", "±100", "±200", "+(33±30)",
		"C0G", "NP0", "U2J", "X5R", "X6S", "X7R", "X7S", "X8R", "Y5V", "Z5U",
	}
	if !slices.Equal(p.EnumValues, want) {
		t.Fatalf("TCC:\n got:  %v\n want: %v", p.EnumValues, want)
	}
	if p.Unit != "" || p.ValueType != catalog.ValueEnum {
		t.Fatalf("TCC: тип %s, единица %q", string(p.ValueType), p.Unit)
	}
}

// Enum номинальных рядов — ГОСТ 28884-90 / МЭК 60063 (03 §6.5,
// 07 §11): параметр многозначный в записи (серия может выпускаться
// в нескольких рядах по градациям допуска).
func TestSeedNominalRowEnum(t *testing.T) {
	snap, probs := catalog.ApplyCatalog(nil, seed.Catalog())
	if len(probs) != 0 {
		t.Fatalf("проблемы применения сидов: %v", probs)
	}
	p, ok := snap.Parameter("nominalRow")
	if !ok {
		t.Fatal("nominalRow отсутствует")
	}
	want := []string{"E3", "E6", "E12", "E24", "E48", "E96", "E192"}
	if !slices.Equal(p.EnumValues, want) {
		t.Fatalf("номинальные ряды:\n got:  %v\n want: %v", p.EnumValues, want)
	}
	if p.Unit != "" || p.ValueType != catalog.ValueEnum {
		t.Fatalf("nominalRow: тип %s, единица %q", string(p.ValueType), p.Unit)
	}
	if !p.AppliesTo(domain.KindResistor) || !p.AppliesTo(domain.KindCapacitor) || p.AppliesTo(domain.KindTransistor) {
		t.Errorf("nominalRow: применимость %v", p.Kinds)
	}
}

// Пин курирования градаций значимости (план 03 §5): точное множество
// кодов primary/tertiary сида (85 кодов; остальные 161 — secondary по
// умолчанию, без явного значения) и валидность всех значений. Осознанное
// изменение курирования — правка этого пина тем же изменением.
func TestSeedPriorityPin(t *testing.T) {
	snap, probs := catalog.ApplyCatalog(nil, seed.Catalog())
	if len(probs) != 0 {
		t.Fatalf("проблемы применения сидов: %v", probs)
	}
	primary := map[string]bool{
		// Транзисторы биполярные.
		"hfe": true, "fT": true, "Pout": true, "VceSat": true,
		// Полевые.
		"Idss": true, "gfs": true, "VgsOff": true, "VgsTh": true, "RdsOn": true,
		// Диоды.
		"Vf": true, "Ir": true, "trr": true, "Cratio": true,
		"Vz": true, "Iv": true, "Lambda": true,
		// Резисторы.
		"Rnom": true, "Tolerance": true, "Pnom": true,
		// Конденсаторы.
		"Cnom": true, "Vnom": true, "Ileak": true, "Esr": true, "VnomAc": true, "DF": true,
		// Реле.
		"VcoilNom": true, "VswitchMax": true, "IswitchMax": true,
		// Предельные данные первой необходимости.
		"VceoMax": true, "VcbMax": true, "IcMax": true, "IdMax": true,
		"PcMax": true, "PdMax": true, "VdsMax": true, "VrMax": true, "IfMax": true,
		"Pmax": true,
		// Климатический диапазон — фильтр первой очереди.
		"Temp": true, "opTemp": true,
		// part4: сборки и однопереходные (справочник 1989).
		"Vc1c2Max": true, "EtaUjt": true, "Rbb": true,
	}
	tertiary := map[string]bool{
		// Пост-тестовые деградационные (…Life/…Shelf-класс).
		"DFLife": true, "DFShelf": true, "EsrLife": true, "EsrShelf": true,
		"IleakLife": true, "IleakShelf": true, "DeltaClife": true, "DeltaCshelf": true,
		// Импульсный режим и узкоспециальные величины конденсаторов.
		"fPulse": true, "IPulseMax": true, "tWork": true, "tPause": true,
		"tHold": true, "tCharge": true, "tDischarge": true, "DeltaV": true,
		"endurancePulse": true, "dVdt": true, "Rdis": true,
		"Zratio": true, "Z0": true, "Rcoupling": true, "RinsCase": true, "Lnom": true,
		// Транзисторы: редко нормируемые.
		"Icer": true, "Ices": true, "VcbPulseMax": true, "VcePulseMax": true, "VebPulseMax": true,
		// part4: терции справочника 1989 (малосигнальные h-величины,
		// импульсные перенапряжения, узкоспециальные).
		"h12": true, "Cce": true, "Llead": true, "TCRbb": true,
		"RinPulse": true, "VcerPulseMax": true,
		"VdsPulseMax": true, "VgsPulseMax": true,
		"VgsQuadratic": true,
		// Резисторы: узкоспециальные.
		"Vnoise": true, "imbalance": true, "staticFrictionTorque": true, "switchAngle": true,
	}
	for _, p := range snap.Parameters {
		if p.Priority != "" && !p.Priority.Valid() {
			t.Errorf("%s: некорректная градация %q", p.Code, string(p.Priority))
		}
		if p.Priority == catalog.PriorityPrimary {
			if !primary[p.Code] {
				t.Errorf("%s: unexpected primary", p.Code)
			}
			delete(primary, p.Code)
		}
		if p.Priority == catalog.PriorityTertiary {
			if !tertiary[p.Code] {
				t.Errorf("%s: unexpected tertiary", p.Code)
			}
			delete(tertiary, p.Code)
		}
	}
	for code := range primary {
		t.Errorf("%s: ожидалась градация primary", code)
	}
	for code := range tertiary {
		t.Errorf("%s: ожидалась градация tertiary", code)
	}
}

// Выборочные сверки параметров и атрибутов по 03 §6, §10.
func TestSeedSpotChecks(t *testing.T) {
	snap, probs := catalog.ApplyCatalog(nil, seed.Catalog())
	if len(probs) != 0 {
		t.Fatalf("проблемы применения сидов: %v", probs)
	}
	check := func(code string) *catalog.ParameterDef {
		t.Helper()
		p, ok := snap.Parameter(code)
		if !ok {
			t.Fatalf("параметр %s отсутствует", code)
		}
		return p
	}
	if eta := check("Eta"); eta.Ceiling == nil || *eta.Ceiling != 100 {
		t.Errorf("Eta: потолок %v, ожидался 100", eta.Ceiling)
	}
	tmp := check("Temp")
	if tmp.ValueType != catalog.ValueLimits || !tmp.AllowNegative || tmp.ValidationRule != "" {
		t.Errorf("Temp: тип %s, отрицательные %v, правило %q — ожидался limits без правила",
			string(tmp.ValueType), tmp.AllowNegative, tmp.ValidationRule)
	}
	if !slices.Equal(tmp.Kinds, []domain.Kind{domain.KindTransistor, domain.KindDiode, domain.KindResistor, domain.KindRelay}) {
		t.Errorf("Temp: применимость %v", tmp.Kinds)
	}
	if df := check("DF"); df.ValueType != catalog.ValueLimits {
		t.Errorf("DF: тип %s — ожидался limits", string(df.ValueType))
	}
	if df := check("DF"); len(df.ConditionSets) != 2 ||
		len(df.ConditionSets[1].Items) != 2 ||
		df.ConditionSets[1].Items[0].Condition != "freq" || df.ConditionSets[1].Items[0].Mode != catalog.ModeRequired ||
		df.ConditionSets[1].Items[1].Condition != "temp" || df.ConditionSets[1].Items[1].Mode != catalog.ModeOptional {
		t.Errorf("DF: наборы %+v — ожидался второй с freq и опц. temp", df.ConditionSets)
	}
	if tcr := check("TCR"); tcr.ValueType != catalog.ValueLimits || !tcr.AllowNegative {
		t.Errorf("TCR: тип %s, отрицательные %v — ожидался limits с allow_negative",
			string(tcr.ValueType), tcr.AllowNegative)
	}
	if ifmax := check("IfMax"); len(ifmax.ConditionSets) != 1 || len(ifmax.ConditionSets[0].Items) != 1 ||
		ifmax.ConditionSets[0].Items[0].Condition != "temp" ||
		ifmax.ConditionSets[0].Items[0].Mode != catalog.ModeOptional {
		t.Errorf("IfMax: наборы %+v — ожидался один с опциональным temp", ifmax.ConditionSets)
	}
	if ac := check("AlphaC"); ac.ValueType != catalog.ValueLimits || !ac.AllowNegative {
		t.Errorf("AlphaC: тип %s, отрицательные %v — ожидался limits с allow_negative",
			string(ac.ValueType), ac.AllowNegative)
	}
	if end := check("endurance"); !end.AppliesTo(domain.KindResistor) || !end.AppliesTo(domain.KindCapacitor) ||
		end.AppliesTo(domain.KindTransistor) {
		t.Errorf("endurance: применимость %v", end.Kinds)
	}
	if ot := check("opTemp"); ot.ValueType != catalog.ValueLimits || !ot.AllowNegative ||
		!ot.AppliesTo(domain.KindCapacitor) || ot.AppliesTo(domain.KindResistor) {
		t.Errorf("opTemp: тип %s, отрицательные %v, применимость %v",
			string(ot.ValueType), ot.AllowNegative, ot.Kinds)
	}
	tolerance := check("Tolerance")
	if tolerance.ValueType != catalog.ValueLimits || !tolerance.AllowNegative {
		t.Errorf("Tolerance: тип %s, отрицательные %v — ожидался limits с allow_negative",
			string(tolerance.ValueType), tolerance.AllowNegative)
	}
	if !tolerance.AppliesTo(domain.KindResistor) || !tolerance.AppliesTo(domain.KindCapacitor) || tolerance.AppliesTo(domain.KindTransistor) {
		t.Errorf("Tolerance: применимость %v", tolerance.Kinds)
	}
	esr := check("Esr")
	if len(esr.ConditionSets) != 3 ||
		len(esr.ConditionSets[0].Items) != 1 ||
		esr.ConditionSets[0].Items[0].FixedValue == nil || *esr.ConditionSets[0].Items[0].FixedValue != 100000 ||
		len(esr.ConditionSets[1].Items) != 2 ||
		esr.ConditionSets[1].Items[0].Condition != "temp" || esr.ConditionSets[1].Items[0].Mode != catalog.ModeRequired ||
		esr.ConditionSets[1].Items[1].Condition != "freq" || esr.ConditionSets[1].Items[1].Mode != catalog.ModeOptional ||
		len(esr.ConditionSets[2].Items) != 1 ||
		esr.ConditionSets[2].Items[0].Condition != "freq" || esr.ConditionSets[2].Items[0].FixedValue != nil {
		t.Errorf("Esr: набор условий %+v — ожидались фикс. 100 кГц / temp+опц. freq / freq", esr.ConditionSets)
	}
	z := check("Z")
	if z.ValueType != catalog.ValueAtMost || len(z.ConditionSets) != 1 ||
		len(z.ConditionSets[0].Items) != 1 || z.ConditionSets[0].Items[0].Condition != "freq" {
		t.Errorf("Z: тип %s, наборы %+v — ожидался at_most с обязательным freq",
			string(z.ValueType), z.ConditionSets)
	}
	ep := check("endurancePulse")
	if ep.Unit != "" || ep.ValueType != catalog.ValueAtLeast {
		t.Errorf("endurancePulse: единица %q, тип %s — ожидался безразмерный at_least",
			ep.Unit, string(ep.ValueType))
	}
	// Пост-тестовые значения (part2): Life/Shelf — % от исходного, без
	// наборов условий; Zratio — безразмерный, temp обязательна.
	for _, code := range []string{"DFLife", "DFShelf", "IleakLife", "IleakShelf", "EsrLife", "EsrShelf"} {
		p := check(code)
		if p.Unit != "pct" || p.ValueType != catalog.ValueAtMost || len(p.ConditionSets) != 0 ||
			!p.AppliesTo(domain.KindCapacitor) || p.AppliesTo(domain.KindResistor) {
			t.Errorf("%s: единица %q, тип %s, наборы %+v, применимость %v",
				code, p.Unit, string(p.ValueType), p.ConditionSets, p.Kinds)
		}
	}
	zr := check("Zratio")
	if zr.Unit != "" || zr.ValueType != catalog.ValueAtMost || len(zr.ConditionSets) != 1 ||
		len(zr.ConditionSets[0].Items) != 2 ||
		zr.ConditionSets[0].Items[0].Condition != "temp" || zr.ConditionSets[0].Items[0].Mode != catalog.ModeRequired ||
		zr.ConditionSets[0].Items[1].Condition != "freq" || zr.ConditionSets[0].Items[1].Mode != catalog.ModeOptional {
		t.Errorf("Zratio: единица %q, тип %s, наборы %+v — ожидался безразмерный at_most с temp+опц. freq",
			zr.Unit, string(zr.ValueType), zr.ConditionSets)
	}
	// Импульсный режим плёночных (part3): dVdt — В/мкс, без условий;
	// Rins/TauIns — опц. Vnom; Rth — применимость расширена на конденсаторы.
	dv := check("dVdt")
	if dv.Unit != "V_per_us" || dv.ValueType != catalog.ValueAtMost || len(dv.ConditionSets) != 0 ||
		!dv.AppliesTo(domain.KindCapacitor) || dv.AppliesTo(domain.KindResistor) {
		t.Errorf("dVdt: единица %q, тип %s, наборы %+v, применимость %v",
			dv.Unit, string(dv.ValueType), dv.ConditionSets, dv.Kinds)
	}
	for _, code := range []string{"Rins", "TauIns"} {
		p := check(code)
		if len(p.ConditionSets) != 1 || len(p.ConditionSets[0].Items) != 1 ||
			p.ConditionSets[0].Items[0].Condition != "Vnom" ||
			p.ConditionSets[0].Items[0].Mode != catalog.ModeOptional {
			t.Errorf("%s: набор условий %+v — ожидался один с опциональным Vnom", code, p.ConditionSets)
		}
	}
	rth := check("Rth")
	if !rth.AppliesTo(domain.KindCapacitor) || !rth.AppliesTo(domain.KindTransistor) ||
		rth.AppliesTo(domain.KindRelay) || rth.Group != "limiting" {
		t.Errorf("Rth: группа %q, применимость %v", rth.Group, rth.Kinds)
	}
	pulse := check("IcPulseMax")
	if len(pulse.ConditionSets) != 1 || len(pulse.ConditionSets[0].Items) != 1 ||
		pulse.ConditionSets[0].Items[0].Mode != catalog.ModeRequired ||
		pulse.ConditionSets[0].Items[0].Condition != "pulse_duration" {
		t.Errorf("IcPulseMax: набор условий %+v", pulse.ConditionSets)
	}
	// Полевые транзисторы: собственные коды величин стока/затвора, без
	// пересечений с биполярными (03 §6.1–6.2).
	pdMax := check("PdMax")
	if pdMax.Unit != "mW" || pdMax.ValueType != catalog.ValueExact || len(pdMax.ConditionSets) != 0 ||
		!pdMax.AppliesTo(domain.KindTransistor) {
		t.Errorf("PdMax: %+v", pdMax)
	}
	idPulse := check("IdPulseMax")
	if len(idPulse.ConditionSets) != 1 || len(idPulse.ConditionSets[0].Items) != 1 ||
		idPulse.ConditionSets[0].Items[0].Mode != catalog.ModeRequired ||
		idPulse.ConditionSets[0].Items[0].Condition != "pulse_duration" {
		t.Errorf("IdPulseMax: набор условий %+v", idPulse.ConditionSets)
	}
	if s, _ := snap.Parameter("gfs"); s.Unit != "mA_per_V" || s.ValueType != catalog.ValueAtLeast ||
		len(s.ConditionSets) != 2 {
		t.Errorf("gfs: единица %q, тип %s, наборы %+v", s.Unit, string(s.ValueType), s.ConditionSets)
	}
	vgsOff := check("VgsOff")
	if !vgsOff.AllowNegative || vgsOff.ValueType != catalog.ValueLimits ||
		len(vgsOff.ConditionSets) != 1 || vgsOff.ConditionSets[0].Items[0].Condition != "Id" {
		t.Errorf("VgsOff: %+v", vgsOff)
	}
	// part4 (справочник 1989): переопределения и консолидации.
	if ft := check("fT"); ft.ValueType != catalog.ValueLimits || len(ft.ConditionSets) != 5 {
		t.Errorf("fT: тип %s, наборов %d — ожидался limits с пятью наборами", string(ft.ValueType), len(ft.ConditionSets))
	}
	if vbe := check("VbeTh"); vbe.ValueType != catalog.ValueLimits || len(vbe.ConditionSets) != 4 {
		t.Errorf("VbeTh: тип %s, наборов %d — ожидался limits с четырьмя наборами", string(vbe.ValueType), len(vbe.ConditionSets))
	}
	if h12 := check("h12"); h12.ValueType != catalog.ValueAtMost || len(h12.ConditionSets) != 2 ||
		h12.ConditionSets[0].Items[0].Condition != "Ie" || h12.ConditionSets[1].Items[0].Condition != "Ic" {
		t.Errorf("h12: %+v — ожидался один код с наборами ОБ и ОЭ", h12)
	}
	if idss := check("Idss"); idss.ValueType != catalog.ValueLimits ||
		len(idss.ConditionSets[0].Items) != 3 || idss.ConditionSets[0].Items[2].Condition != "temp" {
		t.Errorf("Idss: %+v — ожидался limits с опциональным temp", idss)
	}
	for _, code := range []string{"Ciss", "Crss"} {
		if p := check(code); len(p.ConditionSets) != 2 || p.ConditionSets[1].Items[0].FixedValue == nil {
			t.Errorf("%s: наборы %+v — ожидался второй с фиксированным Vds=0", code, p.ConditionSets)
		}
	}
	if gp := check("Gp"); len(gp.ConditionSets) != 2 || gp.ConditionSets[1].Items[0].Condition != "Vcb" {
		t.Errorf("Gp: наборы %+v — ожидался второй набор с Vcb", gp.ConditionSets)
	}
	if iebo := check("Iebo"); len(iebo.ConditionSets) != 2 || iebo.ConditionSets[1].Items[0].Condition != "Vbb" {
		t.Errorf("Iebo: наборы %+v — ожидался второй набор с Vbb", iebo.ConditionSets)
	}
	if ib := check("IbPulseMax"); len(ib.ConditionSets) != 1 ||
		ib.ConditionSets[0].Items[0].Condition != "pulse_duration" || ib.ConditionSets[0].Items[0].Mode != catalog.ModeRequired {
		t.Errorf("IbPulseMax: наборы %+v — импульсное предельное с обязательной длительностью", ib.ConditionSets)
	}
	if pin := check("PinPulseMax"); len(pin.ConditionSets) != 1 ||
		pin.ConditionSets[0].Items[0].Mode != catalog.ModeRequired {
		t.Errorf("PinPulseMax: наборы %+v", pin.ConditionSets)
	}
	if leak := check("IccLeak"); leak.Unit != "nA" ||
		len(leak.ConditionSets) != 1 || leak.ConditionSets[0].Items[0].Condition != "Vc1c2" {
		t.Errorf("IccLeak: %+v", leak)
	}
	if vbr := check("VcerMax"); len(vbr.ConditionSets) != 2 ||
		vbr.ConditionSets[0].Items[0].Condition != "Rbe" || vbr.ConditionSets[0].Items[0].Mode != catalog.ModeRequired {
		t.Errorf("VcerMax: наборы %+v", vbr.ConditionSets)
	}
	if c, ok := snap.Condition("Vgs"); !ok || c.Unit != "V" || !c.AllowNegative {
		t.Errorf("условие Vgs: %+v", c)
	}
	if c, ok := snap.Condition("Id"); !ok || c.Unit != "mA" || c.AllowNegative {
		t.Errorf("условие Id: %+v", c)
	}
	if u, ok := snap.Unit("nA"); !ok {
		t.Errorf("единица nA: %+v", u)
	}
	if u, _ := snap.Parameter("Vnoise"); u.Unit != "" {
		t.Errorf("Vnoise: единица %q (должна быть NULL)", u.Unit)
	}
	if cr, _ := snap.Parameter("Cratio"); cr.Unit != "" {
		t.Errorf("Cratio: единица %q (должна быть NULL)", cr.Unit)
	}
	// Реле: обмотка/контакты/времена (03 §6.10–§6.11); безусловные,
	// ток коммутации — в A, износостойкость — без единицы.
	for _, code := range []string{"VcoilNom", "Rcoil", "Pcoil", "Vpickup", "Vdropout",
		"Ipickup", "Rcontact", "tOperate", "tRelease", "tBounce", "Vtest",
		"enduranceElec", "enduranceMech", "VswitchMax", "IswitchMax"} {
		p := check(code)
		if !p.AppliesTo(domain.KindRelay) || p.AppliesTo(domain.KindTransistor) {
			t.Errorf("%s: применимость %v", code, p.Kinds)
		}
		if len(p.ConditionSets) != 0 {
			t.Errorf("%s: наборы условий %+v (должен быть безусловным)", code, p.ConditionSets)
		}
	}
	if p := check("IswitchMax"); p.Unit != "A" || p.Group != "limiting" || p.ValueType != catalog.ValueExact {
		t.Errorf("IswitchMax: единица %q, группа %q, тип %s", p.Unit, p.Group, string(p.ValueType))
	}
	if p := check("tOperate"); p.Unit != "ms" || p.ValueType != catalog.ValueAtMost {
		t.Errorf("tOperate: единица %q, тип %s", p.Unit, string(p.ValueType))
	}
	for _, code := range []string{"enduranceElec", "enduranceMech"} {
		if p := check(code); p.Unit != "" || p.Group != "electrical" {
			t.Errorf("%s: единица %q, группа %q", code, p.Unit, p.Group)
		}
	}
	if p := check("Rins"); !p.AppliesTo(domain.KindRelay) || !p.AppliesTo(domain.KindCapacitor) {
		t.Errorf("Rins: применимость %v", p.Kinds)
	}
	// Резисторы — предельные данные переменных/многосекционных и климат,
	// общие данные надёжности — все классы (03 §6.6, §6.12).
	for _, code := range []string{"imbalance", "endurance", "rotationAngle",
		"switchAngle", "staticFrictionTorque", "humidity"} {
		p := check(code)
		if p.Group != "limiting" || !p.AppliesTo(domain.KindResistor) || p.AppliesTo(domain.KindTransistor) {
			t.Errorf("%s: группа %q, применимость %v", code, p.Group, p.Kinds)
		}
	}
	for code, want := range map[string]struct {
		unit  string
		vt    catalog.ValueType
		conds int
	}{
		"imbalance":            {"dB", catalog.ValueAtMost, 0},
		"endurance":            {"", catalog.ValueAtLeast, 0},
		"rotationAngle":        {"deg", catalog.ValueAtLeast, 0},
		"switchAngle":          {"deg", catalog.ValueAtMost, 0},
		"staticFrictionTorque": {"mN_m", catalog.ValueAtMost, 0},
		"humidity":             {"pct", catalog.ValueAtMost, 1},
		"operatingLife":        {"h", catalog.ValueAtLeast, 1},
		"shelfLife":            {"yr", catalog.ValueAtLeast, 1},
		"hfe":                  {"", catalog.ValueLimits, 6},
		"h11":                  {"ohm", catalog.ValueLimits, 3},
	} {
		p := check(code)
		if p.Unit != want.unit || p.ValueType != want.vt || len(p.ConditionSets) != want.conds {
			t.Errorf("%s: единица %q, тип %s, наборы условий %+v", code, p.Unit, string(p.ValueType), p.ConditionSets)
		}
	}
	if p := check("humidity"); len(p.ConditionSets) != 1 || len(p.ConditionSets[0].Items) != 1 ||
		p.ConditionSets[0].Items[0].Condition != "temp" ||
		p.ConditionSets[0].Items[0].Mode != catalog.ModeOptional {
		t.Errorf("humidity: набор условий %+v", p.ConditionSets)
	}
	for _, code := range []string{"operatingLife", "shelfLife"} {
		p := check(code)
		if p.Group != "limiting" || len(p.Kinds) != 0 {
			t.Errorf("%s: группа %q, применимость %v", code, p.Group, p.Kinds)
		}
		if len(p.ConditionSets) != 1 || len(p.ConditionSets[0].Items) != 1 ||
			p.ConditionSets[0].Items[0].Condition != "temp" ||
			p.ConditionSets[0].Items[0].Mode != catalog.ModeOptional {
			t.Errorf("%s: набор условий %+v — ожидался один с опциональным temp", code, p.ConditionSets)
		}
	}
	for _, code := range []string{"massMax", "length", "width", "height", "diameter", "leadLength", "leadPitch", "leadDiameter", "shaftDiameter", "shaftLength"} {
		if p := check(code); p.ValidationRule != "cap_dimensions_form" || p.ValueType != catalog.ValueExact {
			t.Errorf("%s: правило %q, тип %s", code, p.ValidationRule, string(p.ValueType))
		}
	}
	// Группы: секции файла наполнения.
	sections := map[string]string{"electrical": "parameters", "limiting": "ratings", "dimensional": "dimensions"}
	for _, g := range snap.Groups {
		if sections[g.Code] != g.SectionName {
			t.Errorf("группа %s: секция %q", g.Code, g.SectionName)
		}
	}
	// Attributes: типы и привязки правил.
	attr := func(code string) *catalog.AttributeDef {
		t.Helper()
		a, ok := snap.Attribute(code)
		if !ok {
			t.Fatalf("атрибут %s отсутствует", code)
		}
		return a
	}
	if a := attr("functionalChar"); a.Type != catalog.AttrEnum ||
		!slices.Equal(a.EnumValues, []string{"А", "Б", "В", "linear", "logarithmic", "antilogarithmic"}) ||
		!a.AppliesTo(domain.KindResistor) || a.AppliesTo(domain.KindCapacitor) {
		t.Errorf("functionalChar: %+v", a)
	}
	// Конструктивные признаки переменных резисторов (03 §10):
	// число секций и вид конца вала — уровни записи/исполнения (D12);
	// секционность распространена и на конденсаторы (справочник 1983).
	if a := attr("sections"); a.Type != catalog.AttrInt || !a.AppliesTo(domain.KindResistor) ||
		!a.AppliesTo(domain.KindCapacitor) || a.AppliesTo(domain.KindTransistor) {
		t.Errorf("sections: %+v", a)
	}
	if a := attr("shaftEnd"); a.Type != catalog.AttrEnum || !a.AppliesTo(domain.KindResistor) ||
		!slices.Equal(a.EnumValues, []string{"slotted", "flatted", "plain", "threaded"}) {
		t.Errorf("shaftEnd: %+v", a)
	}
	// Вариант конструктивного исполнения (03 §7/§10): конденсаторы
	// и резисторы, уровни записи/исполнения — компонент ключа
	// уникальности ячейки матрицы cap_variant_matrix.
	if a := attr("caseVariant"); a.Type != catalog.AttrText ||
		!a.AppliesTo(domain.KindCapacitor) || !a.AppliesTo(domain.KindResistor) ||
		a.AppliesTo(domain.KindRelay) {
		t.Errorf("caseVariant: %+v", a)
	}
	if a := attr("polarized"); a.Type != catalog.AttrBool || a.AppliesTo(domain.KindResistor) {
		t.Errorf("polarized: %+v", a)
	}
	if a := attr("structure"); !a.AppliesTo(domain.KindTransistor) || !a.AppliesTo(domain.KindDiode) || a.AppliesTo(domain.KindResistor) {
		t.Errorf("structure: применимость %v", a.Kinds)
	}
	// Текстовые атрибуты-списки: заметки — локализуемый (ltext_list, D14),
	// ТУ — нотация (text_list); datasheetUrl упразднён (D13) — указатели
	// на документацию несут источники.
	if a := attr("notes"); a.Type != catalog.AttrLTextList || len(a.Kinds) != 0 {
		t.Errorf("notes: %+v", a)
	}
	if a := attr("spec"); a.Type != catalog.AttrTextList || len(a.Kinds) != 0 {
		t.Errorf("spec: %+v", a)
	}
	// Локализуемые тексты (D14): описательные атрибуты принимают варианты
	// по языкам; нотация (ТУ, заказные коды, варианты исполнения) остаётся
	// text/text_list.
	for _, code := range []string{"description", "structure", "technology", "package", "packageMaterial", "colorMarking", "pinout"} {
		if a := attr(code); a.Type != catalog.AttrLText {
			t.Errorf("%s: тип %s, ожидался ltext", code, a.Type)
		}
	}
	for _, code := range []string{"caseVariant", "orderCode"} {
		if a := attr(code); a.Type != catalog.AttrText {
			t.Errorf("%s: тип %s, ожидался text", code, a.Type)
		}
	}
	if a, ok := snap.Attribute("datasheetUrl"); ok {
		t.Errorf("datasheetUrl упразднён (D13), в сид: %+v", a)
	}
	// Атрибуты реле: enum-тип реле и контактная группа (03 §10).
	if a := attr("relayType"); a.Type != catalog.AttrEnum || !a.AppliesTo(domain.KindRelay) ||
		a.AppliesTo(domain.KindCapacitor) ||
		!slices.Equal(a.EnumValues, []string{"electromagnetic", "polarized", "reed", "solid_state", "latching"}) {
		t.Errorf("relayType: %+v", a)
	}
	if a := attr("contactForm"); a.Type != catalog.AttrEnum || !a.AppliesTo(domain.KindRelay) ||
		!slices.Equal(a.EnumValues, []string{
			"1З", "1Р", "1П", "2З", "2Р", "2П", "3П", "4П",
			"1A", "1B", "1C", "2A", "2B", "2C", "3C", "4C",
		}) {
		t.Errorf("contactForm: %+v", a)
	}
	for _, code := range []string{"yearFrom", "yearTo"} {
		if a := attr(code); a.ValidationRule != "year_range" || a.Type != catalog.AttrInt {
			t.Errorf("%s: %+v", code, a)
		}
	}
	if a := attr("description"); len(a.Kinds) != 0 {
		t.Errorf("description: применимость должна быть «все классы», задано %v", a.Kinds)
	}
}

// expectedBundleKeys — полное ожидаемое множество ключей бандлов i18n:
// коды сидов (классы, системы+описания, единицы имя+символ, условия,
// группы, параметры, атрибуты, правила), градации значимости параметров
// (реестр catalog.Priority), материалы domain.Materials и поля разбора
// domain.DesignationFieldCodes. Новая группа ключей бандла обязана
// расширять это множество тем же изменением.
func expectedBundleKeys(t *testing.T) map[string]bool {
	t.Helper()
	snap, probs := catalog.ApplyCatalog(nil, seed.Catalog())
	if len(probs) != 0 {
		t.Fatalf("проблемы применения сидов: %v", probs)
	}
	want := make(map[string]bool, 300)
	for _, p := range []catalog.Priority{catalog.PriorityPrimary, catalog.PrioritySecondary, catalog.PriorityTertiary} {
		want["parampriority."+string(p)] = true
	}
	for _, k := range snap.Kinds {
		want["kind."+string(k.Code)] = true
	}
	for _, s := range snap.Systems {
		want["system."+string(s.Code)] = true
		want["system."+string(s.Code)+".description"] = true
	}
	for _, u := range snap.Units {
		want["unit."+u.Code+".name"] = true
		want["unit."+u.Code+".symbol"] = true
	}
	for _, c := range snap.Categories {
		want["category."+c.Code] = true
	}
	for _, st := range snap.SourceTypes {
		want["sourcetype."+st.Code] = true
	}
	for _, c := range snap.Conditions {
		want["condition."+c.Code] = true
	}
	for _, g := range snap.Groups {
		want["group."+g.Code] = true
	}
	for _, p := range snap.Parameters {
		want["param."+p.Code] = true
	}
	for _, a := range snap.Attributes {
		want["attr."+a.Code] = true
	}
	for _, r := range snap.Rules {
		want["rule."+r.Code] = true
	}
	for _, m := range domain.Materials() {
		want["material."+m.Code] = true
	}
	for _, s := range domain.Subclasses() {
		want["subclass."+s.Code] = true
	}
	for _, a := range domain.Adjustments() {
		want["adjustment."+a.Code] = true
	}
	for _, f := range domain.DesignationFieldCodes() {
		want["field."+f] = true
	}
	return want
}

// Полнота бандлов i18n (D9): каждый ожидаемый ключ каталога имеет
// непустую строку в en (канонический) и ru; расширение каталога кодом —
// вместе с записями в бандлах в том же изменении.
func TestSeedI18nCompleteness(t *testing.T) {
	for key := range expectedBundleKeys(t) {
		if !i18n.HasString(i18n.En, key) {
			t.Errorf("бандл en: отсутствует ключ %q", key)
		}
		if !i18n.HasString(i18n.Ru, key) {
			t.Errorf("бандл ru: отсутствует ключ %q", key)
		}
	}
}

// Обратное направление полноты: каждый ключ бандла соответствует коду
// каталога — «сироты» (ключи без кода после удаления или переименования
// кода) не накапливаются.
func TestSeedI18nNoOrphans(t *testing.T) {
	want := expectedBundleKeys(t)
	for _, l := range i18n.Languages() {
		for _, k := range i18n.Keys(l) {
			if !want[k] {
				t.Errorf("бандл %s: ключ %q не соответствует ни одному коду каталога", string(l), k)
			}
		}
	}
}

// Названия enum-значений сидовых атрибутов (D14) — только данными, в
// бандлы не попадают: каждое enum-значение атрибута сида имеет название на
// всех языках реестра; названий самих определений сида в данных нет (они —
// бандлы, TestSeedI18nCompleteness). Enum-значения параметров (ТКЕ, ряды
// E) — нотация и названий не требуют.
func TestSeedEnumNames(t *testing.T) {
	snap, probs := catalog.ApplyCatalog(nil, seed.Catalog())
	if len(probs) != 0 {
		t.Fatalf("проблемы применения сидов: %v", probs)
	}
	for _, a := range snap.Attributes {
		if a.Type != catalog.AttrEnum {
			continue
		}
		for _, v := range a.EnumValues {
			names := snap.NamesOf(catalog.NameAttributes, a.Code, v, catalog.NameField)
			for _, l := range domain.Languages() {
				if names[string(l)] == "" {
					t.Errorf("%s = %q: нет названия на %s", a.Code, v, l)
				}
			}
		}
	}
	for _, r := range snap.Names {
		if r.Value == "" || r.Entity != catalog.NameAttributes {
			t.Errorf("название вне enum-значений атрибутов: %+v", r)
		}
	}
}

// Коды единиц сидов — латиница, locale-neutral (D9).
func TestSeedUnitCodesLatin(t *testing.T) {
	for _, u := range seed.Catalog().Units {
		for _, r := range u.Code {
			if r < '!' || r > '~' {
				t.Errorf("код единицы %q содержит не-ASCII символ %q", u.Code, string(r))
			}
		}
	}
}
