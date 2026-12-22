package importer

import (
	"strings"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

func TestEditEnumNameRemoval(t *testing.T) {
	app := openApp(t, memoryConfig)
	imp := New(app)
	ctx := t.Context()
	run := func(fields string) Report {
		t.Helper()
		body := `{"catalog":{"parameters":[{"code":"nominalRow",` + fields + `}]}}`
		rep, err := imp.ImportCatalogFile(ctx, strings.NewReader(body), "edit.json", false)
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}
	const remove = `"enum_values_remove":["E3"],"enum_names_remove":{"E3":["ru"]}`
	for _, step := range []struct {
		fields string
		change bool
	}{
		{fields: `"enum_names_add":{"E3":{"en":"Series","ru":"Ряд"}}`, change: true},
		{fields: remove, change: true},
		{fields: remove, change: false},
		{fields: `"enum_names_remove":{"E3":["en"]}`, change: false},
	} {
		if rep := run(step.fields); rep.HasIssues() || rep.CatalogApplied != step.change {
			t.Fatalf("%s: %+v", step.fields, rep)
		}
	}
	for _, fields := range []string{
		`"enum_names_add":{"E3":{"en":"Series"}}`,
		`"enum_names_remove":{"E3":["xx"]}`,
	} {
		if rep := run(fields); !rep.HasIssues() || rep.CatalogApplied {
			t.Fatalf("принята недопустимая правка: %s", fields)
		}
	}
	if rep := run(`"enum_values_add":["E3"]`); rep.HasIssues() || !rep.CatalogApplied {
		t.Fatalf("возврат значения: %+v", rep)
	}
	snap, err := app.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if names := snap.NamesOf(catalog.EnumValueName(catalog.NameParameters, "nominalRow", "E3")); len(names) != 0 {
		t.Fatalf("после возврата значения остались старые переводы: %v", names)
	}
}

func TestLegacyEditSectionNames(t *testing.T) {
	for _, key := range []string{"parameters_add", "ratings_remove", "variants_update", "manufacturers_add"} {
		t.Run(key, func(t *testing.T) {
			// До появления операций это было допустимое имя секции.
			base := testSnapshot(t).Clone()
			group := catalog.GroupDef{Code: "legacy", SectionName: key}
			if _, problems := catalog.ApplyCatalog(base, catalog.Input{Groups: []catalog.GroupDef{group}}); len(problems) == 0 {
				t.Fatal("разрешена новая коллизия")
			}
			legacy := base.Clone()
			legacy.Groups = append(legacy.Groups, group)
			snap, problems := catalog.ApplyCatalog(legacy, catalog.Input{Units: []catalog.UnitDef{{Code: "testUnit"}}})
			if len(problems) != 0 {
				t.Fatalf("прежняя коллизия мешает правке единицы: %v", problems)
			}
			if _, ok := snap.Unit("testUnit"); !ok {
				t.Fatal("единица не добавлена")
			}
			for _, body := range []string{
				`{"name":"СП3-33","` + key + `":[]}`,
				`{"name":"СП3-33","variants":[{"label":"A","` + key + `":[]}]}`,
				`{"name":"СП3-33","variants_update":[{"label":"A","` + key + `":[]}]}`,
			} {
				_, err := ReadRecordJSON([]byte(body), snap)
				if de, ok := domain.AsError(err); !ok || de.MsgID != domain.MsgMetaGroupSectionReserved {
					t.Errorf("неоднозначный ключ в %s: %v", body, err)
				}
			}
			group.SectionName = "extra"
			fixed, problems := catalog.ApplyCatalog(snap, catalog.Input{Groups: []catalog.GroupDef{group}})
			if len(problems) != 0 {
				t.Fatalf("смена имени секции: %v", problems)
			}
			body := `{"name":"СП3-33","` + key + `":[]}`
			if _, err := ReadRecordJSON([]byte(body), fixed); err != nil {
				t.Fatalf("операция после устранения коллизии: %v", err)
			}
		})
	}
}

func TestEditSectionNameBeforeBase(t *testing.T) {
	// В старой базе extra_add допустима, пока нет группы с именем extra.
	base := testSnapshot(t).Clone()
	base.Groups = append(base.Groups, catalog.GroupDef{Code: "legacy", SectionName: "extra_add"})
	in := catalog.Input{Groups: []catalog.GroupDef{{Code: "new", SectionName: "extra"}}}
	_, problems := catalog.ApplyCatalog(base, in)
	if len(problems) != 1 || problems[0].MsgID != domain.MsgMetaGroupSectionReserved {
		t.Fatalf("не обнаружена новая коллизия: %v", problems)
	}
}
