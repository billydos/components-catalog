package storage

import (
	"context"
	"slices"
)

// CatalogDeviceIDs возвращает уникальные ID записей в порядке возрастания.
// Достаточно совпадения класса или любого кода на уровне записи или исполнения.
// Пустой список кодов не добавляет записей.
func (tx *Tx) CatalogDeviceIDs(ctx context.Context, parameters, attributes, kinds, conditions []string) ([]int64, error) {
	var ids []int64
	for _, src := range []struct {
		query string
		codes []string
	}{
		{"SELECT DISTINCT device_id FROM parameter_values WHERE parameter_code IN ", parameters},
		{`SELECT DISTINCT pv.device_id FROM parameter_value_conditions c
JOIN parameter_values pv ON pv.id = c.parameter_value_id WHERE c.condition_code IN `, conditions},
		{"SELECT DISTINCT device_id FROM device_attribute_values WHERE attribute_code IN ", attributes},
		{`SELECT DISTINCT v.device_id FROM device_variant_attribute_values a
JOIN device_variants v ON v.id = a.variant_id WHERE a.attribute_code IN `, attributes},
		{"SELECT id FROM devices WHERE kind_code IN ", kinds},
	} {
		for chunk := range slices.Chunk(src.codes, maxInList) {
			args := make(map[string]any, len(chunk))
			rows, err := tx.query(ctx, src.query+inTextList("code", chunk, args), args)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return nil, err
				}
				ids = append(ids, id)
			}
			if err := rows.Err(); err != nil {
				return nil, err
			}
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}
