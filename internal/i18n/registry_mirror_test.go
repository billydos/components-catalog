package i18n_test

import (
	"slices"
	"testing"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
	"github.com/billydos/components-catalog/internal/i18n"
)

// Реестр кодов языков данных (domain) и реестр языков бандлов (i18n) —
// один и тот же набор в одном порядке: i18n не импортирует domain, поэтому
// соответствие закреплено пин-тестом. Новый язык — кодом в обоих реестрах.
func TestLanguageRegistriesMirror(t *testing.T) {
	var codes []i18n.Language
	for _, l := range domain.Languages() {
		codes = append(codes, i18n.Language(l))
	}
	if !slices.Equal(codes, i18n.Languages()) {
		t.Errorf("реестры языков разошлись: domain %v, i18n %v", codes, i18n.Languages())
	}
	if i18n.En != i18n.Language(domain.LanguageEn) {
		t.Errorf("канонический язык domain %q ≠ i18n %q", domain.LanguageEn, i18n.En)
	}
}

// Имена подразделов каталога с хранимыми названиями совпадают в catalog
// (ключи NameKey) и i18n (ключи слоя Overlay): слой строится из снимка
// передачей имён как строк.
func TestNameEntitiesMirror(t *testing.T) {
	pairs := []struct {
		cat  catalog.NameEntity
		i18n string
	}{
		{catalog.NameKinds, i18n.EntityKinds},
		{catalog.NameSystems, i18n.EntitySystems},
		{catalog.NameUnits, i18n.EntityUnits},
		{catalog.NameCategories, i18n.EntityCategories},
		{catalog.NameSourceTypes, i18n.EntitySourceTypes},
		{catalog.NameConditions, i18n.EntityConditions},
		{catalog.NameGroups, i18n.EntityGroups},
		{catalog.NameParameters, i18n.EntityParameters},
		{catalog.NameAttributes, i18n.EntityAttributes},
		{catalog.NameRules, i18n.EntityRules},
	}
	for _, p := range pairs {
		if string(p.cat) != p.i18n {
			t.Errorf("подраздел catalog %q ≠ i18n %q", p.cat, p.i18n)
		}
	}
	if catalog.NameField != "name" || catalog.SymbolField != i18n.FieldSymbol ||
		catalog.DescriptionField != i18n.FieldDescription {
		t.Error("поля названий разошлись между catalog и i18n")
	}
}
