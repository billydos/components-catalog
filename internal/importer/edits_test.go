package importer

import (
	"slices"
	"strings"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

func testEdits(t *testing.T, factory configFactory) {
	app := openApp(t, factory)
	imp := New(app)
	ctx := t.Context()
	run := func(body string, dry bool, opts ...ImportOption) Report {
		t.Helper()
		rep, err := imp.Import(ctx, strings.NewReader(body), "edit.json", dry, opts...)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	apply := func(body string) Report {
		t.Helper()
		rep := run(body, false)
		if rep.HasIssues() {
			t.Fatalf("%s: %+v", body, rep.Issues)
		}
		return rep
	}
	repeat := func(body string) {
		t.Helper()
		cr, dr, _ := app.Revisions(ctx)
		rep := apply(body)
		c, d, err := app.Revisions(ctx)
		if err != nil || c != cr || d != dr || rep.Skipped != rep.Records || rep.CatalogApplied || rep.SourcesApplied {
			t.Fatalf("повтор изменил данные: %+v, %v", rep, err)
		}
	}
	apply(`{
 "catalog":{
  "parameter_groups":[{"code":"custom","section":"extra","name":{"en":"Custom"}}],
  "parameters":[{"code":"probe","group":"custom","value_type":"exact","unit":"V","kinds":["transistor"],"name":{"en":"Probe"},
   "condition_sets":[{"items":[{"condition":"freq","mode":"required","fixed_value":1000},{"condition":"temp","mode":"optional"}]}]}],
  "attributes":[{"code":"flag","type":"enum","enum_values":["a","b"],"name":{"en":"Flag"},"kinds":["transistor","diode"]}]},
 "sources":[{"code":"book","title":"Book","authors":["A","B"],"editors":["E"],"urls":["one"],"type":"handbook"},{"code":"paper","title":"Paper","type":"handbook"}],
 "transistors":[{"name":"КТ315А","extra":[{"parameter":"probe","value":2}],"attributes":{"flag":"a"},"sources":["book"],"manufacturers":["A"],"synonyms":["ТЕСТ1"],
 "parameters":[{"parameter":"hfe","min":40,"Ic":1,"Vce":10},{"parameter":"hfe","min":42,"Ic":2,"Vce":10}]},"КТ315Б"],
 "resistors":[{"name":"СП3-33","variants":[
  {"ratings":[{"parameter":"Pnom","value":0.125}]},
  {"label":"A","ratings":[{"parameter":"Pnom","value":0.25}],"dimensions":[{"parameter":"massMax","value":1}],"attributes":{"functionalChar":"А"}},
  {"label":"B","ratings":[{"parameter":"Pnom","value":0.5}]}]}]}`)
	const patch = `{
 "catalog":{
  "parameters":[{"code":"probe","name_add":{"ru":"Проба"},"kinds_add":["diode"],
   "condition_sets_add":[{"items":[{"condition":"temp","mode":"optional"},{"condition":"freq","mode":"required","fixed_value":1000}]},{"items":[{"condition":"Ic","mode":"required"}]}]}],
  "attributes":[{"code":"flag","kinds_remove":["diode"],"enum_values_add":["c"],"enum_values_remove":["b"],"enum_names_add":{"c":{"ru":"С"}}}]},
 "sources":[{"code":"book","authors_add":["C"],"authors_remove":["A"],"urls_add":["two"],"editors_remove":["E"]}],
 "transistors":[{"name":"КТ315А","manufacturers_add":["B"],"manufacturers_remove":["A"],"attributes_add":{"yearFrom":1970},
  "sources_add":[{"code":"paper","note":"page"}],"sources_remove":["book"],"synonyms_remove":["ТЕСТ1"],"synonyms_add":["ТЕСТ2"],"analogs_add":["КТ315Б"],
  "parameters_remove":[{"parameter":"hfe","Vce":10,"Ic":1}],"extra_add":[{"parameter":"probe","value":3,"Ic":1}]}],
 "resistors":[{"name":"СП3-33","variants_remove":[{"label":"B","expect":{"Pnom":0.5}}],
  "variants_add":[{"label":"C","ratings":[{"parameter":"Pnom","value":1}]}],
  "variants_update":[{"label":" A ","dimensions_remove":[{"parameter":"massMax"}],"dimensions_add":[{"parameter":"massMax","value":0.3}]}]}]}`
	if rep := run(patch, true); rep.HasIssues() || rep.Updated != 2 {
		t.Fatalf("предпросмотр: %+v", rep)
	}
	if rep := apply(patch); rep.Updated != 2 || !rep.CatalogApplied || !rep.SourcesApplied {
		t.Fatalf("запись: %+v", rep)
	}
	repeat(patch)
	snap, _ := app.Snapshot(ctx)
	p, _ := snap.Parameter("probe")
	if p.Unit != "V" || len(p.ConditionSets) != 2 || !p.AppliesTo(domain.KindDiode) || len(snap.NamesOf(catalog.DefinitionName(catalog.NameParameters, "probe", "name"))) != 2 {
		t.Fatalf("параметр: %+v", p)
	}
	book, err := app.Services().Sources.GetByCode(ctx, "book")
	if err != nil || book.Title != "Book" || !slices.Equal(book.Authors, []string{"B", "C"}) || len(book.Editors) != 0 || !slices.Equal(book.URLs, []string{"one", "two"}) {
		t.Fatalf("источник: %+v, %v", book, err)
	}
	card, _, err := app.Services().Devices.Get(ctx, domain.KindTransistor, "КТ315А")
	if err != nil || card.Version != 2 || len(card.Synonyms) != 1 || len(card.Analogs) != 1 || len(card.Sources) != 1 || card.Sources[0].Code != "paper" || len(card.Attributes) != 2 || len(card.Groups) != 2 || !slices.Equal(card.Manufacturers, []string{"B"}) {
		t.Fatalf("карточка: %+v, %v", card, err)
	}
	for _, g := range card.Groups {
		if g.Section == "parameters" && (len(g.Values) != 1 || *g.Values[0].Min != 42) || g.Section == "extra" && len(g.Values) != 2 {
			t.Fatalf("группа: %+v", g)
		}
	}
	resistor, _, err := app.Services().Devices.Get(ctx, domain.KindResistor, "СП3-33")
	if err != nil || len(resistor.Variants) != 3 || resistor.Variants[0].Label != "" || resistor.Variants[1].Label != "A" || resistor.Variants[2].Label != "C" || len(resistor.Variants[1].Attributes) != 1 || len(resistor.Variants[1].Groups) != 2 {
		t.Fatalf("исполнения: %+v, %v", resistor, err)
	}
	for _, g := range resistor.Variants[1].Groups {
		if g.Section == "dimensions" && *g.Values[0].Exact != 0.3 {
			t.Fatal(g)
		}
	}
	cr, dr, _ := app.Revisions(ctx)
	for _, bad := range []string{
		`{"resistors":[{"name":"СП3-33","variants_add":[{"ratings":[{"parameter":"Pnom","value":2}]}]}]}`,
		`{"resistors":[{"name":"СП3-33","variants_remove":[{"label":"A","expect":{"Pnom":1}}],"manufacturers_add":["X"]}]}`,
		`{"resistors":[{"name":"СП3-33","variants_update":[{"label":"missing"}]}]}`,
		`{"resistors":[{"name":"СП3-33","variants_update":[{"label":"A","ratings":[]}]}]}`,
		`{"resistors":[{"name":"СП3-33","variants_remove":["A"],"variants_update":[{"label":"A"}]}]}`,
		`{"resistors":[{"name":"СП3-33","variants_add":[{"label":"C","ratings":[{"parameter":"Pnom","value":2}]}]}]}`,
		`{"resistors":[{"name":"СП3-33","variants_add":[{"label":"D","ratings":[{"parameter":"Pnom","value":1}]}]}]}`,
		`{"transistors":[{"name":"КТ315А","attributes_add":{"flag":"c"},"analogs_remove":["КТ315Б"]}]}`,
		`{"transistors":[{"name":"КТ315А","manufacturers_add":[],"manufacturers":[]}]}`,
		`{"transistors":[{"name":"КТ315А","parameters_remove":[{"parameter":"hfe","min":42}]}]}`,
		`{"transistors":[{"name":"КТ315А","synonyms_remove":["ТЕСТ2"],"synonyms_add":["ТЕСТ2"]}]}`,
		`{"catalog":{"attributes":[{"code":"flag","enum_values_remove":["a"]}]}}`,
		`{"catalog":{"attributes":[{"code":"flag","kinds_remove":["transistor"]}]}}`,
		`{"catalog":{"parameters":[{"code":"probe","name_remove":["en"]}]}}`,
		`{"catalog":{"parameters":[{"code":"probe","name_add":{"ru":"Другое"}}]}}`,
		`{"catalog":{"parameters":[{"code":"probe","condition_sets":[],"condition_sets_add":[]}]}}`,
		`{"sources":[{"code":"book","urls_remove":["one"],"urls_add":["one"]}]}`,
	} {
		if rep := run(bad, false, WithForce()); !rep.HasIssues() {
			t.Errorf("принято: %s", bad)
		}
	}
	if c, d, _ := app.Revisions(ctx); c != cr || d != dr {
		t.Fatal("ошибки изменили ревизии")
	}
	const fixed = `{"catalog":{"parameters":[{"code":"probe",
 "condition_sets_remove":[{"items":[{"condition":"temp","mode":"optional"},{"condition":"freq","mode":"required","fixed_value":1000}]}],
 "condition_sets_add":[{"items":[{"condition":"freq","mode":"required","fixed_value":2000}]}]}]}}`
	if rep := run(fixed, false); len(rep.Issues) != 1 || rep.Issues[0].Code != domain.CodeFixedValueChanged {
		t.Fatalf("защита: %+v", rep)
	}
	if rep := run(fixed, false, WithForce()); rep.HasIssues() || !rep.CatalogApplied || len(rep.Warnings) != 1 {
		t.Fatalf("подтверждение: %+v", rep)
	}
	repeat(fixed)

	const translations = `{"catalog":{
 "units":[{"code":"V","symbol_remove":["ru"]}],
 "designation_systems":[{"code":"gost","description_remove":["ru"]}],
 "parameters":[{"code":"probe","name_remove":["ru"]}],
 "attributes":[{"code":"flag","enum_names_remove":{"c":["ru"]}}]}}`
	apply(translations)
	repeat(translations)
	const restore = `{"catalog":{
 "units":[{"code":"V","symbol_add":{"ru":"В"}}],
 "designation_systems":[{"code":"gost","description_add":{"ru":"Система ГОСТ"}}],
 "parameters":[{"code":"probe","name_add":{"ru":"Проба"}}],
 "attributes":[{"code":"flag","enum_names_add":{"c":{"ru":"С"}}}]}}`
	apply(restore)
	repeat(restore)
	snap, err = app.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[catalog.NameKey]string{
		catalog.DefinitionName(catalog.NameUnits, "V", catalog.SymbolField):           "В",
		catalog.DefinitionName(catalog.NameSystems, "gost", catalog.DescriptionField): "Система ГОСТ",
		catalog.DefinitionName(catalog.NameParameters, "probe", catalog.NameField):    "Проба",
		catalog.EnumValueName(catalog.NameAttributes, "flag", "c"):                    "С",
	} {
		if got := snap.NamesOf(key)["ru"]; got != want {
			t.Errorf("%+v: %q, нужно %q", key, got, want)
		}
	}
}

func TestEditSequence(t *testing.T) {
	app := openApp(t, memoryConfig)
	imp := New(app)
	const doc = `{"transistors":[
 {"name":"КТ315А","synonyms_add":["КТ315В"],"analogs_add":["КТ315Б"]},
 {"name":"КТ315Б","analogs_add":["КТ315А"]} ]}`
	const follow = `{"transistors":[
 {"name":"КТ315А","synonyms_remove":["КТ315В"]},
 {"name":"КТ315А","attributes_add":{"yearFrom":1970}},
 {"name":"КТ315А","attributes_add":{"yearFrom":1971}},
 {"name":"КТ315А","attributes_add":{"yearFrom":1970}},
 {"name":"КТ315Б","synonyms_add":["КТ315В"]}]}`
	for _, body := range []string{doc, follow} {
		for _, dry := range []bool{true, false} {
			rep, err := imp.Import(t.Context(), strings.NewReader(body), "edit.json", dry)
			if err != nil {
				t.Fatal(err)
			}
			if body == doc && (rep.HasIssues() || rep.Added != 2) || body == follow && (rep.Rejected != 1 || rep.Updated != 3 || rep.Skipped != 1 || rep.Issues[0].Code != domain.CodeAddConflict) {
				t.Fatalf("dry=%v: %+v", dry, rep)
			}
		}
	}
}

func TestEditFormats(t *testing.T) {
	app := openApp(t, memoryConfig)
	imp := New(app)
	ctx := t.Context()
	const initial = `transistors:
  - name: "PROBE1"
    system: other
    fields_add:
      material: si
      subclass: bjt
resistors:
  - name: "СП3-33"
    parameters_add:
      - parameter: nominalRow
        text: E12
      - parameter: nominalRow
        text: E24
`
	rep, err := imp.Import(ctx, strings.NewReader(initial), "edits.yaml", false)
	if err != nil || rep.Added != 2 || rep.HasIssues() {
		t.Fatalf("yaml: %+v, %v", rep, err)
	}
	const patch = `{"transistors":{"name":"PROBE1","system":"other","fields_remove":["material"]}}
{"resistors":{"name":"СП3-33","parameters_remove":[{"parameter":"nominalRow","text":"E12"}]}}
`
	for _, n := range []int{2, 0} {
		rep, err = imp.Import(ctx, strings.NewReader(patch), "edits.ndjson", false)
		if err != nil || rep.Updated != n || rep.HasIssues() {
			t.Fatalf("ndjson: %+v, %v", rep, err)
		}
	}
	card, _, err := app.Services().Devices.Get(ctx, domain.KindTransistor, "PROBE1")
	if err != nil {
		t.Fatal(err)
	}
	_, material := card.FieldByName("material")
	_, subclass := card.FieldByName("subclass")
	if material || !subclass {
		t.Fatalf("поля после удаления: %+v", card.Fields)
	}
	card, _, err = app.Services().Devices.Get(ctx, domain.KindResistor, "СП3-33")
	if err != nil || len(card.Groups) != 1 || len(card.Groups[0].Values) != 1 || *card.Groups[0].Values[0].Text != "E24" {
		t.Fatalf("ряд: %+v, %v", card, err)
	}
}
