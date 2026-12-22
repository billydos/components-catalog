package importer

import (
	"strings"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

func TestAttributeRemovalUsesExactCode(t *testing.T) {
	app := openApp(t, memoryConfig)
	ctx := t.Context()
	// Определения из Go API могут отличаться пробелом в начале кода.
	const code = " yearFrom"
	_, err := app.Services().Catalog.Import(ctx, catalog.Input{
		Attributes: []catalog.AttributeDef{{Code: code, Type: catalog.AttrText, Active: true}},
		Names: map[catalog.NameKey]catalog.Localized{
			catalog.DefinitionName(catalog.NameAttributes, code, catalog.NameField): {"en": "probe"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	const input = `{"transistors":[
		{"name":"КТ315А","attributes_add":{"yearFrom":1970," yearFrom":"probe"}},
		{"name":"КТ315А","attributes_remove":[" yearFrom"]}
	]}`
	rep, err := New(app).Import(ctx, strings.NewReader(input), "attributes.json", false)
	if err != nil || rep.Added != 1 || rep.Updated != 1 {
		t.Fatalf("импорт %+v, %v", rep, err)
	}
	card, ok, err := app.Services().Devices.Get(ctx, domain.KindTransistor, "КТ315А")
	if err != nil || !ok || len(card.Attributes) != 1 || card.Attributes[0].Code != "yearFrom" {
		t.Fatalf("удалён другой атрибут %+v, %v", card, err)
	}
}

func TestNumericTextCannotBroadenSelector(t *testing.T) {
	app := openApp(t, memoryConfig)
	ctx := t.Context()
	imp := New(app)
	const initial = `{"resistors":[{
		"name":"СП3-33",
		"dimensions":[{"parameter":"massMax","value":2}],
		"variants":[{"label":"A","ratings":[{"parameter":"Pnom","value":1}],
			"dimensions":[{"parameter":"massMax","value":3}]}]
	}]}`
	if rep, err := imp.Import(ctx, strings.NewReader(initial), "initial.json", false); err != nil || rep.Added != 1 {
		t.Fatalf("создание %v, %v", rep.Issues, err)
	}
	for _, tc := range []struct {
		name string
		body string
	}{
		{"запись", `"dimensions_remove":[{"parameter":"massMax","text":100}]`},
		{"исполнение", `"variants_update":[{"label":"A","dimensions_remove":[{"parameter":"massMax","text":100}]}]`},
		{"добавление", `"dimensions_add":[{"parameter":"length","value":1,"text":100}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"resistors":[{"name":"СП3-33","manufacturers_add":["X"],` + tc.body + `}]}`
			for _, dry := range []bool{true, false} {
				rep, err := imp.Import(ctx, strings.NewReader(body), "edit.json", dry)
				if err != nil || rep.Rejected != 1 || len(rep.Issues) != 1 || rep.Issues[0].MsgID != domain.MsgImportValueTextString {
					t.Fatalf("dry=%v, %+v, %v", dry, rep, err)
				}
			}
			card, ok, err := app.Services().Devices.Get(ctx, domain.KindResistor, "СП3-33")
			if err != nil || !ok || card.Version != 1 || len(card.Manufacturers) != 0 ||
				len(card.Groups) != 1 || len(card.Variants) != 1 || len(card.Variants[0].Groups) != 2 {
				t.Fatalf("значения изменились %+v, %v", card, err)
			}
		})
	}
}
