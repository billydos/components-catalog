package importer

import (
	"strings"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

func testCatalogCompatibility(t *testing.T, factory configFactory) {
	app := openApp(t, factory)
	ctx := t.Context()
	imp := New(app)
	// gainProbe вводится самим файлом. У одного исполнения задана
	// частота, у второго необязательное условие пропущено.
	const records = `{
		"catalog":{"parameters":[{"code":"gainProbe","group":"electrical","value_type":"exact",
			"name":{"en":"probe gain"},"condition_sets":[{"items":[{"condition":"freq","mode":"optional"}]}]}]},
		"transistors":[
			{"name":"КТ315А","parameters":[
				{"parameter":"hfe","min":40,"Ic":1,"Vce":10,"temp":-20},
				{"parameter":"hfe","min":42,"Ic":2,"Vce":10}]},
			{"name":"КТ315Б","parameters":[{"parameter":"hfe","min":40,"Ic":1,"Vce":10}]}],
		"resistors":[{"name":"СП3-33","variants":[
			{"label":"24","parameters":[{"parameter":"gainProbe","value":2,"freq":1000}],
				"attributes":{"functionalChar":"А"},"ratings":[{"parameter":"Pnom","value":0.125}]},
			{"label":"28","parameters":[{"parameter":"gainProbe","value":3}],
				"attributes":{"functionalChar":"Б"},"ratings":[{"parameter":"Pnom","value":0.25}]}]}]}`
	rep, err := imp.Import(ctx, strings.NewReader(records), "cards.json", false)
	if err != nil || rep.HasIssues() || rep.Added != 3 {
		t.Fatalf("записи: %+v, %v", rep, err)
	}
	cr, dr, err := app.Revisions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const change = `{"catalog":{
		"conditions":[{"code":"caseTemp","unit":"degC","allow_negative":true,"name":{"en":"case temperature"}}],
		"parameters":[{"code":"hfe","group":"electrical","value_type":"limits","kinds":["transistor"],
		"condition_sets":[{"items":[{"condition":"caseTemp","mode":"optional"}]}]}]}}`
	for _, tc := range []struct {
		name  string
		input string
		want  []string
	}{
		{"Conditions", change, []string{"hfe", "Ic=1", "Vce=10", "КТ315А", "КТ315Б", "affected records: 2"}},
		{"InactiveConditions", strings.Replace(change, `"code":"hfe"`, `"code":"hfe","is_active":false`, 1),
			[]string{"hfe", "Vce=10", "КТ315А", "КТ315Б"}},
		{"ConditionSign", `{"catalog":{"conditions":[{"code":"temp","unit":"degC","allow_negative":false}]}}`, []string{"hfe", "temp=-20", "КТ315А"}},
		{"CustomRequired", `{"catalog":{"parameters":[{"code":"gainProbe","group":"electrical","value_type":"exact",
			"condition_sets":[{"items":[{"condition":"freq","mode":"required"}]}]}]}}`, []string{"gainProbe", "СП3-33"}},
		{"CustomFixed", `{"catalog":{"parameters":[{"code":"gainProbe","group":"electrical","value_type":"exact",
			"condition_sets":[{"items":[{"condition":"freq","mode":"required","fixed_value":2000}]}]}]}}`, []string{"gainProbe", "freq=1000", "СП3-33"}},
		{"VariantCeiling", `{"catalog":{"parameters":[{"code":"Pnom","group":"limiting","unit":"W","value_type":"exact","ceiling":0.2}]}}`, []string{"Pnom", "СП3-33"}},
		{"VariantType", `{"catalog":{"parameters":[{"code":"Pnom","group":"limiting","unit":"W","value_type":"at_most"}]}}`, []string{"Pnom", "СП3-33"}},
		{"VariantEnum", `{"catalog":{"attributes":[{"code":"functionalChar","type":"enum","enum_values":["А"]}]}}`, []string{"functionalChar", "Б", "СП3-33"}},
		{"InactiveVariantEnum", `{"catalog":{"attributes":[{"code":"functionalChar","type":"enum","enum_values":["А"],"is_active":false}]}}`, []string{"functionalChar", "Б", "СП3-33"}},
		{"VariantKind", `{"catalog":{"attributes":[{"code":"functionalChar","type":"enum","enum_values":["А","Б"],"kinds":["diode"]}]}}`, []string{"functionalChar", "СП3-33"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var preview string
			for _, dry := range []bool{true, false} {
				rep, err := imp.ImportCatalogFile(ctx, strings.NewReader(tc.input), "change.json", dry)
				if err != nil || rep.CatalogApplied || !rep.HasIssues() {
					t.Fatalf("dry=%v: %+v, %v", dry, rep, err)
				}
				for _, issue := range rep.Issues {
					if issue.MsgID != domain.MsgMetaStoredConflict {
						t.Fatalf("проблема каталога: %+v", issue)
					}
				}
				msg := strings.Join(issueMessages(rep.Issues), "\n")
				for _, part := range tc.want {
					if !strings.Contains(msg, part) {
						t.Errorf("нет %q в %q", part, msg)
					}
				}
				if !dry && msg != preview {
					t.Errorf("разные проблемы: %q, %q", preview, msg)
				}
				preview = msg
				// Даже при подтверждении смены константы явно заданное
				// несовместимое значение остаётся ошибкой.
				forced, err := imp.ImportCatalogFile(ctx, strings.NewReader(tc.input), "change.json", dry, WithForce())
				if err != nil || forced.CatalogApplied || !forced.HasIssues() || len(forced.Warnings) != 0 ||
					forced.Issues[0].Code != domain.CodeInvalidImportFile {
					t.Fatalf("force, dry=%v: %+v, %v", dry, forced, err)
				}
			}
		})
	}

	snap, err := app.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := snap.Parameter("hfe")
	if _, added := snap.Condition("caseTemp"); added || !ok || len(p.ConditionSets) != 6 {
		t.Fatal("изменился каталог")
	}
	bad := *p
	bad.ConditionSets = nil
	if changed, err := app.Services().Catalog.Import(ctx, catalog.Input{Parameters: []catalog.ParameterDef{bad}}); changed || err == nil || !strings.Contains(err.Error(), "КТ315А") {
		t.Fatalf("прямой импорт: %v, %v", changed, err)
	}
	if c, d, err := app.Revisions(ctx); err != nil || c != cr || d != dr {
		t.Fatalf("ревизии после отказа: %d, %d, %v", c, d, err)
	}
	// Сохраняем единственный используемый набор и расширяем его.
	compatible := strings.Replace(change, `{"condition":"caseTemp"`, `{"condition":"Ic","mode":"required"},{"condition":"Vce","mode":"required"},{"condition":"temp","mode":"optional"},{"condition":"caseTemp"`, 1)
	for _, dry := range []bool{true, false} {
		rep, err := imp.ImportCatalogFile(ctx, strings.NewReader(compatible), "ok.json", dry)
		if err != nil || rep.HasIssues() || rep.CatalogApplied == dry {
			t.Fatalf("совместимая замена: %+v, %v", rep, err)
		}
	}
	edit := strings.Replace(records, `"min":40`, `"min":41,"caseTemp":25`, 1)
	rep, err = imp.Import(ctx, strings.NewReader(edit), "edit.json", false)
	if err != nil || rep.HasIssues() || rep.Updated != 1 || rep.Skipped != 2 {
		t.Fatalf("изменение записи: %+v, %v", rep, err)
	}
}

func testCatalogForce(t *testing.T, factory configFactory) {
	app := openApp(t, factory)
	ctx := t.Context()
	imp := New(app)
	const input = `{
	  "catalog":{
		"conditions":[{"code":"bias","unit":"V","name":{"en":"bias voltage"}}],
		"parameters":[{"code":"testCurrent","group":"electrical","unit":"mA","value_type":"exact",
		  "name":{"en":"test current"},"condition_sets":[{"items":[
			{"condition":"bias","mode":"required","fixed_value":10},
			{"condition":"pulse_duration","mode":"optional"}]}]}],
		"attributes":[{"code":"probeLength","type":"number","unit":"mm","name":{"en":"probe length"}}]},
	  "resistors":[{"name":"СП3-33","variants":[
		{"label":"A","parameters":[{"parameter":"testCurrent","value":2,"pulse_duration":1000}],
		  "attributes":{"probeLength":15},"ratings":[{"parameter":"Pnom","value":1}]},
		{"label":"B","parameters":[{"parameter":"testCurrent","value":5}],
		  "attributes":{"probeLength":20},"ratings":[{"parameter":"Pnom","value":2}]}]}]}`
	rep, err := imp.Import(ctx, strings.NewReader(input), "initial.json", false)
	if err != nil || rep.HasIssues() || !rep.CatalogApplied || rep.Added != 1 || len(rep.Warnings) != 0 {
		t.Fatalf("создание: %+v, %v", rep, err)
	}
	cr, dr, err := app.Revisions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const change = `{"catalog":{
		"conditions":[{"code":"bias","unit":"mV"},{"code":"pulse_duration","unit":"ms"}],
		"parameters":[{"code":"testCurrent","group":"electrical","unit":"A","value_type":"exact",
		  "condition_sets":[{"items":[{"condition":"bias","mode":"required","fixed_value":5},
		    {"condition":"pulse_duration","mode":"optional"}]}]}],
		"attributes":[{"code":"probeLength","type":"number"}]}}`
	apply := func(text string, dry bool, opts ...ImportOption) Report {
		t.Helper()
		r, err := imp.ImportCatalogFile(ctx, strings.NewReader(text), "change.json", dry, opts...)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// Обычный прогон и ключ из самого документа не разрешают смену смысла.
	for _, text := range []string{change, strings.Replace(change, `{"catalog"`, `{"force":true,"catalog"`, 1)} {
		for _, dry := range []bool{true, false} {
			r := apply(text, dry)
			if !r.HasIssues() || r.CatalogApplied || len(r.Warnings) != 0 {
				t.Fatalf("без подтверждения: %+v", r)
			}
		}
	}
	unknown := strings.Replace(change, `"mV"`, `"notAUnit"`, 1)
	nested := strings.Replace(change, `"items":`, `"force":true,"items":`, 1)
	if r := apply(nested, false, WithForce()); !r.HasIssues() || r.CatalogApplied || r.Issues[0].MsgID != domain.MsgImportCatalogUnknownField {
		t.Fatalf("посторонний ключ набора условий: %+v", r)
	}
	if r := apply(unknown, false, WithForce()); !r.HasIssues() || r.CatalogApplied || len(r.Warnings) != 0 {
		t.Fatalf("нарушение метасхемы: %+v", r)
	}
	dry := apply(change, true, WithForce())
	if dry.HasIssues() || dry.CatalogApplied || len(dry.Warnings) != 5 {
		t.Fatalf("прогноз: %+v", dry)
	}
	if c, d, err := app.Revisions(ctx); err != nil || c != cr || d != dr {
		t.Fatalf("ревизии до применения: %d %d %v", c, d, err)
	}
	actual := apply(change, false, WithForce())
	if actual.HasIssues() || !actual.CatalogApplied || len(actual.Warnings) != len(dry.Warnings) {
		t.Fatalf("применение: %+v", actual)
	}
	for i, w := range actual.Warnings {
		if w.Message != dry.Warnings[i].Message || w.Code != dry.Warnings[i].Code ||
			!strings.Contains(w.Message, "affected records: 1") || !strings.Contains(w.Message, "СП3-33") {
			t.Errorf("предупреждение: %+v", w)
		}
	}
	msg := strings.Join(issueMessages(actual.Warnings), "\n")
	for _, part := range []string{"{bias=10}", "{bias=5}", "mA to A", "V to mV", "us to ms", "mm to ∅"} {
		if !strings.Contains(msg, part) {
			t.Errorf("нет %q в %q", part, msg)
		}
	}
	if r := apply(change, false, WithForce()); r.HasIssues() || r.CatalogApplied || len(r.Warnings) > 0 {
		t.Fatalf("повтор: %+v", r)
	}
	if c, d, err := app.Revisions(ctx); err != nil || c != cr+1 || d != dr {
		t.Fatalf("ревизии после применения: %d %d %v", c, d, err)
	}
}

// testCatalogLateConflict создаёт измерение после проверки файла, но до
// фиксации каталога. Прежняя секция ratings остаётся действующей, новый
// тип источника из отклонённого каталога недоступен.
func testCatalogLateConflict(t *testing.T, factory configFactory) {
	const cat = `"catalog":{"conditions":[{"code":"Ic","unit":"A"}],
		"parameter_groups":[{"code":"limiting","section":"watts"}],
		"source_types":[{"code":"audit","name":{"en":"audit"}}]}`
	const sources = `"sources":[{"code":"one","type":"audit","title":"book"}]`
	const card = `{"name":"КТ315Б","ratings":[{"parameter":"VceoMax","value":20}]}`
	for _, name := range []string{"change.json", "change.ndjson"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			imp := New(openApp(t, factory))
			input := "{" + cat + "," + sources + `,"transistors":[` + card + "]}"
			if name == "change.ndjson" {
				input = "{" + strings.ReplaceAll(cat, "\n", "") + "}\n{" + sources + "}\n" + `{"transistors":` + card + "}"
			}
			insert := WithProgress(func(p Progress) {
				if p.Applied != 0 {
					return
				}
				const other = `{"transistors":[{"name":"КТ315А","parameters":[{"parameter":"hfe","min":40,"Ic":1}]}]}`
				if rep, err := imp.Import(ctx, strings.NewReader(other), "other.json", false); err != nil || rep.Added != 1 {
					t.Fatalf("конкурентная запись: %+v, %v", rep, err)
				}
			})
			rep, err := imp.Import(ctx, strings.NewReader(input), name, false, insert)
			if err != nil || rep.CatalogApplied || rep.SourcesApplied || rep.Added != 1 || rep.Rejected != 0 ||
				len(rep.Warnings) != 0 || len(rep.Issues) != 2 || rep.Issues[0].Code != domain.CodeUnitChanged ||
				rep.Issues[1].Code != domain.CodeUnknownSource {
				t.Fatalf("поздний конфликт: %+v, %v", rep, err)
			}
		})
	}
}
