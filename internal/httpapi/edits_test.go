package httpapi

import (
	"net/http"
	"testing"

	"github.com/billydos/components-catalog/internal/domain"
)

func TestEditRecord(t *testing.T) {
	_, srv := newTestAPI(t, Config{})
	path := apiPrefix + "/components/resistor/" + esc("СП3-33")
	for _, tc := range []struct {
		body    string
		status  int
		code    domain.Code
		version int64
	}{
		{`{"name":"СП3-33","variants_add":[{"label":"A","ratings":[{"parameter":"Pnom","value":1}]}]}`, 200, "", 1},
		{`{"name":"СП3-33","variants_update":[{"label":"A","attributes_add":{"functionalChar":"А"}}]}`, 200, "", 2},
		{`{"name":"СП3-33","variants_update":[{"label":"B","attributes_remove":["functionalChar"]}]}`, 404, domain.CodeVariantNotFound, 0},
		{`{"name":"СП3-33","variants_remove":[{"label":"A","expect":{"Pnom":2}}]}`, 409, domain.CodeVariantConflict, 0},
		{`{"name":"СП3-33","variants_update":[{"label":"A","attributes_add":{"functionalChar":"Б"}}]}`, 409, domain.CodeAddConflict, 0},
		{`{"name":"СП3-33","variants_remove":["A"]}`, 200, "", 3},
		{`{"name":"СП3-33","variants_remove":["A"]}`, 200, "", 3},
	} {
		status, data, eb := do(t, srv, http.MethodPut, path, tc.body)
		if status != tc.status || tc.code != "" && eb.Code != string(tc.code) {
			t.Fatalf("%s: %d %s", tc.body, status, data)
		}
		if status == 200 && decode[upsertResponseJSON](t, data).Card.Version != tc.version {
			t.Fatalf("версия: %s", data)
		}
	}
}
