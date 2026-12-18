package storage

import (
	"cmp"
	"context"
	"database/sql"
	"slices"

	"github.com/billydos/components-catalog/internal/catalog"
	"github.com/billydos/components-catalog/internal/domain"
)

// LoadSnapshot загружает полный снимок каталога одной транзакцией чтения
// из пула чтения (транспорт каталога — docs/plan/01-architecture.md §2.2;
// реализация catalog.Store). Все SELECT и чтение catalog_revision идут из
// одного снапшота СУБД: конкурентный импорт каталога не может смешать в
// снимке старые и новые определения, а Revision соответствует загруженным
// строкам. Уровень REPEATABLE READ переносим: pgx задаёт его явно,
// sqlite-драйвер игнорирует — WAL-транзакция чтения и так держит стабильный
// снапшот на всё время транзакции. Порядок кодов не зависит от локали СУБД.
func (d *DB) LoadSnapshot(ctx context.Context) (*catalog.Snapshot, error) {
	tx, err := d.reads.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck — чтение без побочных эффектов
	return loadSnapshot(ctx, tx)
}

// LoadSnapshot читает снимок каталога внутри транзакции записи — тем же
// составом, что и чтение из пула (шаг миграции, меняющий данные каталога,
// видит состояние своей транзакции).
func (t *Tx) LoadSnapshot(ctx context.Context) (*catalog.Snapshot, error) {
	return loadSnapshot(ctx, t.tx)
}

// loadSnapshot — чтение снимка каталога одним запросником.
func loadSnapshot(ctx context.Context, q queryer) (*catalog.Snapshot, error) {
	rev, err := catalogRevision(ctx, q)
	if err != nil {
		return nil, err
	}
	snap := &catalog.Snapshot{Revision: rev}
	if snap.Kinds, err = loadKinds(ctx, q); err != nil {
		return nil, err
	}
	if snap.Systems, err = loadSystems(ctx, q); err != nil {
		return nil, err
	}
	if snap.SystemKinds, err = loadSystemKinds(ctx, q); err != nil {
		return nil, err
	}
	if snap.Units, err = loadUnits(ctx, q); err != nil {
		return nil, err
	}
	if snap.Categories, err = loadCategories(ctx, q); err != nil {
		return nil, err
	}
	if snap.SourceTypes, err = loadSourceTypes(ctx, q); err != nil {
		return nil, err
	}
	if snap.Conditions, err = loadConditions(ctx, q); err != nil {
		return nil, err
	}
	if snap.Groups, err = loadGroups(ctx, q); err != nil {
		return nil, err
	}
	if snap.Rules, err = loadRules(ctx, q); err != nil {
		return nil, err
	}
	if snap.KindRules, err = loadKindRules(ctx, q); err != nil {
		return nil, err
	}
	if snap.Parameters, err = loadParameters(ctx, q); err != nil {
		return nil, err
	}
	if snap.Attributes, err = loadAttributeDefs(ctx, q); err != nil {
		return nil, err
	}
	if snap.Names, err = loadNames(ctx, q); err != nil {
		return nil, err
	}
	sortSnapshotCodes(snap)
	return snap, nil
}

// sortSnapshotCodes упорядочивает коды побайтово до построения индексов.
// Сортировка в СУБД зависит от локали базы, а снимок задаёт единый
// порядок для каталога, статистики и экспорта.
func sortSnapshotCodes(snap *catalog.Snapshot) {
	slices.SortFunc(snap.Kinds, func(a, b catalog.KindDef) int { return cmp.Compare(a.Code, b.Code) })
	slices.SortFunc(snap.Systems, func(a, b catalog.SystemDef) int { return cmp.Compare(a.Code, b.Code) })
	slices.SortFunc(snap.SystemKinds, func(a, b catalog.SystemKindRef) int {
		return cmp.Or(cmp.Compare(a.System, b.System), cmp.Compare(a.Kind, b.Kind))
	})
	slices.SortFunc(snap.Units, func(a, b catalog.UnitDef) int { return cmp.Compare(a.Code, b.Code) })
	slices.SortFunc(snap.Categories, func(a, b catalog.CategoryDef) int { return cmp.Compare(a.Code, b.Code) })
	slices.SortFunc(snap.SourceTypes, func(a, b catalog.SourceTypeDef) int { return cmp.Compare(a.Code, b.Code) })
	slices.SortFunc(snap.Conditions, func(a, b catalog.ConditionDef) int { return cmp.Compare(a.Code, b.Code) })
	slices.SortFunc(snap.Groups, func(a, b catalog.GroupDef) int {
		return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), cmp.Compare(a.Code, b.Code))
	})
	slices.SortFunc(snap.Rules, func(a, b catalog.RuleDef) int { return cmp.Compare(a.Code, b.Code) })
	slices.SortFunc(snap.KindRules, func(a, b catalog.KindRuleRef) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Rule, b.Rule))
	})
	slices.SortFunc(snap.Parameters, func(a, b catalog.ParameterDef) int { return cmp.Compare(a.Code, b.Code) })
	for _, param := range snap.Parameters {
		slices.Sort(param.Kinds)
		slices.Sort(param.EnumValues)
		for _, set := range param.ConditionSets {
			slices.SortFunc(set.Items, func(a, b catalog.ConditionSetItem) int {
				return cmp.Compare(a.Condition, b.Condition)
			})
		}
	}
	slices.SortFunc(snap.Attributes, func(a, b catalog.AttributeDef) int { return cmp.Compare(a.Code, b.Code) })
	for _, attr := range snap.Attributes {
		slices.Sort(attr.Kinds)
		slices.Sort(attr.EnumValues)
	}
}

// loadNames читает хранимые названия определений каталога (D14) в
// каноническом порядке групп и языков.
func loadNames(ctx context.Context, q queryer) ([]catalog.NameRow, error) {
	rows, err := q.QueryContext(ctx, `
SELECT entity, code, value, field, lang, text_value FROM catalog_names`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.NameRow
	for rows.Next() {
		var r catalog.NameRow
		var entity string
		if err := rows.Scan(&entity, &r.Code, &r.Value, &r.Field, &r.Lang, &r.Text); err != nil {
			return nil, err
		}
		r.Entity = catalog.NameEntity(entity)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	catalog.SortNames(out)
	return out, nil
}

// nullableStr — NULL-колонка TEXT в строку (NULL — «не задано» — "").
func nullableStr(v sql.NullString) string {
	if v.Valid {
		return v.String
	}
	return ""
}

// nullableFloat — NULL-колонка REAL в *float64 (NULL — nil).
func nullableFloat(v sql.NullFloat64) *float64 {
	if v.Valid {
		f := v.Float64
		return &f
	}
	return nil
}

func loadKinds(ctx context.Context, q queryer) ([]catalog.KindDef, error) {
	rows, err := q.QueryContext(ctx, `SELECT code FROM kinds`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.KindDef
	for rows.Next() {
		var r catalog.KindDef
		if err := rows.Scan(&r.Code); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadSystems(ctx context.Context, q queryer) ([]catalog.SystemDef, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT code FROM designation_systems`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.SystemDef
	for rows.Next() {
		var r catalog.SystemDef
		if err := rows.Scan(&r.Code); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadSystemKinds(ctx context.Context, q queryer) ([]catalog.SystemKindRef, error) {
	rows, err := q.QueryContext(ctx, `
SELECT system_code, kind_code FROM designation_system_kinds`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.SystemKindRef
	for rows.Next() {
		var r catalog.SystemKindRef
		if err := rows.Scan(&r.System, &r.Kind); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadUnits(ctx context.Context, q queryer) ([]catalog.UnitDef, error) {
	rows, err := q.QueryContext(ctx, `SELECT code FROM units`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.UnitDef
	for rows.Next() {
		var r catalog.UnitDef
		if err := rows.Scan(&r.Code); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadCategories(ctx context.Context, q queryer) ([]catalog.CategoryDef, error) {
	rows, err := q.QueryContext(ctx, `SELECT code FROM categories`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.CategoryDef
	for rows.Next() {
		var r catalog.CategoryDef
		if err := rows.Scan(&r.Code); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadSourceTypes(ctx context.Context, q queryer) ([]catalog.SourceTypeDef, error) {
	rows, err := q.QueryContext(ctx, `SELECT code FROM source_types`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.SourceTypeDef
	for rows.Next() {
		var r catalog.SourceTypeDef
		if err := rows.Scan(&r.Code); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadConditions(ctx context.Context, q queryer) ([]catalog.ConditionDef, error) {
	rows, err := q.QueryContext(ctx, `
SELECT code, unit_code, allow_negative FROM conditions`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.ConditionDef
	for rows.Next() {
		var r catalog.ConditionDef
		var unit sql.NullString
		var allow int
		if err := rows.Scan(&r.Code, &unit, &allow); err != nil {
			return nil, err
		}
		r.Unit = nullableStr(unit)
		r.AllowNegative = allow != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadGroups(ctx context.Context, q queryer) ([]catalog.GroupDef, error) {
	rows, err := q.QueryContext(ctx, `
SELECT code, section_name, sort_order FROM parameter_groups`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.GroupDef
	for rows.Next() {
		var r catalog.GroupDef
		if err := rows.Scan(&r.Code, &r.SectionName, &r.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadRules(ctx context.Context, q queryer) ([]catalog.RuleDef, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT code FROM validation_rules`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.RuleDef
	for rows.Next() {
		var r catalog.RuleDef
		if err := rows.Scan(&r.Code); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadKindRules(ctx context.Context, q queryer) ([]catalog.KindRuleRef, error) {
	rows, err := q.QueryContext(ctx, `
SELECT kind_code, validation_rule FROM kind_validation_rules`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.KindRuleRef
	for rows.Next() {
		var r catalog.KindRuleRef
		if err := rows.Scan(&r.Kind, &r.Rule); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadParameters(ctx context.Context, q queryer) ([]catalog.ParameterDef, error) {
	rows, err := q.QueryContext(ctx, `
SELECT code, group_code, unit_code, value_type,
       value_ceiling, allow_negative, validation_rule, priority, sort_order, is_active
FROM parameters`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.ParameterDef
	for rows.Next() {
		var r catalog.ParameterDef
		var unit, rule, prio sql.NullString
		var ceiling sql.NullFloat64
		var allow, active int
		if err := rows.Scan(&r.Code, &r.Group, &unit, &r.ValueType,
			&ceiling, &allow, &rule, &prio, &r.SortOrder, &active); err != nil {
			return nil, err
		}
		r.Unit = nullableStr(unit)
		r.Ceiling = nullableFloat(ceiling)
		r.AllowNegative = allow != 0
		r.ValidationRule = nullableStr(rule)
		r.Priority = catalog.Priority(nullableStr(prio))
		r.Active = active != 0
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Индекс кодов параметров: применимость, enum и наборы условий
	// сливаются со списком одним поиском на строку.
	idx := make(map[string]int, len(out))
	for i := range out {
		idx[out[i].Code] = i
	}
	kinds, err := loadParameterKinds(ctx, q)
	if err != nil {
		return nil, err
	}
	for code, k := range kinds {
		if i, ok := idx[code]; ok {
			out[i].Kinds = append(out[i].Kinds, k...)
		}
	}
	enums, err := loadParameterEnums(ctx, q)
	if err != nil {
		return nil, err
	}
	for code, v := range enums {
		if i, ok := idx[code]; ok {
			out[i].EnumValues = append(out[i].EnumValues, v...)
		}
	}
	sets, err := loadConditionSets(ctx, q)
	if err != nil {
		return nil, err
	}
	for code, ss := range sets {
		if i, ok := idx[code]; ok {
			out[i].ConditionSets = ss
		}
	}
	return out, nil
}

func loadParameterKinds(ctx context.Context, q queryer) (map[string][]domain.Kind, error) {
	rows, err := q.QueryContext(ctx, `
SELECT parameter_code, kind_code FROM parameter_kinds`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string][]domain.Kind)
	for rows.Next() {
		var code string
		var kind domain.Kind
		if err := rows.Scan(&code, &kind); err != nil {
			return nil, err
		}
		out[code] = append(out[code], kind)
	}
	return out, rows.Err()
}

func loadParameterEnums(ctx context.Context, q queryer) (map[string][]string, error) {
	rows, err := q.QueryContext(ctx, `
SELECT parameter_code, value FROM parameter_enum_values`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string][]string)
	for rows.Next() {
		var code, value string
		if err := rows.Scan(&code, &value); err != nil {
			return nil, err
		}
		out[code] = append(out[code], value)
	}
	return out, rows.Err()
}

// loadConditionSets читает наборы по возрастанию номера. Для каждого
// параметра строки одного набора попадают в конец его списка подряд.
func loadConditionSets(ctx context.Context, q queryer) (map[string][]catalog.ConditionSet, error) {
	rows, err := q.QueryContext(ctx, `
SELECT parameter_code, set_no, condition_code, mode, fixed_value
FROM parameter_condition_set_items
ORDER BY set_no`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string][]catalog.ConditionSet)
	for rows.Next() {
		var code, condition, mode string
		var setNo int
		var fixed sql.NullFloat64
		if err := rows.Scan(&code, &setNo, &condition, &mode, &fixed); err != nil {
			return nil, err
		}
		sets := out[code]
		if len(sets) == 0 || sets[len(sets)-1].No != setNo {
			sets = append(sets, catalog.ConditionSet{No: setNo})
			out[code] = sets
		}
		item := catalog.ConditionSetItem{Condition: condition, Mode: catalog.ConditionMode(mode)}
		if f := nullableFloat(fixed); f != nil {
			item.FixedValue = f
		}
		sets[len(sets)-1].Items = append(sets[len(sets)-1].Items, item)
	}
	return out, rows.Err()
}

func loadAttributeDefs(ctx context.Context, q queryer) ([]catalog.AttributeDef, error) {
	rows, err := q.QueryContext(ctx, `
SELECT code, "group", value_type, unit_code,
       validation_rule, sort_order, is_active
FROM attributes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.AttributeDef
	for rows.Next() {
		var r catalog.AttributeDef
		var group, unit, rule sql.NullString
		var active int
		if err := rows.Scan(&r.Code, &group, &r.Type, &unit,
			&rule, &r.SortOrder, &active); err != nil {
			return nil, err
		}
		r.GroupName = nullableStr(group)
		r.Unit = nullableStr(unit)
		r.ValidationRule = nullableStr(rule)
		r.Active = active != 0
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Индекс кодов атрибутов: применимость и enum сливаются со списком
	// одним поиском на строку.
	idx := make(map[string]int, len(out))
	for i := range out {
		idx[out[i].Code] = i
	}

	rows2, err := q.QueryContext(ctx, `
SELECT attribute_code, kind_code FROM attribute_kinds`)
	if err != nil {
		return nil, err
	}
	defer rows2.Close()
	for rows2.Next() {
		var code string
		var kind domain.Kind
		if err := rows2.Scan(&code, &kind); err != nil {
			return nil, err
		}
		if i, ok := idx[code]; ok {
			out[i].Kinds = append(out[i].Kinds, kind)
		}
	}
	rows2.Close()
	if err := rows2.Err(); err != nil {
		return nil, err
	}

	rows3, err := q.QueryContext(ctx, `
SELECT attribute_code, value FROM attribute_enum_values`)
	if err != nil {
		return nil, err
	}
	defer rows3.Close()
	for rows3.Next() {
		var code, value string
		if err := rows3.Scan(&code, &value); err != nil {
			return nil, err
		}
		if i, ok := idx[code]; ok {
			out[i].EnumValues = append(out[i].EnumValues, value)
		}
	}
	return out, rows3.Err()
}
