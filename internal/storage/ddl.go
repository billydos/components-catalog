package storage

import "strings"

// SchemaVersion — версия схемы модуля (docs/plan/02-database.md §5): любое
// изменение DDL ниже — с инкрементом этой константы; несовпадение с
// schema_meta.schema_version — отказ в работе (schema_version_mismatch:
// база старее — выполнить migrate, новее — обновить модуль). Политика
// версий — миграции только вперёд от базовой версии (SchemaBaseline,
// план 09): инкремент версии выше базовой сопровождается шагом реестра
// migrations (To == SchemaVersion), свежая база создаётся целиком
// EnsureCreated, базы старее базовой пересоздаются импортом.
// Версия 2 — каталожные таблицы без текстовых колонок
// (D9: коды единиц — латиница; отображаемые строки — бандлы
// internal/i18n, названия каталога — данные с версии 19, D15).
// Версия 3 — словарь материалов полупроводников (коды вместо русских
// названий в device_designation_fields.text_value). Версия 4 — словарь
// подклассов и способов подстройки (коды полей subclass/adjustment),
// классификационные поля секции fields и каталожный словарь категорий.
// Версия 5 — postgres-диалект переписывает INTEGER в BIGINT и REAL
// в DOUBLE PRECISION (диапазон и точность sqlite: int64 и float64;
// текст переносимого DML не менялся). Версия 6 — удалена таблица
// series_families (система обозначений series исключена: бывшие
// серийные записи — система other, семейство/номер/буквы — явные поля
// секции fields, мощность — параметр Pnom). Версия 7 — индекс
// device_manufacturers(manufacturer_id): адресная чистка сирот
// производителей проверяет «без связей» точечно, без полного анти-джойна.
// Версия 8 — производное поле base в device_designation_fields (тип —
// базовое обозначение записи без буквы классификации и хвостовых
// элементов): DDL не менялось, но состав строк полей записи расширился —
// базы прежней версии лишены поля и пересоздаются импортом (D5).
// Версия 9 — таблица change_events: поток изменений записей (change feed)
// для инкрементальной синхронизации производных
// индексов; события пишет та же транзакция записи, что инкрементирует
// data_revision.
// Версия 10 — таблица device_synonyms: исторические названия записи
// (синонимы) с заметкой и годами употребления имени; обозначение-синоним
// не является записью и не имеет своей карточки — find и поиск разрешают
// его в запись-владельца (план 03 §9).
// Версия 11 — колонка sort_order и составной PK (device_id,
// attribute_code, sort_order) таблицы device_attribute_values: атрибуты
// типа text_list (notes, spec, datasheetUrl) хранятся списком строк;
// базы прежних версий пересоздаются импортом (D5).
// Версия 12 — таблица device_variant_attribute_values: атрибуты
// исполнений записей (план 03 §7/§10 — атрибуты двухуровневые: запись
// и исполнение); замена набора исполнений пересоздаёт строки каскадом
// FK device_variants; базы прежних версий пересоздаются импортом (D5).
// Версия 13 — источники данных записи (план 03 §13, D13): словарь
// source_types (каталог), реестр sources с лицами (авторы/редакторы)
// и ссылками device_sources; атрибут datasheetUrl упразднён — ссылки на
// документацию несут источники типа datasheet; базы прежних версий
// пересоздаются импортом (D5).
// Версия 14 — составные покрывающие индексы parameter_values
// (variant_id, parameter_code, value_min, value_max, value_exact) и
// (device_id, parameter_code, …) при сохранении одиночных idx_pv_variant
// и idx_pv_device (не префиксная замена: postgres в параметризованных
// планах корреляционных seek'ов выбирает узкие одиночные индексы —
// без них уходит в Materialize+Nested Loop по всей таблице значений),
// плюс обслуживание статистики планировщика после массовой записи
// импорта (MaintainStats диалекта): вариантная семантика параметрических
// фильтров (R8) коррелирует строки значений с исполнением/записью,
// и поиск по колонкам корреляции обязан идти индексом по актуальной
// статистике — без неё sqlite строит MULTI-INDEX OR по индексам значений
// (кандидаты по всей таблице на каждую пару запись×исполнение —
// квадратичная деградация на вариантных данных), postgres ошибается
// в селективности диапазонов параметризованного плана; покрывающие
// индексы дают адресный seek (variant_id=?, parameter_code=?) без
// выборки строки таблицы обоим планировщикам (измерения — qa/reports/).
// Базы версии 13 пересоздаются импортом (D5).
// Версия 15 — инвариант D11 на уровне БД: колонка kind_code и UNIQUE
// (kind_code, designation) в device_synonyms — синоним уникален в пределах
// класса независимо от пути записи (параллельные писатели postgres);
// сериализация заявок обозначений одного класса (создание записи против
// заявки синонима) — метод диалекта LockDesignations; базы прежних версий
// пересоздаются импортом (D5).
// Версия 16 — колонка priority таблицы parameters: градация значимости
// параметра (primary/secondary/tertiary, NULL — не задано, ранжируется
// как secondary; план 03 §5) — порядок параметров внутри секции карточки
// становится композитным (priority, sort_order). Первый шаг реестра
// миграций: базы версии 15 поднимаются migrate (план 09).
// Версия 17 — таблица catalog_names: хранимые названия определений
// каталога (D14, D15) — строка на язык; разрешение названия на краю:
// хранимое (запрошенный язык → en) → код. Шаг реестра миграций
// аддитивный, без доработки данных.
// Версия 18 — язык в ключе строк значений атрибутов (D14): колонка lang и
// составной PK (device_id, attribute_code, lang, sort_order) таблиц
// device_attribute_values и device_variant_attribute_values. Локализуемые
// атрибуты (ltext, ltext_list) хранят вариант на язык строкой; пустой lang —
// значение без объявленного языка (простая строка файла наполнения).
// Существующие строки переносятся с пустым lang — значения и карточки не
// меняются; шаг пересоздаёт таблицы (смена PK), базы версии 17
// поднимаются migrate.
// Версия 19 — названия стартового каталога переходят в данные (D15:
// бандлы internal/i18n названий каталога больше не содержат). Существующая
// база получает названия сида для своих кодов каталога (только
// отсутствующие группы) и локализуемые типы описательных атрибутов;
// шаг идемпотентен, DDL не меняет.
// Версия 20 добавляет версию записи и прежнее обозначение в событии переименования.
const SchemaVersion = 20

// SchemaBaseline — минимальная поддерживаемая версия схемы базы
// (docs/plan/09-schema-migrations.md §2): база старее не открывается
// и не мигрируется — пересоздаётся импортом файлов наполнения (ни DDL,
// ни шагов для версий ниже базовой в коде нет). Равна 15 — первой
// версии с механизмом миграций: реестр migrations пуст, пока
// SchemaVersion == SchemaBaseline.
const SchemaBaseline = 15

// autoIncToken — маркер авто-PK в переносимом DDL; диалект заменяет его
// своим определением в RewriteDDL (sqlite: PRIMARY KEY AUTOINCREMENT —
// запрет переиспользования id; postgres: GENERATED BY DEFAULT AS IDENTITY).
const autoIncToken = "{{AUTOINC}}"

// tableAttributeValues, tableVariantAttributeValues — таблицы значений
// атрибутов записи и исполнения (общая форма строк; D14 — язык в ключе).
const (
	tableAttributeValues        = "device_attribute_values"
	tableVariantAttributeValues = "device_variant_attribute_values"
)

// ddlStatements — полный переносимый DDL (CREATE … IF NOT EXISTS) по
// docs/plan/02-database.md §2. Порядок учитывает FK (сначала ссылки, потом
// ссылающиеся). Типы — INTEGER/REAL/TEXT; булевы — INTEGER 0/1; «не задано»
// — NULL; CHECK только структурный (каталог — данные, DDL его не знает).
var ddlStatements = []string{
	`CREATE TABLE IF NOT EXISTS schema_meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
)`,

	`CREATE TABLE IF NOT EXISTS kinds (
    code TEXT PRIMARY KEY
)`,

	`CREATE TABLE IF NOT EXISTS designation_systems (
    code TEXT PRIMARY KEY
)`,

	`CREATE TABLE IF NOT EXISTS designation_system_kinds (
    system_code TEXT NOT NULL REFERENCES designation_systems(code) ON DELETE CASCADE,
    kind_code   TEXT NOT NULL REFERENCES kinds(code) ON DELETE CASCADE,
    PRIMARY KEY (system_code, kind_code)
)`,

	`CREATE TABLE IF NOT EXISTS units (
    code TEXT PRIMARY KEY
)`,

	`CREATE TABLE IF NOT EXISTS categories (
    code TEXT PRIMARY KEY
)`,

	// Словарь типов источников данных записи (план 03 §13): данные
	// каталога, названия — данные (catalog_names, D15).
	`CREATE TABLE IF NOT EXISTS source_types (
    code TEXT PRIMARY KEY
)`,

	`CREATE TABLE IF NOT EXISTS conditions (
    code           TEXT PRIMARY KEY,
    unit_code      TEXT NULL REFERENCES units(code),
    allow_negative INTEGER NOT NULL DEFAULT 0
)`,

	`CREATE TABLE IF NOT EXISTS parameter_groups (
    code         TEXT PRIMARY KEY,
    section_name TEXT NOT NULL,
    sort_order   INTEGER NOT NULL
)`,

	`CREATE TABLE IF NOT EXISTS validation_rules (
    code TEXT PRIMARY KEY
)`,

	`CREATE TABLE IF NOT EXISTS parameters (
    code            TEXT PRIMARY KEY,
    group_code      TEXT NOT NULL REFERENCES parameter_groups(code),
    unit_code       TEXT NULL REFERENCES units(code),
    value_type      TEXT NOT NULL,
    value_ceiling   REAL NULL,
    allow_negative  INTEGER NOT NULL DEFAULT 0,
    validation_rule TEXT NULL REFERENCES validation_rules(code),
    sort_order      INTEGER NOT NULL,
    is_active       INTEGER NOT NULL DEFAULT 1,
    priority        TEXT NULL
)`,
	// priority — последняя колонка таблицы: ALTER TABLE … ADD COLUMN
	// дописывает колонку в конец, и позиция в свежем DDL обязана
	// совпадать с путём миграции — иначе нарушается инвариант
	// эквивалентности «свежая ≡ мигрированная» (план 09 §9).

	`CREATE TABLE IF NOT EXISTS parameter_kinds (
    parameter_code TEXT NOT NULL REFERENCES parameters(code) ON DELETE CASCADE,
    kind_code      TEXT NOT NULL REFERENCES kinds(code) ON DELETE CASCADE,
    PRIMARY KEY (parameter_code, kind_code)
)`,

	`CREATE TABLE IF NOT EXISTS parameter_enum_values (
    parameter_code TEXT NOT NULL REFERENCES parameters(code) ON DELETE CASCADE,
    value          TEXT NOT NULL,
    PRIMARY KEY (parameter_code, value)
)`,

	`CREATE TABLE IF NOT EXISTS parameter_condition_sets (
    parameter_code TEXT NOT NULL REFERENCES parameters(code) ON DELETE CASCADE,
    set_no         INTEGER NOT NULL,
    PRIMARY KEY (parameter_code, set_no)
)`,

	`CREATE TABLE IF NOT EXISTS parameter_condition_set_items (
    parameter_code TEXT NOT NULL,
    set_no         INTEGER NOT NULL,
    condition_code TEXT NOT NULL REFERENCES conditions(code),
    mode           TEXT NOT NULL,
    fixed_value    REAL NULL,
    PRIMARY KEY (parameter_code, set_no, condition_code),
    FOREIGN KEY (parameter_code, set_no)
        REFERENCES parameter_condition_sets(parameter_code, set_no)
        ON DELETE CASCADE
)`,

	`CREATE TABLE IF NOT EXISTS attributes (
    code            TEXT PRIMARY KEY,
    "group"         TEXT NULL,
    value_type      TEXT NOT NULL,
    unit_code       TEXT NULL REFERENCES units(code),
    validation_rule TEXT NULL REFERENCES validation_rules(code),
    sort_order      INTEGER NOT NULL,
    is_active       INTEGER NOT NULL DEFAULT 1
)`,

	`CREATE TABLE IF NOT EXISTS attribute_kinds (
    attribute_code TEXT NOT NULL REFERENCES attributes(code) ON DELETE CASCADE,
    kind_code      TEXT NOT NULL REFERENCES kinds(code) ON DELETE CASCADE,
    PRIMARY KEY (attribute_code, kind_code)
)`,

	`CREATE TABLE IF NOT EXISTS attribute_enum_values (
    attribute_code TEXT NOT NULL REFERENCES attributes(code) ON DELETE CASCADE,
    value          TEXT NOT NULL,
    PRIMARY KEY (attribute_code, value)
)`,

	`CREATE TABLE IF NOT EXISTS kind_validation_rules (
    kind_code       TEXT NOT NULL REFERENCES kinds(code) ON DELETE CASCADE,
    validation_rule TEXT NOT NULL REFERENCES validation_rules(code) ON DELETE CASCADE,
    PRIMARY KEY (kind_code, validation_rule)
)`,

	// Хранимые названия определений каталога (версия 17, D14): строка на
	// язык. entity — подраздел каталога (kinds, units, parameters …), code —
	// код определения, value — код enum-значения ("" — само определение),
	// field — name | symbol | description. Ссылка на определение
	// полиморфная (entity + code), FK нет: целостность обеспечивает запись
	// каталога — названия замещаются по объекту в одной транзакции со
	// строкой определения.
	`CREATE TABLE IF NOT EXISTS catalog_names (
    entity     TEXT NOT NULL,
    code       TEXT NOT NULL,
    value      TEXT NOT NULL,
    field      TEXT NOT NULL,
    lang       TEXT NOT NULL,
    text_value TEXT NOT NULL,
    PRIMARY KEY (entity, code, value, field, lang)
)`,

	`CREATE TABLE IF NOT EXISTS devices (
    id           INTEGER ` + autoIncToken + `,
    kind_code    TEXT NOT NULL REFERENCES kinds(code),
    system_code  TEXT NOT NULL REFERENCES designation_systems(code),
    designation  TEXT NOT NULL,
    version      INTEGER NOT NULL DEFAULT 1,
    UNIQUE (kind_code, designation)
)`,

	`CREATE TABLE IF NOT EXISTS device_designation_fields (
    device_id  INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    field      TEXT NOT NULL,
    text_value TEXT NULL,
    num_value  REAL NULL,
    PRIMARY KEY (device_id, field)
)`,

	// Значения атрибутов записи: строка на элемент значения; lang — язык
	// варианта локализуемого атрибута ('' — значение без объявленного
	// языка), измерение ключа: вариант на язык — своя строка (D14).
	`CREATE TABLE IF NOT EXISTS device_attribute_values (
    device_id      INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    attribute_code TEXT NOT NULL REFERENCES attributes(code),
    lang           TEXT NOT NULL,
    text_value     TEXT NULL,
    num_value      REAL NULL,
    bool_value     INTEGER NULL,
    sort_order     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (device_id, attribute_code, lang, sort_order),
    CHECK (bool_value IS NULL OR bool_value IN (0, 1))
)`,

	`CREATE TABLE IF NOT EXISTS device_variants (
    id         INTEGER ` + autoIncToken + `,
    device_id  INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    label      TEXT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0
)`,

	// Атрибуты исполнений (план 03 §7): форма строк — как у атрибутов
	// записи (device_attribute_values), владелец — вариант; замена набора
	// исполнений удаляет строки каскадом FK.
	`CREATE TABLE IF NOT EXISTS device_variant_attribute_values (
    variant_id     INTEGER NOT NULL REFERENCES device_variants(id) ON DELETE CASCADE,
    attribute_code TEXT NOT NULL REFERENCES attributes(code),
    lang           TEXT NOT NULL,
    text_value     TEXT NULL,
    num_value      REAL NULL,
    bool_value     INTEGER NULL,
    sort_order     INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (variant_id, attribute_code, lang, sort_order),
    CHECK (bool_value IS NULL OR bool_value IN (0, 1))
)`,

	`CREATE TABLE IF NOT EXISTS parameter_values (
    id             INTEGER ` + autoIncToken + `,
    device_id      INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    variant_id     INTEGER NULL REFERENCES device_variants(id) ON DELETE CASCADE,
    parameter_code TEXT NOT NULL REFERENCES parameters(code),
    value_exact    REAL NULL,
    value_min      REAL NULL,
    value_max      REAL NULL,
    value_text     TEXT NULL,
    sort_order     INTEGER NOT NULL DEFAULT 0
)`,

	`CREATE TABLE IF NOT EXISTS parameter_value_conditions (
    parameter_value_id INTEGER NOT NULL REFERENCES parameter_values(id) ON DELETE CASCADE,
    condition_code     TEXT NOT NULL REFERENCES conditions(code),
    value              REAL NOT NULL,
    PRIMARY KEY (parameter_value_id, condition_code)
)`,

	`CREATE TABLE IF NOT EXISTS manufacturers (
    id   INTEGER ` + autoIncToken + `,
    name TEXT NOT NULL UNIQUE
)`,

	// Реестр источников данных записи (план 03 §13, D13): библиографическое
	// описание — данные записи (как manufacturers/notes — не локализуемые
	// строки, не каталожные отображаемые); code — стабильный ключ формата
	// наполнения, назначаемый редактором.
	`CREATE TABLE IF NOT EXISTS sources (
    id        INTEGER ` + autoIncToken + `,
    code      TEXT NOT NULL UNIQUE,
    title     TEXT NOT NULL,
    type_code TEXT NOT NULL REFERENCES source_types(code),
    year      INTEGER NULL,
    publisher TEXT NULL,
    edition   TEXT NULL,
    isbn      TEXT NULL
)`,

	// Лица источника (план 03 §13): авторы и редакторы — упорядоченные
	// списки строк, по строке на элемент (образец text_list); role —
	// author | editor (семантика — сервисный слой, CHECK не каталожный).
	`CREATE TABLE IF NOT EXISTS source_persons (
    source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    pos       INTEGER NOT NULL,
    role      TEXT NOT NULL,
    name      TEXT NOT NULL,
    PRIMARY KEY (source_id, pos)
)`,

	// Ссылки на документацию источника (план 03 §13): упорядоченный
	// список (оригинал, зеркала, архивные копии — порядок значим,
	// первый элемент предпочитаемый).
	`CREATE TABLE IF NOT EXISTS source_urls (
    source_id INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    pos       INTEGER NOT NULL,
    url       TEXT NOT NULL,
    PRIMARY KEY (source_id, pos)
)`,

	`CREATE TABLE IF NOT EXISTS device_manufacturers (
    device_id       INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    manufacturer_id INTEGER NOT NULL REFERENCES manufacturers(id) ON DELETE CASCADE,
    PRIMARY KEY (device_id, manufacturer_id)
)`,

	`CREATE TABLE IF NOT EXISTS device_analogs (
    device_id       INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    analog_device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    note            TEXT NULL,
    PRIMARY KEY (device_id, analog_device_id),
    CHECK (device_id <> analog_device_id)
)`,

	// Исторические названия записей (синонимы — план 03 §9): строка
	// принадлежит владельцу device_id, у синонима нет своей записи;
	// note — происхождение имени, year_from/year_to — годы его
	// употребления (элементы заказа/даты — не локализуемые строки).
	// kind_code — класс владельца (денормализация): UNIQUE с designation
	// подкрепляет инвариант D11 «синоним уникален в пределах класса»
	// на уровне БД — параллельные писатели не коммитят двух владельцев
	// одного синонима.
	`CREATE TABLE IF NOT EXISTS device_synonyms (
    device_id   INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    kind_code   TEXT NOT NULL REFERENCES kinds(code),
    designation TEXT NOT NULL,
    note        TEXT NULL,
    year_from   INTEGER NULL,
    year_to     INTEGER NULL,
    sort_order  INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (device_id, designation),
    UNIQUE (kind_code, designation)
)`,

	// Ссылки записей на источники данных (план 03 §13): note — место
	// в источнике («таблица 5.3», «с. 214»); замена секции — целиком,
	// чистка сирот sources — по образцу производителей.
	`CREATE TABLE IF NOT EXISTS device_sources (
    device_id  INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    source_id  INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    note       TEXT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (device_id, source_id)
)`,

	// Поток изменений записей (change feed — docs/plan/02-database.md §2.3):
	// события применённых операций над записями устройств; FK намеренно
	// нет — события deleted переживают удаляемую строку.
	`CREATE TABLE IF NOT EXISTS change_events (
    id          INTEGER ` + autoIncToken + `,
    revision    INTEGER NOT NULL,
    op          TEXT NOT NULL,
    kind_code   TEXT NOT NULL,
    designation TEXT NOT NULL,
    device_id   INTEGER NOT NULL,
    previous_designation TEXT NULL
)`,

	// Индексы — docs/plan/02-database.md §3.
	`CREATE INDEX IF NOT EXISTS idx_devices_system ON devices(system_code)`,

	`CREATE INDEX IF NOT EXISTS idx_ddf_field_text ON device_designation_fields(field, text_value)`,
	`CREATE INDEX IF NOT EXISTS idx_ddf_field_num ON device_designation_fields(field, num_value)`,

	`CREATE INDEX IF NOT EXISTS idx_dav_attr_text ON device_attribute_values(attribute_code, text_value)`,
	`CREATE INDEX IF NOT EXISTS idx_dav_attr_num ON device_attribute_values(attribute_code, num_value)`,

	`CREATE INDEX IF NOT EXISTS idx_dvav_attr_text ON device_variant_attribute_values(attribute_code, text_value)`,
	`CREATE INDEX IF NOT EXISTS idx_dvav_attr_num ON device_variant_attribute_values(attribute_code, num_value)`,

	`CREATE INDEX IF NOT EXISTS idx_pv_code_min ON parameter_values(parameter_code, value_min)`,
	`CREATE INDEX IF NOT EXISTS idx_pv_code_max ON parameter_values(parameter_code, value_max)`,
	`CREATE INDEX IF NOT EXISTS idx_pv_code_exact ON parameter_values(parameter_code, value_exact)`,
	`CREATE INDEX IF NOT EXISTS idx_pv_code_text ON parameter_values(parameter_code, value_text)`,
	`CREATE INDEX IF NOT EXISTS idx_pv_device ON parameter_values(device_id)`,
	`CREATE INDEX IF NOT EXISTS idx_pv_variant ON parameter_values(variant_id)`,
	`CREATE INDEX IF NOT EXISTS idx_pv_device_code ON parameter_values(device_id, parameter_code, value_min, value_max, value_exact)`,
	`CREATE INDEX IF NOT EXISTS idx_pv_variant_code ON parameter_values(variant_id, parameter_code, value_min, value_max, value_exact)`,

	`CREATE INDEX IF NOT EXISTS idx_dv_device ON device_variants(device_id)`,

	`CREATE INDEX IF NOT EXISTS idx_dm_manufacturer ON device_manufacturers(manufacturer_id)`,

	`CREATE INDEX IF NOT EXISTS idx_analogs_analog ON device_analogs(analog_device_id)`,

	`CREATE INDEX IF NOT EXISTS idx_synonym_designation ON device_synonyms(designation)`,

	`CREATE INDEX IF NOT EXISTS idx_device_sources_source ON device_sources(source_id)`,
}

// ddlFor возвращает DDL диалекта (авто-PK и типы — RewriteDDL диалекта).
func ddlFor(d Dialect) []string {
	out := make([]string, len(ddlStatements))
	for i, s := range ddlStatements {
		out[i] = d.RewriteDDL(s)
	}
	return out
}

// TableNames — имена каталожных таблиц модуля, выведенные из DDL
// (ddlStatements): единый источник для очистки одноразовых баз —
// qa/runner использует напрямую, internal/testutil — копией,
// синхронизированной пин-тестом (импорт storage в testutil запрещён:
// тесты storage импортируют testutil). DROP — с CASCADE, порядок не важен.
func TableNames() []string {
	const prefix = "CREATE TABLE IF NOT EXISTS "
	out := make([]string, 0, len(ddlStatements))
	for _, s := range ddlStatements {
		if !strings.HasPrefix(s, prefix) {
			continue
		}
		name := strings.TrimPrefix(s, prefix)
		if i := strings.IndexByte(name, ' '); i >= 0 {
			name = name[:i]
		}
		out = append(out, name)
	}
	return out
}
