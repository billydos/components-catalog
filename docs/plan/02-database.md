# 02. Архитектура базы данных

## 1. Принципы

1. **Каталог — данные** (D1): определения параметров, атрибутов, условий, единиц и групп — таблицы; расширение каталога не меняет схему и не требует правки кода.
2. **Значения — EAV** (D2): строка на значение параметра, строка на условие измерения, ключ-значение для атрибутов и полей обозначения. Новое условие/атрибут — вставка строк.
3. **Переносимость SQLite ⇄ PostgreSQL** (D3): `database/sql` с позиционными аргументами; текст DML пишется с `@имя`-плейсхолдерами и переписывается в `$n` в единой точке (`positional` в `internal/storage/db.go`; имена аргументов путь database/sql драйвера pgx отбрасывает, текст запроса он не переписывает; `$n` понимают оба драйвера — pgx нативно, modernc/sqlite связывает `$NNN` с аргументом NNN); только переносимые конструкции (`LIMIT/OFFSET`, производные таблицы, `INSERT ... SELECT`, `EXISTS`); типы — INTEGER/REAL/TEXT; булевы — INTEGER 0/1; «не задано» — NULL. Без JSON-функций и диалектных типов.
4. **Без миграций** (D5): схема создаётся целиком (`EnsureCreated`); версия схемы фиксируется в `schema_meta`; при несовпадении с ожидаемой версией модуля — ошибка `schema_version_mismatch` с указанием, что базу нужно пересоздать импортом.
5. **Структурные ограничения — в БД, семантические — в приложении**: FK, NOT NULL, UNIQUE, типы и 0/1-проверки — в DDL; правила значений (границы, потолки, комбинации условий, enum-составы, межполевые правила) — движок валидации по данным каталога. CHECK-ограничения из каталога не генерируются (каталог — данные, DDL не знает их содержимого).
6. **Id-колонки**: INTEGER PK с автогенерацией без переиспользования (SQLite `AUTOINCREMENT`, PostgreSQL `BIGINT … IDENTITY` — INTEGER переписывается диалектом в BIGINT: диапазон int64, паритет со sqlite) — id — стабильная внешняя ссылка (FK, REST); переиспользование id после удаления запрещено намеренно, не «оптимизировать».
7. **Обозначение — точный ключ**: `UNIQUE(kind, designation)`; тождество записи — сравнение строк, без составных NULL-безопасных предикатов.

## 2. Состав таблиц

### 2.1. Служебные

```
schema_meta(key TEXT PRIMARY KEY, value TEXT NOT NULL)
    -- schema_version — версия схемы модуля; catalog_revision — счётчик изменений каталога
    -- (для ETag REST); data_revision — счётчик изменений устройств
    -- (для ETag REST и потока событий change_events)
```

### 2.2. Каталог (определения — данные; языконезависимые коды — D9)

При загрузке снимка `storage` сортирует коды и значения enum в Go побайтово в UTF-8. Это сохраняет одинаковый порядок в SQLite и PostgreSQL при любой локали базы. Группы идут по `sort_order`, при равенстве по коду. Наборы условий идут по `set_no`, внутри набора условия упорядочены по коду.

Текстовые колонки (названия, описания, символы единиц) в таблицах определений отсутствуют (схема v2): там хранятся только коды и структурные метаданные. Названия всех кодов — данные строкой на язык в таблице `catalog_names` (схема v17, D14; D15). На свежей базе сидирование записывает названия кодов стартового каталога и словарей, связанных с кодом (986 строк: 414 групп названий каталога, 31 название enum-значения и 48 названий словарей — 493 группы, по строке на язык), на существующей названия появляются шагом миграции 19 и импортами секции `catalog`. Строки интерфейса остаются бандлами `internal/i18n` (канонический язык en); отображаемых названий бандлы не содержат.

```
kinds(code TEXT PRIMARY KEY)
    -- сиды: transistor, diode, resistor, capacitor, relay; расширяемо (тиристоры и др.)
    -- отображаемое название — данные: catalog_names (name; D15)

designation_systems(code TEXT PRIMARY KEY)
    -- системы обозначений: сиды — gost, ost, pro, jedec, jis, other
    -- (03-data-model.md §1.2); расширение — вставкой строк
    -- название и пояснение — данные: catalog_names (name, description; D15)

designation_system_kinds(system_code TEXT NOT NULL
                             REFERENCES designation_systems(code) ON DELETE CASCADE,
                         kind_code TEXT NOT NULL REFERENCES kinds(code) ON DELETE CASCADE,
                         PRIMARY KEY (system_code, kind_code))
    -- применимость систем к классам (03-data-model.md §1.1); проверяется метасхемой

units(code TEXT PRIMARY KEY)
    -- канонические единицы; коды — латиница (locale-neutral): V, mV, mA, uA, nA,
    -- A, Hz, dB, pct, W, mW, var, ohm, mA_per_V, pF, uH, ps, ns, us, ms, s, degC, degC_per_W,
    -- ppm_per_degC, pct_per_degC, g, mm, nm, mcd, deg, h, mN_m, yr
    -- (см. 03-data-model.md §3);
    -- название и символ — данные: catalog_names (name, symbol; D15)

categories(code TEXT PRIMARY KEY)
    -- словарь категорий — значений классификационного поля category
    -- (секция fields формата наполнения; применение/характеристика прибора,
    -- ортогонально подклассу); словарь — данные каталога (расширяется секцией
    -- catalog без правки кода); отображаемое название — данные: catalog_names
    -- (name); код без названия в базе отображается кодом (D15)

source_types(code TEXT PRIMARY KEY)
    -- словарь типов источников данных записи (03-data-model.md §13, D13):
    -- сиды — book, handbook, journal, standard, spec, datasheet, web;
    -- словарь — данные каталога (расширяется секцией catalog без правки
    -- кода); отображаемое название — данные: catalog_names (name);
    -- код без названия в базе отображается кодом (D15)

conditions(code TEXT PRIMARY KEY,
           unit_code TEXT NULL REFERENCES units(code),
           allow_negative INTEGER NOT NULL DEFAULT 0)
    -- условия измерения/контекста значения: Vce «напряжение коллектор-эмиттер, V»,
    -- freq «частота, Hz», pulse_duration «длительность импульса, us» …
    -- unit_code NULL — безразмерное условие; allow_negative = 1 (temp) — значению
    -- условия разрешено быть неположительным, по умолчанию условия положительны;
    -- ключ условия в файле наполнения — код (отдельной колонки нет);
    -- отображаемое название — данные: catalog_names (name; D15)

parameter_groups(code TEXT PRIMARY KEY, section_name TEXT NOT NULL,
                 sort_order INTEGER NOT NULL)
    -- группа параметров + имя секции файла наполнения и REST:
    --   electrical / «parameters»
    --   limiting   / «ratings»
    --   dimensional/ «dimensions»
    -- section_name — ключ формата и REST (ASCII), не отображаемый текст;
    -- отображаемое название группы — данные: catalog_names (name; D15);
    -- порядок — sort_order

parameters(code TEXT PRIMARY KEY,
           group_code TEXT NOT NULL REFERENCES parameter_groups(code),
           unit_code TEXT NULL REFERENCES units(code),
           value_type TEXT NOT NULL                          -- exact | at_least | at_most |
                                                              -- range | limits | text | enum
           value_ceiling REAL NULL,                          -- потолок значения (например, %)
           allow_negative INTEGER NOT NULL DEFAULT 0,        -- 1 — значению разрешено быть
                                                              -- неположительным (температурные
                                                              -- пределы), по умолчанию > 0
           validation_rule TEXT NULL REFERENCES validation_rules(code),
           sort_order INTEGER NOT NULL, is_active INTEGER NOT NULL DEFAULT 1,
           priority TEXT NULL)
    -- приоритет — градация значимости параметра: primary (основной) |
    -- secondary (дополнительный) | tertiary (побочный); NULL — не задана,
    -- ранжируется как secondary (03 §5); порядок параметров внутри секции
    -- канонизации — (priority, sort_order); колонка последняя: позиция
    -- обязана совпадать с путём миграции ALTER TABLE ADD COLUMN (план 09 §9)
    -- отображаемое название параметра — данные: catalog_names (name; D15);
     -- отображаемое название градации — данные: catalog_names (подраздел
     -- priorities; названия словарей несёт только сид, D15)

parameter_kinds(parameter_code TEXT NOT NULL REFERENCES parameters(code) ON DELETE CASCADE,
                kind_code TEXT NOT NULL REFERENCES kinds(code) ON DELETE CASCADE,
                PRIMARY KEY (parameter_code, kind_code))
    -- применимость параметра к классам (D7): пустой набор = «все классы», включая
    -- добавленные в будущем; непустой — явный список (Tolerance: resistor + capacitor);
    -- значение неприменимого параметра у записи — ошибка валидации
    -- (parameter_not_applicable); ключ параметра в файле — код (внутри объекта
    -- значения по ключу "parameter")

parameter_enum_values(parameter_code TEXT NOT NULL REFERENCES parameters(code) ON DELETE CASCADE,
                      value TEXT NOT NULL, PRIMARY KEY (parameter_code, value))
    -- допустимые значения для value_type = enum (ТКЕ: Н90, М47, П33 …)

parameter_condition_sets(parameter_code TEXT NOT NULL REFERENCES parameters(code) ON DELETE CASCADE,
                         set_no INTEGER NOT NULL, PRIMARY KEY (parameter_code, set_no))
    -- альтернативные наборы условий: значение корректно, если подходит хотя бы один набор

parameter_condition_set_items(parameter_code TEXT NOT NULL, set_no INTEGER NOT NULL,
                              condition_code TEXT NOT NULL REFERENCES conditions(code),
                              mode TEXT NOT NULL,             -- required | optional
                              fixed_value REAL NULL,          -- условие-константа (Esr:
                                                               -- freq = 100 кГц): при заданном
                                                               -- значении mode = required,
                                                               -- значение в файле можно опустить
                                                               -- либо задать равным fixed_value
                                                               -- (явное значение константы
                                                               -- освобождено от требования
                                                               -- позитивности условия в
                                                               -- сопоставившемся наборе),
                              PRIMARY KEY (parameter_code, set_no, condition_code),
                              FOREIGN KEY (parameter_code, set_no)
                                  REFERENCES parameter_condition_sets(parameter_code, set_no)
                                  ON DELETE CASCADE)
    -- семантика набора: required — обязательны, optional — допустимы, остальные — запрещены
    -- (допустимые комбинации условий как данные); набор может состоять и из одних
    -- optional (DF с опциональной temp); fixed_value допустим только при mode = required

attributes(code TEXT PRIMARY KEY,
           group TEXT NULL,
           value_type TEXT NOT NULL,                           -- text | text_list | ltext | ltext_list |
                                                               -- bool | int | number | enum
           unit_code TEXT NULL REFERENCES units(code),
           validation_rule TEXT NULL REFERENCES validation_rules(code),
           sort_order INTEGER NOT NULL, is_active INTEGER NOT NULL DEFAULT 1)
     -- text/text_list — нотация и идентификаторы (ТУ, заказные коды), перевод не
     -- предполагается; ltext/ltext_list — локализуемый текст для чтения: значение без
     -- объявленного языка либо варианты по языкам (03 §10, D14)
     -- отображаемое название атрибута — данные: catalog_names (name; D15)

attribute_kinds(attribute_code TEXT NOT NULL REFERENCES attributes(code) ON DELETE CASCADE,
                kind_code TEXT NOT NULL REFERENCES kinds(code) ON DELETE CASCADE,
                PRIMARY KEY (attribute_code, kind_code))
    -- применимость атрибута к классам (D7): пустой набор = «все классы»,
    -- непустой — явный список (polarized: capacitor; structure: transistor + diode);
    -- ключ атрибута в секции attributes файла — код

attribute_enum_values(attribute_code TEXT NOT NULL REFERENCES attributes(code) ON DELETE CASCADE,
                      value TEXT NOT NULL, PRIMARY KEY (attribute_code, value))

validation_rules(code TEXT PRIMARY KEY)
    -- именованные код-валидаторы (межполевые правила); реестр реализаций — в internal/catalog;
    -- привязка — данными (в parameters.validation_rule / attributes.validation_rule);
    -- unknown правило в данных — ошибка импорта каталога (громко, не молча);
    -- строка — якорь FK привязок; описание правила — данные: catalog_names (name; D15)

kind_validation_rules(kind_code TEXT NOT NULL REFERENCES kinds(code) ON DELETE CASCADE,
                      validation_rule TEXT NOT NULL
                          REFERENCES validation_rules(code) ON DELETE CASCADE,
                      PRIMARY KEY (kind_code, validation_rule))
    -- правила, проверяемые для записи класса в целом (например, матрица исполнений
    -- электролитических конденсаторов), когда привязка к отдельному параметру бессмысленна

catalog_names(entity TEXT NOT NULL, code TEXT NOT NULL, value TEXT NOT NULL,
              field TEXT NOT NULL, lang TEXT NOT NULL, text_value TEXT NOT NULL,
              PRIMARY KEY (entity, code, value, field, lang))
     -- хранимые названия кодов (схема v17, D14; с версии 19 — названия всех
     -- кодов, D15): строка на язык.
     -- entity — подраздел каталога: kinds, designation_systems, units,
     -- categories, source_types, conditions, parameter_groups, parameters,
     -- attributes, validation_rules; либо словарь, связанный с кодом:
     -- materials, subclasses, adjustments, designation_fields, priorities
     -- (коды — реестры домена и catalog.Priority; названия несёт только
     -- сид, секция catalog файла наполнения этих подразделов не имеет);
     -- code — код определения либо значение словаря; value — код
     -- enum-значения ('' — само определение, только у parameters и
     -- attributes); field — name | symbol (только units) | description
     -- (только designation_systems);
     -- lang — код языка из реестра domain.Languages(); text_value — название.
     -- Названия всех кодов — данные (D15): на свежей базе таблица
     -- содержит названия сида (определения, enum-значения и словари,
     -- связанные с кодом), на существующей их вносит шаг миграции 19, а
     -- названия кодов, введённых данными, — импорты секции catalog;
     -- отображаемых названий в бандлах internal/i18n нет.
     -- Ссылка на определение полиморфная (entity + code), FK нет: целостность
     -- обеспечивает запись каталога — названия замещаются по объекту в одной
     -- транзакции со строкой определения (§5.4)
```

### 2.3. Устройства и данные

```
devices(id PK, kind_code TEXT NOT NULL REFERENCES kinds(code),
        system_code TEXT NOT NULL REFERENCES designation_systems(code),
        designation TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1,
        UNIQUE (kind_code, designation))
    -- designation — каноническая строка парсера (точный ключ внутри класса);
    -- system_code — система обозначений записи (gost/ost/pro/jedec/jis/other),
    -- фильтр и разбор

device_designation_fields(device_id NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
                           field TEXT NOT NULL,                -- состав — по системе
                                                             -- (03-data-model.md §2):
                                                             -- gost-полупроводники:
                                                             --   material, subclass, assembly,
                                                             --   feature, dev_number, letters,
                                                             --   construction, modification,
                                                             --   chip
                                                             -- pro: material, subclass,
                                                             --   dev_number, letters
                                                             -- jedec: junctions, dev_number,
                                                             --   letters
                                                             -- jis: junctions, subclass,
                                                             --   dev_number, letters
                                                             -- gost-резисторы: family, group,
                                                             --   dev_number, letters
                                                             -- gost-конденсаторы: prefix,
                                                             --   group, dev_number, letters
                                                             -- other (без разбора): явные поля
                                                             --   секции fields —
                                                             --   классификационные (material,
                                                              --   subclass, adjustment,
                                                              --   category, assembly) и
                                                              --   грамматические (series,
                                                              --   dev_number, letters)
                                                              -- все строгие системы и other:
                                                              --   производное поле base —
                                                              --   базовое обозначение (тип,
                                                              --   03-data-model.md §2.6)
                            text_value TEXT NULL, num_value REAL NULL,
                            PRIMARY KEY (device_id, field))
     -- разложение обозначения для фильтрации/вывода; поле всегда одно из пары значений
     -- (текст или число); заполнение — при создании записи парсером; сама система —
     -- колонка devices.system_code, не поле; текстовые значения — нормативные
     -- элементы обозначения (subclass, letters) либо коды словаря (material:
     -- si, ge… — D9; названия — данные: catalog_names, D15); base —
     -- производное (строгое вычисление из обозначения; для other — по явным
     -- series/dev_number), перезаписывается при Upsert вместе с полями

device_attribute_values(device_id NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
                        attribute_code TEXT NOT NULL REFERENCES attributes(code),
                        lang TEXT NOT NULL,
                        text_value TEXT NULL, num_value REAL NULL, bool_value INTEGER NULL,
                        sort_order INTEGER NOT NULL DEFAULT 0,
                        PRIMARY KEY (device_id, attribute_code, lang, sort_order),
                        CHECK (bool_value IS NULL OR bool_value IN (0, 1)))
     -- скалярные типы — одно значение на атрибут (замена целиком при
     -- записи секции); атрибуты типа text_list (spec) — список строк: по строке
     -- на элемент, sort_order — порядок списка
     -- (datasheetUrl упразднён в v13 — источники, §2.3);
     -- lang — язык варианта локализуемого атрибута (ltext, ltext_list, схема v18 —
     -- D14): lang = '' — значение без объявленного языка (простая форма файла
     -- наполнения; скалярные типы и списки без языка — всегда ''), lang = код
     -- языка реестра — вариант на язык; вариант на язык — своя строка (на элемент
     -- списка), длины списков по языкам не связаны

device_variants(id PK,
                device_id NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
                label TEXT NULL,             -- метка исполнения для карточки: «160 В», «0.125 Вт»
                sort_order INTEGER NOT NULL DEFAULT 0)
    -- исполнение типа: матрица «ёмкость × напряжение → габариты/масса» конденсаторов
    -- (электролитические — вариант на напряжение с диапазоном Cnom, плёночные — на ячейку
    -- Vnom × Cnom с признаком caseVariant; уникальность ячейки — движок, DDL её не выражает),
    -- ряды мощностей резисторов, паспорта обмоток реле. Для транзисторов/диодов не используется
    -- (раздельность записей уже задаётся буквой классификации в обозначении;
    -- группировка внутри номера разработки — производное поле base: блок
    -- «группа типа» карточки, 03-data-model.md §2.6)

device_variant_attribute_values(variant_id NOT NULL REFERENCES device_variants(id) ON DELETE CASCADE,
                                attribute_code TEXT NOT NULL REFERENCES attributes(code),
                                lang TEXT NOT NULL,
                                text_value TEXT NULL, num_value REAL NULL, bool_value INTEGER NULL,
                                sort_order INTEGER NOT NULL DEFAULT 0,
                                PRIMARY KEY (variant_id, attribute_code, lang, sort_order),
                                CHECK (bool_value IS NULL OR bool_value IN (0, 1)))
    -- атрибуты исполнений (03-data-model.md §7/§10 — атрибуты двухуровневые:
    -- запись и исполнение): конструктивные признаки, различающиеся по исполнениям
    -- (закон изменения сопротивления, вид конца вала, контактная группа паспорта реле);
    -- форма строк — как у device_attribute_values (text_list — по строке на элемент,
    -- lang — язык варианта локализуемого атрибута, схема v18);
    -- замена набора исполнений удаляет строки каскадом FK

parameter_values(id PK,
                 device_id NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
                 variant_id NULL REFERENCES device_variants(id) ON DELETE CASCADE,
                 parameter_code TEXT NOT NULL REFERENCES parameters(code),
                 value_exact REAL NULL,      -- для value_type = exact (предельные данные)
                 value_min REAL NULL, value_max REAL NULL,   -- границы
                 value_text TEXT NULL,       -- для text/enum
                 sort_order INTEGER NOT NULL DEFAULT 0)
    -- строка на значение: variant_id NULL — данные типа в целом (ТКЕ, tg δ, допуски),
    -- иначе — данные исполнения (Vnom=160 и Cnom=1…10 и diameter=8 в одном варианте);
    -- sort_order — относительный порядок одноимённых строк одного параметра;
    -- порядок разных параметров и секций каноничен по каталогу
    -- (sort_order групп и параметров — 03 §7, docs/fill-format.md §4),
    -- порядок файла наполнения значимостью не обладает;
    -- один параметр при нескольких наборах условий = несколько строк
    -- (например, «Icbo при 25 °C и при 85 °C» — две строки одного параметра);
    -- enum-параметры допускают несколько строк и при одних условиях —
    -- многозначный словарь (ряды номиналов, 07-r1-verification.md §11)

parameter_value_conditions(parameter_value_id NOT NULL
                              REFERENCES parameter_values(id) ON DELETE CASCADE,
                           condition_code TEXT NOT NULL REFERENCES conditions(code),
                           value REAL NOT NULL,
                           PRIMARY KEY (parameter_value_id, condition_code))

manufacturers(id PK, name TEXT NOT NULL UNIQUE)

device_manufacturers(device_id NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
                      manufacturer_id NOT NULL REFERENCES manufacturers(id) ON DELETE CASCADE,
                      PRIMARY KEY (device_id, manufacturer_id))

sources(id PK, code TEXT NOT NULL UNIQUE, title TEXT NOT NULL,
        type_code TEXT NOT NULL REFERENCES source_types(code),
        year INTEGER NULL, publisher TEXT NULL, edition TEXT NULL, isbn TEXT NULL)
    -- реестр источников данных записи (03-data-model.md §13, D13):
    -- библиографическое описание — редактируемые данные записи (как
    -- manufacturers/notes — не локализуемые строки, не каталожные
    -- отображаемые, D9 не затрагивает); code — стабильный ключ формата
    -- наполнения, назначаемый редактором (переименование — несовместимое
    -- изменение); upsert по коду — корневой секцией sources файла
    -- наполнения; чистка сирот (без единой ссылки) — адресная,
    -- по образцу производителей

source_persons(source_id NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
               pos INTEGER NOT NULL, role TEXT NOT NULL, name TEXT NOT NULL,
               PRIMARY KEY (source_id, pos))
    -- лица источника: авторы (role = author) и редакторы/составители
    -- (role = editor) — упорядоченные списки строк, по строке на элемент
    -- (образец text_list); семантика ролей — сервисный слой (CHECK
    -- не каталожный)

source_urls(source_id NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
            pos INTEGER NOT NULL, url TEXT NOT NULL,
            PRIMARY KEY (source_id, pos))
    -- ссылки на документацию источника: оригинал, зеркала, архивные
    -- копии; порядок значим (первый элемент предпочитаемый)

device_sources(device_id NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
               source_id NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
               note TEXT NULL, sort_order INTEGER NOT NULL DEFAULT 0,
               PRIMARY KEY (device_id, source_id))
    -- ссылки записей на источники данных (03-data-model.md §13):
    -- note — место в источнике («таблица 5.3», «с. 214»); замена секции
    -- sources записи — целиком; канонический порядок — по коду источника

device_analogs(device_id NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
               analog_device_id NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
               note TEXT NULL,
               PRIMARY KEY (device_id, analog_device_id),
               CHECK (device_id <> analog_device_id))
    -- направленные ссылки-аналоги (D8): device_id — запись-владелец ссылки (секция
    -- analogs этой записи), analog_device_id — аналог; note — характер замены именно
    -- в этом направлении (A→B и B→A — две независимые ссылки, могут существовать
    -- одновременно с разными note); ссылки между записями одного класса; несколько
    -- исходящих ссылок у записи — норма; карточка показывает исходящие («аналоги»)
    -- и встречные («кто ссылается») — встречные выбираются индексом по
    -- analog_device_id; автоподбор аналогов — вне модуля (бэкэнд-потребитель)

device_synonyms(device_id NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
                kind_code TEXT NOT NULL REFERENCES kinds(code),
                designation TEXT NOT NULL,
                note TEXT NULL, year_from INTEGER NULL, year_to INTEGER NULL,
                sort_order INTEGER NOT NULL DEFAULT 0,
                PRIMARY KEY (device_id, designation),
                UNIQUE (kind_code, designation))
    -- исторические названия записей — синонимы (03-data-model.md §9):
    -- обозначение-синоним не является записью и разрешается в запись-владельца
    -- (find, поиск — индексом по designation); note — происхождение имени,
    -- year_from/year_to — годы его употребления; kind_code — класс владельца
    -- (денормализация): UNIQUE с designation подкрепляет инвариант D11
    -- «синоним уникален в пределах класса» на уровне БД — параллельные
    -- писатели postgres не коммитят двух владельцев одного синонима
    -- (создание записи против заявки синонима сериализуется advisory lock — §4)

change_events(id PK, revision INTEGER NOT NULL,              -- data_revision ПОСЛЕ
                                                                -- инкремента той же
                                                                -- транзакции
              op TEXT NOT NULL,                               -- created | updated | deleted
              kind_code TEXT NOT NULL, designation TEXT NOT NULL,
              device_id INTEGER NOT NULL, previous_designation TEXT NULL)
    -- При переименовании updated хранит оба обозначения. Для остальных
    -- операций previous_designation остаётся NULL.
    -- поток изменений записей (change feed): по одному событию
    -- на применённую операцию записи устройств — источник инкрементальной
    -- синхронизации производных индексов сайта (закрывает и запись в обход
    -- сайт-обёртки: catalogctl напрямую в ту же базу); событие пишет та же
    -- транзакция записи, что инкрементирует data_revision, — событие
    -- и изменение данных атомарны; курсор потребителя — монотонный id события
    -- (id присваивается вставкой — плотный курсор при любом числе событий
    -- в транзакции и при инкрементах ревизии мимо фида); чтение — WHERE id > after
    -- ORDER BY id LIMIT n по первичному ключу (дополнительных индексов нет);
    -- FK намеренно нет — события deleted переживают удаляемую строку;
    -- это не аудит (акторов и before/after нет — история изменений — зона
    -- сайта); изменения каталога (catalog_revision) в фид не входят — для них
    -- ETag /catalog; чтение фида (LoadChangeEvents) — транзакцией чтения
    -- пула чтения REPEATABLE READ: страница событий и data_revision идут
    -- одним снимком СУБД, ревизия не опережает страницу; автоматической
    -- ретенции нет: рост ограничен редакционным масштабом, очистка —
    -- ручная (SQL), REST-пути очистки нет
```

Уникальность значений параметров на уровне БД сознательно не навязывается (дубль «параметр + одинаковые условия» возможен физически, отсекается движком валидации при записи через сервисы; прямой доступ к БД — вне контракта).

## 3. Индексы

| Индекс | Назначение |
|--------|-----------|
| `devices (kind_code, designation)` UNIQUE | точный поиск, `find` |
| `devices (system_code)` | фильтр/подсчёт по системе обозначений (в т.ч. совместно с `kind_code`) |
| `device_designation_fields (field, text_value)`, `(field, num_value)` | фильтры списка: материал, подкласс, серия, группа, номер… |
| `device_attribute_values (attribute_code, text_value)`, `(attribute_code, num_value)` | фильтры по атрибутам; текстовый фильтр — равенство строки значения, вариант на язык — своя строка, поэтому фильтр совпадает с текстом любого языка (D14) |
| `device_variant_attribute_values (attribute_code, text_value)`, `(attribute_code, num_value)` | фильтры по атрибутам исполнений (семантика одного исполнения) |
| `parameter_values (parameter_code, value_min)`, `(parameter_code, value_max)` | фильтры-диапазоны по параметрам (например, hfe ≥ 50) |
| `parameter_values (parameter_code, value_exact)` | фильтры-равенства по точным значениям (например, `Vnom = 25`) |
| `parameter_values (parameter_code, value_text)` | фильтры-равенства по enum/текстовым значениям (например, `TCC = М47`) |
| `parameter_values (device_id)` | карточка устройства; корреляционный seek параметрических фильтров — postgres в параметризованных планах выбирает узкий одиночный индекс (без него уходит в Materialize+Nested Loop по всей таблице значений — измерения в `qa/reports/`) |
| `parameter_values (variant_id)` | группировка значений по исполнению (карточка-матрица); корреляционный seek вариантных фильтров — как `(device_id)` выше |
| `parameter_values (device_id, parameter_code, value_min, value_max, value_exact)`, `(variant_id, parameter_code, value_min, value_max, value_exact)` | вариантная семантика параметрических фильтров (R8): предикат коррелирует строки значений с записью/исполнением — адресный seek по колонкам корреляции, включённые колонки значений делают индекс покрывающим (фильтры границ не выбирают строку таблицы); не префиксная замена одиночным `(device_id)`/`(variant_id)` — составные покрывающие выбирает sqlite (без них MULTI-INDEX OR с кандидатами по всей таблице на каждую пару запись×исполнение) и postgres в планах с литералами; одиночные остаются для параметризованных планов postgres (измерения — `qa/reports/`). Выбор планов требует актуальной статистики планировщика — обслуживание после массовой записи см. §4 |
| `device_variants (device_id)` | сборка карточки: исполнения записи |
| `manufacturers (name)` UNIQUE | поиск производителя при привязке |
| `device_analogs (analog_device_id)` | обратная сторона пары аналогов (карточка: «у кого аналог») |
| `device_synonyms (kind_code, designation)` UNIQUE | инвариант D11 на уровне БД: синоним уникален в пределах класса (конфликт вставки — доменная ошибка с перечитыванием владельца); заодно — разрешение синонима фильтром класса |
| `device_synonyms (designation)` | разрешение синонима без фильтра классом: find/поиск/автодополнение по историческому названию |
| `device_sources (source_id)` | адресная чистка сирот реестра источников (NOT EXISTS без полного анти-джойна) |

Полнотекстового поиска в первом релизе нет: `search` — префикс/подстрока по `designation` (`LIKE` с escape, переносимо; подстрока сопоставляется и с историческими названиями записи — `EXISTS` по `device_synonyms`) + фильтры. Регистронезависимость — нормализация к верхнему регистру на входе (канонизация обозначения), `LIKE` по канонической строке.

## 4. Диалекты

| Элемент | SQLite (modernc.org/sqlite) | PostgreSQL (pgx/v5 stdlib) |
|---------|------------------------------|-----------------------------|
| Соединение | файл; пул чтения (несколько соединений, размер из конфигурации) + одно выделенное соединение записи; на каждом соединении `PRAGMA foreign_keys = ON`, WAL, `busy_timeout`; весь DML — только в транзакциях соединения записи, вне транзакций — только SELECT из пула чтения; транзакции чтения пула чтения (снимок каталога, страница потока изменений с ревизией, пакетные чтения карточек) идут по одному снимку — уровень изоляции драйвером игнорируется, WAL-чтение и так держит стабильный снапшот на всё время транзакции | DSN, единый пул (`MaxOpen/MaxIdle/ConnMaxLifetime` из конфигурации); соединения открываются с runtime-параметром `jit=off` (дописывается в DSN, явный `jit=` не перекрывается): нагрузка модуля — короткие точечные запросы, а оценка стоимости плана параметрического поиска, раздутая коррелированными `EXISTS` вариантной семантики, включает LLVM-JIT — на слабых CPU компиляция стоит сотни мс при десятках мс выполнения (измерения — `qa/reports/`); транзакции чтения пула чтения — REPEATABLE READ (один снимок СУБД на все операторы: снимок каталога с ревизией, страница потока изменений с `data_revision`, пакетные чтения карточек — без смешивания состояний) |
| PK с автогенерацией | `INTEGER PRIMARY KEY AUTOINCREMENT` | `BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY` |
| id после вставки | `INSERT … RETURNING id` одним оператором (sqlite ≥ 3.35; modernc новее) | `INSERT … RETURNING id` |
| id после вставки без конфликта | `INSERT … ON CONFLICT DO NOTHING RETURNING id`; конфликт — нет строки (`inserted=false`) | `INSERT … ON CONFLICT DO NOTHING RETURNING id`; конфликт — нет строки (`inserted=false`) |
| Плейсхолдеры | `@имя` в тексте DML → `$n` (`positional`, единственный путь для обоих диалектов); modernc/sqlite связывает `$NNN` с аргументом NNN | то же: pgx — `$n` нативно; путь database/sql драйвера pgx имена `@имя`-аргументов отбрасывает, текст запроса не переписывает |
| DDL | единый переносимый текст (INTEGER/REAL/TEXT) | тот же текст; `RewriteDDL` диалекта подставляет PK и переписывает `INTEGER → BIGINT`, `REAL → DOUBLE PRECISION` (sqlite хранит int64/float64 — postgres INTEGER/REAL уже́ не паритет: диапазон id и бит-точность значений) |

`INSERT … RETURNING` непереносим — получение id обёрнуто в метод диалекта (`InsertReturning`); сигнатура фиксируется на этапе 3.

Писатели параллельны только на postgres (sqlite — одно выделенное соединение записи); конфликт уникальности при вставке подавляется атомарно (`ON CONFLICT DO NOTHING`, поведение обоих диалектов совпадает — подавленная вставка не является ошибкой, транзакция остаётся рабочей). Метод диалекта `InsertIfAbsentReturningID` возвращает id и признак вставки: `inserted=false` — строка уже есть (вставлена конкурирующей транзакцией), id перечитывает вызывающий код; так обрабатываются вставка устройства и создание производителей. Для таблиц с составным PK и без суррогатного id (связи производителей, атрибуты, аналоги записи) используется переносимый `Tx.InsertIfAbsent` — тот же признак вставки по `RowsAffected`, без `RETURNING` (postgres-ветка `InsertIfAbsentReturningID` дописывает `RETURNING id` — колонки id у этих таблиц нет) — параллельные писатели не получают ошибок уникальности. Исключение — `device_synonyms`: подавленная вставка (UNIQUE `(kind_code, designation)`, инвариант D11) — доменная ошибка `svc_synonym_conflict_other` с перечитыванием владельца — заявка проигравшего конкурентного писателя отвергается, а не молчит.

PostgreSQL блокирует обозначения одного класса до проверки уникальности записей и синонимов. Метод `LockDesignations` сортирует ключи и вызывает `pg_advisory_xact_lock` для каждого из них. Блокировки действуют до конца транзакции. В набор входят адрес записи, новый адрес при переименовании, заявленные синонимы и цели явно заданных ссылок на аналоги. Общий порядок блокировок предотвращает взаимную блокировку при встречных ссылках. Удаление блокирует адрес удаляемой записи.

В SQLite у каждого экземпляра приложения одно соединение записи. Для файла оно начинает транзакцию с `BEGIN IMMEDIATE`. Поэтому даже при нескольких экземплярах приложения следующий писатель проверяет адрес и версию после завершения предыдущей транзакции. Соединения чтения работают в прежнем режиме WAL.

Обслуживание статистики планировщика — метод диалекта `MaintainStats` (вызов — хранилищем `DB.MaintainStats`, сервисным слоем `App.MaintainStats`; импортёр вызывает его сам после применения записей с изменениями — `added/updated > 0`; dry-run, повторный импорт без изменений, `catalog import` и файлы только с секцией `sources` обслуживание не запускают: таблицы реестров в путях поиска не участвуют). SQLite: `PRAGMA analysis_limit=400` + `ANALYZE` на выделенном соединении записи (приближённая статистика, миллисекунды; без `sqlite_stat1` планировщик предпочитает индексы значений составным индексам корреляции — §3). PostgreSQL: `ANALYZE` таблиц данных путей поиска (записи, исполнения, значения параметров, поля и атрибуты); между вызовами статистику поддерживает autovacuum, вызов снимает окно усталой статистики сразу после массовой записи — границы параметрических фильтров связываются параметрами, и планировщик не видит их значений в оценке селективности.

## 5. Версия схемы, сидирование и миграции

Механизм миграций — только вперёд от базовой версии `SchemaBaseline` (`internal/storage`): шаги реестра поднимают существующую базу до версии модуля, одна транзакция на шаг; свежая база создаётся целиком `EnsureCreated`; базы старее baseline пересоздаются импортом, новее модуля — отказ. Полный регламент — `09-schema-migrations.md`.

1. `EnsureCreated` выполняет полный DDL (`CREATE … IF NOT EXISTS`) и записывает `schema_version = N` (N — константа модуля, инкрементируется при любом изменении DDL либо изменении состава хранимых данных записи) и `catalog_revision = 1`, `data_revision = 1`; вставка меты — `INSERT … SELECT … WHERE NOT EXISTS` с атомарным подавлением конфликта уникальности (`ON CONFLICT DO NOTHING`) — конкурентное создание той же меты ошибки не даёт.
2. Если база уже существует: читается `schema_version`; несовпадение — `*domain.Error{Code: schema_version_mismatch}` с текстом «версия схемы базы (N) не совпадает с версией модуля (M); если база старее — выполните migrate, если новее — обновите модуль»; продолжение работы запрещено — тихая порча данных исключена, подъём прежней версии — только явный `migrate` (план 09). Версия ниже минимально поддерживаемой — код `schema_version_unsupported` с текстом «версия схемы базы (N) ниже минимально поддерживаемой (B); пересоздайте базу: удалите файл/базу и выполните import актуальным модулем». `EnsureCreated` сверяет версию **до** выполнения DDL: база прежней версии получает отказ без изменений — частичное применение новой схемы до отказа исключено. Отсутствие таблицы `schema_meta` (не инициализированная база, файл другой программы, повреждённая база) — отдельный код `database_not_initialized` с текстом «база данных не инициализирована или не является базой модуля; выполните init (CLI) или EnsureCreated». Текущая версия **20** добавляет `devices.version` и `change_events.previous_designation` для атомарного переименования (§6). Версия 19: названия стартового каталога и словарей, связанных с кодом, и типы локализуемых атрибутов — в данные (D15). DDL не меняется: шаг реестра миграций вставляет существующей базе отсутствующие группы названий сида — для кодов каталога этой базы и по кодам реестров словарей — и переводит оставшиеся `text`/`text_list` локализуемые атрибуты сида в `ltext`/`ltext_list` той же списочности, `BumpCatalogRevision` (план 09). Версия 18 — язык в ключе строк значений атрибутов (D14) — колонка `lang` и составной PK `(device_id, attribute_code, lang, sort_order)` таблиц `device_attribute_values` и `device_variant_attribute_values`; локализуемые атрибуты (`ltext`, `ltext_list`) хранят вариант на язык строкой, `lang = ''` — значение без объявленного языка; шаг реестра миграций пересоздаёт таблицы, существующие строки переносятся с `lang = ''` (значения и карточки не меняются), `BumpDataRevision` (план 09). Версия 17 — таблица `catalog_names`: названия каталога строкой на язык; шаг аддитивный, без обработки данных (названия всей базы приносит шаг 19), `BumpCatalogRevision`. Версия 16 — колонка `priority` таблицы `parameters` — градация значимости параметра (`primary`/`secondary`/`tertiary`, NULL — не задана, ранжируется как `secondary`; 03 §5), канонический порядок параметров внутри секции — композитный `(priority, sort_order)`; первый шаг реестра миграций (`ALTER TABLE … ADD COLUMN` + `BumpCatalogRevision`, план 09). Базовая — `SchemaBaseline = 15`: инвариант D11 на уровне БД — колонка `kind_code` и `UNIQUE (kind_code, designation)` таблицы `device_synonyms` (синоним уникален в пределах класса независимо от пути записи), сериализация заявок обозначений — метод диалекта `LockDesignations` (§4); 15 — первая версия с механизмом миграций (реестр шагов ведёт историю от неё, инкремент версии выше базовой сопровождается шагом — план 09). Версия 14 — составные покрывающие индексы `parameter_values (device_id, parameter_code, value_min, value_max, value_exact)` и `(variant_id, parameter_code, value_min, value_max, value_exact)` — адресный seek вариантной семантики параметрических фильтров (R8) по колонкам корреляции без выборки строки таблицы (§3) — и обслуживание статистики планировщика после массовой записи импорта (`MaintainStats` диалекта, §4). Версия 13 — источники данных записи (D13, 03-data-model.md §13) — словарь `source_types`, реестр `sources` с лицами (`source_persons`) и ссылками (`source_urls`), ссылки записей `device_sources`; атрибут `datasheetUrl` упразднён — указатели на документацию несут `urls` источников. Версия 12 — таблица `device_variant_attribute_values` — атрибуты исполнений записей (двухуровневые атрибуты, 03-data-model.md §7/§10). Версия 11 — колонка `sort_order` и составной PK `(device_id, attribute_code, sort_order)` таблицы `device_attribute_values` — атрибуты типа `text_list` (списки строк: `notes`, `spec`) хранятся построчно. Версия 10 — таблица `device_synonyms` — исторические названия записей (синонимы — 03-data-model.md §9). Версия 9 — таблица `change_events` — поток изменений записей (change feed; события пишет та же транзакция, что инкрементирует `data_revision`). Версия 8 — производное поле `base` в `device_designation_fields` (03-data-model.md §2.6); базы версий ниже 15 (базовой) пересоздаются импортом.
3. **Сиды каталога** (`seed/`, форма — та же секция `catalog` файла наполнения: коды, структурные поля и названия — D9, D14, D15): единицы (латинские коды), условия, группы, именованные правила, системы обозначений и применимость к классам, стартовые каталоги параметров/атрибутов пяти классов (`03-data-model.md`) и названия стартового каталога и словарей, связанных с кодом, на языках реестра (`seed/names_en.go`, `seed/names_ru.go`). Применяются при `EnsureCreated` на пустую базу — названия записываются строкой на язык в `catalog_names` (на свежей базе — 986 строк: 493 группы × 2 языка); содержимое каталога — данные, поэтому его эволюция не требует изменения `schema_version` (новый параметр — строка). Полнота названий закреплена пин-тестами `seed/seed_test.go` и `seed/names_internal_test.go`: `TestSeedNames` требует, чтобы каждый именуемый код сида и каждый код словарей, связанных с кодом, имел название на каждом языке реестра (единицы — ещё символ, системы обозначений — пояснение, enum-значения атрибутов — названия), `TestSeedNamesMirror` — чтобы наборы ключей en и ru совпадали по каждой группе. Бандлы `internal/i18n` отображаемых названий не содержат — только строки интерфейса. Сидирование идёт внутренним путём, правило импорта `name.en` не применяется.
4. Каталог может расширяться файлом наполнения (секция `catalog`) или экспортироваться целиком (`catalog export`); импорт каталога — **upsert по коду**: вставка новой строки либо обновление полей существующей (enum-значения, наборы условий и применимость `parameter_kinds`/`attribute_kinds` замещаются целиком; незаданные — нулевой `sort_order` и пустая градация `priority`, как их опускает экспорт, — у существующей строки сохраняются из действующей строки); удаление строк каталога файлом не поддерживается — только деактивация (`is_active = 0`); round-trip идемпотентен (экспорт включает все строки, включая сиды, и ключи всех групп названий, в том числе пустых, D15; названия словарей, связанных с кодом, экспорт не пишет — их несёт только сид); повторный импорт идентичного каталога — без изменений: гипотетический снимок применения сравнивается с текущим (порядок строк и подсписков — по множествам: чтение БД упорядочивает канонически, хранение порядок входа не фиксирует), ничего не пишется и `catalog_revision` не инкрементируется (как `Skipped` у записей и определений источников — отчёт импорта отличает «расширен» от «без изменений»); валидация метасхемы при импорте (единицы/условия/enum существуют, наборы условий корректны, правила известны, градация значимости — из реестра). Пропуск ключа группы или `null` сохраняет переводы. Заданный объект заменяет их целиком. Пустой объект очищает `symbol`, `description` или название отдельного enum-значения. Экспорт передаёт такие группы как `{}`, чтобы при переносе удалить прежние переводы в целевой базе. Импорт требует `name.en` при создании определения (`meta_name_en_required`) и при замене его названия (`meta_name_en_missing`). Полный экспорт свежей базы содержит названия всех определений, включая коды сида (D15). Импорт допускает только две смены типа атрибута, `text` → `ltext` и `text_list` → `ltext_list`.
   До записи определений импорт условно увеличивает `catalog_revision`
   в транзакции записи. Условие требует совпадения ревизии со снимком,
   по которому прошли слияние и проверка. При конфликте импорт откатывает
   транзакцию и повторяет слияние исходного входа с актуальным снимком.
   Так независимые правки `name` и `symbol` одной единицы сохраняются.

   После резервирования ревизии импорт проверяет затронутые записи
   и исполнения по итоговому каталогу. Новые нарушения отменяют всю
   транзакцию вместе с изменением ревизии. Явная деактивация разрешена.
   В PostgreSQL хранилище явно задаёт писателям уровень `READ COMMITTED`.
   После ожидания блокировки импорт видит данные завершившегося писателя
   независимо от уровня изоляции по умолчанию в базе.
   При создании, обновлении и переименовании записи
   транзакция удерживает разделяемую блокировку строки `catalog_revision`
   до фиксации. Если ревизия изменилась до получения блокировки,
   сервис перечитывает каталог в этой же транзакции. В SQLite писателей
   сериализует `BEGIN IMMEDIATE` для файла или единственное соединение
   для базы в памяти.

   Подтверждение смены констант или единиц не меняет строки значений.
   Меняется только `catalog_revision`. Предупреждения обычного импорта
   отражают проверку в транзакции, которая зафиксировала каталог.
   Контрольный прогон использует согласованный снимок чтения.
5. Изменение `catalog_revision`/`data_revision` — атомарным инкрементом (`UPDATE … SET value = value + 1`) один раз на изменение каталога или на каждую изменённую запись устройства (корректно при конкурентных записях; upsert с исходом `Skipped` ничего не меняет и не инкрементирует); REST отдаёт их в `ETag`. Транзакция, инкрементирующая `data_revision`, записывает и событие в `change_events` (change feed, §2.3): upsert с исходом `Added` — `created`, `UpdatedExisting` — `updated`, удаление — `deleted`; ревизия события — значение счётчика после инкремента, прочитанное в той же транзакции. При создании взаимных аналогов одна транзакция фиксирует все карточки группы и отдельное событие со своей ревизией для каждой из них. Снимок каталога (`LoadSnapshot`) читается одной транзакцией чтения вместе с `catalog_revision` — кэш не получает пару «определения из одного состояния, ревизия из другого»: ревизия быстрой проверки используется только для решения о перезагрузке, а кэш хранит ревизию из того же чтения, что и снимок.

## 6. Жизненный цикл записи

Для ключей `_add`, `_remove` и `variants_update` сервис заново вычисляет
содержимое затронутых секций после блокировки обозначений. При смене
ревизии каталога сервис повторяет операции над определениями с новым снимком.
Писатели реестра источников блокируют коды до чтения списков в общем порядке.
В PostgreSQL для этого служат транзакционные рекомендательные блокировки,
в SQLite запись ведёт одно соединение.
Операция `sources_remove` удаляет только связь. Очистка оставшихся без
ссылок источников выполняется при полной замене секции и удалении записи.

- `Upsert` — транзакция: разбор обозначения (класс + система + канонизация) → вставка устройства «если нет» (`ON CONFLICT DO NOTHING`, подавленная вставка — id перечитывается по `(kind, designation)`) либо поиск по `(kind, designation)`; строится слитое состояние записи (вход + текущие секции по правилам слияния) и канонически сравнивается с текущим — совпадение даёт исход `Skipped` без записи в БД и без инкремента ревизий; иначе применяются секции: атрибуты — REPLACE-семантика по строкам, параметры группы — delete+insert значений с условиями, секция `variants` — полная замена исполнений вместе с их значениями и атрибутами исполнений (`device_variant_attribute_values`, 03-data-model.md §7/§10), производители (секция `manufacturers`) — полная замена связей + чистка сирот `manufacturers` (NOT IN по `device_manufacturers`), аналоги — полная замена исходящих ссылок (разрешение обозначений в пределах класса; встречные ссылки других записей не затрагиваются — D8), синонимы — полная замена исторических названий (канонизация обозначений, уникальность в пределах класса — 03-data-model.md §9; создание записи с обозначением, занятым синонимом другой записи, отвергается), источники (секция `sources`) — полная замена ссылок + адресная чистка сирот реестра (03-data-model.md §13); ни одна секция не применяется частично при ошибке в любой (защита от частичного стирания). Поля разбора перезаписываются объединением: удаляются имена прошлых хранимых ∪ новые продукты разбора ∪ явные поля ∪ `base`, вставляются продукты разбора, действующие явные поля и производное `base` (для записей `other` — вычисленное по слитым `series`/`dev_number`). Параллельные писатели одной и той же записи (postgres) ошибок уникальности не получают: вставки устройства, производителей, связей и строк секций подавляют конфликт; строка, вставленная конкурентом после DELETE этой транзакции, сохраняет его значения. Исключение — синонимы: подавленная уникальностью `(kind_code, designation)` вставка — доменная ошибка (заявка конкурентного владельца того же синонима в классе не может молчать); заявки обозначений класса (обозначение записи + заявленные синонимы) сериализуются advisory lock до проверок (§4), создание записи против заявки синонима не проходит встречные проверки незамеченным.
- Версия `devices.version` начинается с 1. Каждое применённое обновление записи, в том числе через импорт, увеличивает её на единицу. Исход `Skipped` и изменения других записей версию сохраняют.
- `Rename` блокирует исходное и новое обозначения вместе с заявленными синонимами через `LockDesignations`. Операция проверяет ID, класс, старое обозначение и версию, затем проверяет доступность нового адреса. Условный `UPDATE` меняет обозначение и систему в той же строке и увеличивает версию. Сервис заново строит поля разбора и `base`, применяет секции и собирает карточку до фиксации транзакции. Одно событие `updated` содержит прежний `device_id`, новое `designation` и старое `previous_designation`. Ошибка отменяет все изменения.
- `Delete` — каскад из `devices` (FK ON DELETE CASCADE, включая обе стороны `device_analogs` и `device_synonyms`) + чистка сирот производителей и источников.
- `Get/Card` — устройство + система + поля обозначения + атрибуты + значения параметров с условиями + аналоги (исходящие и встречные) + производители + синонимы + источники; сборка группами каталога.
- Реестр источников — применение корневой секции `sources` файла наполнения (до записей): upsert по `code` (для лиц и ссылок доступны замена, `_add` и `_remove`), фактическое изменение инкрементирует `data_revision` (карточки показывают источники — ETag `/components` обязан измениться) без событий `change_events` по отдельным записям — как у производителей; повторный импорт того же файла ревизию не двигает (идемпотентность).

## 7. Совместимость данных и форматов

Совместимость с базами и файлами сторонних/прежних справочников не требуется и не гарантируется: единственная гарантия совместимости модуля — REST/Go API и версия схемы `schema_meta`. Преемственность на уровне эргономики — семантика секций, имена команд CLI, структура записи наполнения. Перенос внешних выборок данных (если потребуется) выполняется конвертацией в формат наполнения — задача этапа 6 плана работ, не контракт модуля.
