# Service template

Каркас Go-модулей с HTTP/OpenAPI, gRPC/protobuf и событийным взаимодействием через `go-sdk`.

## Проверка и локальное окружение

Нужны mise, Python 3 и Docker.

```sh
mise trust
mise install
mise run generate-module billing
mise run all
mise run local-up
```

`local-up` находит все `modules/*/compose.yaml`, генерирует контракты и собирает
Linux-бинарники через модульные задачи mise. Затем запускает общую инфраструктуру,
создаёт базы и пользователей из модульных `docker/mysql/init.sql` и поднимает
сервисы. SQL подготовки запускается при каждом старте, чтобы новые модули работали
и с уже существующим volume MySQL.

Корневой `compose.yaml` содержит Gateway, MySQL, RabbitMQ и Temporal с PostgreSQL. Каждый модуль описывает
свои сервисы, очередь, настройки подключения и подготовку базы у себя.

По умолчанию Gateway собирается из соседнего репозитория `../gateway` в образ
`distributed-programming-gateway:local`. При использовании заранее собранного
совместимого образа задайте `LOCAL_GATEWAY_IMAGE`. Общая конфигурация gateway
находится в `config/gateway/`, маршруты и объявления интерцепторов каждого
модуля — в `modules/<name>/config/gateway/`.

Перед `local-up` и `local-config` задача рекурсивно собирает `.yaml`/`.yml` из
этих каталогов в `dist/local/gateway/`. Учитываются модули с `compose.yaml`;
одноимённые файлы разных модулей не конфликтуют, удалённые конфиги убираются.
Этот каталог монтируется в `/config` read-only. YAML не объединяется скриптом:
проверка и merge по `kind`/`weight` выполняются самим gateway. При пересечении
маршрутов задавайте разные `weight`; больший вес имеет приоритет.

`local-up` сначала проверяет конфиги командой `check-config` из образа gateway,
затем запускает окружение. Хеш содержимого передаётся в Compose, поэтому повторный
`local-up` пересоздаёт gateway после изменения конфигов. Hot reload отсутствует.
Не редактируйте `dist/local/gateway/` вручную. Для полного окружения используйте
`mise run local-up`: он применяет ограничения на публикацию внутренних портов.
`local-config` показывает итоговый Compose, но не применяет его к последующему
прямому вызову `docker compose`. Исходные модульные Compose-файлы предназначены
также для доверенной отладки и не должны запускаться с опубликованными внутренними
портами в недоверенной сети.

Каждый новый модуль получает маршрут `/<name>/api/...` с удалением `/<name>`
перед проксированием на `<name>-service:8082` внутри Compose-сети. Например:

```sh
curl -X POST localhost/billing/api/public/v1/echo \
  -H 'Content-Type: application/json' -d '{"body":"привет"}'
curl -f localhost:15000/readyz
```

Gateway работает и без модулей: неизвестные маршруты возвращают 404.
Порты задаются через `LOCAL_GATEWAY_PORT` (80) и
`LOCAL_GATEWAY_HEALTH_PORT` (15000).

```sh
mise run local-config
mise run local-status
mise run local-logs
mise run local-down
```

`local-config` показывает объединённую конфигурацию без запуска контейнеров.
`local-down` сохраняет volumes с данными. Имя Compose-проекта задаётся через
`LOCAL_ENV_PROJECT` (по умолчанию `distributed-programming-local`).

По умолчанию публикуются только HTTP и health-порт Gateway. MySQL, RabbitMQ,
внутренние HTTP и gRPC доступны только внутри Compose-сети.

Для локальной отладки доверенного контура можно использовать:

```sh
mise run local-debug-config
mise run local-debug-up
```

Отладочные порты привязываются к 127.0.0.1. Это привилегированный режим: прямые
внутренние API обходят проверки Gateway, поэтому не предоставляйте к ним доступ
недоверенным процессам. Назначения задаются через `<MODULE>_GRPC_PORT`,
`<MODULE>_HTTP_PORT`, `<MODULE>_MESSAGE_HANDLER_PORT`, `LOCAL_MYSQL_PORT`,
`LOCAL_AMQP_PORT` и `LOCAL_AMQP_MANAGEMENT_PORT`.

```sh
curl -X POST localhost:8082/api/public/v1/echo \
  -H 'Content-Type: application/json' -d '{"body":"привет"}'
```

Ответ содержит `operationID`; consumer пишет `echo received` в JSON-лог.
Подробности контрактов, настроек и гарантий: [README шаблона](mise-tasks/generate-module.d/README.md.tpl).

## Демонстрационные данные

[Сиды, credentials и инструкция запуска](seeds/README.md).

## Ресурсные права

Inventory, Recipes, MealPlanner и Shopping самостоятельно хранят участников
своих ресурсов. Первый owner создаётся в той же транзакции, что и ресурс.
Права owner/editor/viewer проверяются в модуле-владельце; управление участниками
доступно через вложенный ресурс `members`. Глобальные права Authz и ресурсные
права независимы: Superuser не получает автоматически доступ к чужим ресурсам.
Внутренние вызовы проверки связанных ресурсов направляются в соответствующий
модуль через gRPC. Отдельного сервиса Access нет.

MealPlanner — источник истины для ACL плана и публикует версионированный полный
снимок в Inventory и Shopping. Inventory создаёт унаследованные права только
для инвентарей, которыми напрямую владеет хотя бы один owner плана; owner плана
получает на таком инвентаре роль editor. Shopping проецирует участников плана
на связанные недельные списки: owner плана остаётся owner списка, остальные
роли сохраняются. Прямые права инвентаря и списка хранятся отдельно от
унаследованных; эффективной считается более сильная из двух ролей. Изменение
состава инвентарей плана публикует тот же полный снимок, что и изменение
участников. Устаревшие версии снимка не применяются.

### Управление участниками MealPlanner

```mermaid
sequenceDiagram
    actor O as Owner плана
    participant G as Gateway
    participant M as MealPlanner
    participant ID as Identity
    participant DB as MySQL
    participant Q as RabbitMQ
    participant I as Inventory
    participant S as Shopping
    alt Grant
        O->>G: POST /api/public/v1/meal-plans/{planId}/members
        G->>M: Grant member
    else ChangeRole
        O->>G: PUT /api/public/v1/meal-plans/{planId}/members/{userId}
        G->>M: ChangeRole
    else Revoke
        O->>G: DELETE /api/public/v1/meal-plans/{planId}/members/{userId}
        G->>M: Revoke
    end
    M->>M: Предварительно проверить роль actor = Owner
    opt Grant или ChangeRole
        M->>ID: UserExists(user_id)
        ID-->>M: Пользователь найден
    end
    M->>DB: Begin UOW и LockResource(plan_id)
    DB-->>M: Прямые участники плана
    M->>M: Повторно проверить роль actor = Owner
    alt Self role change или отзыв последнего Owner
        M-->>G: 403
    else Повторная выдача той же роли или отзыв отсутствующего участника
        M-->>G: 204 без изменений
    else Изменение действительно требуется
        alt Новый участник
            M->>DB: INSERT meal_plan_members
        else Изменение роли
            M->>DB: UPDATE meal_plan_members
        else Отзыв существующего участника
            M->>DB: DELETE meal_plan_members
        end
        M->>Q: AuditRecordRequested и NotificationRequested
        M->>DB: Увеличить access_version и записать полный Outbox snapshot
        M-->>G: 204
        Q->>I: MealPlanAccessChanged
        Q->>S: MealPlanAccessChanged
    end
```

### Изменение инвентарей плана с несколькими владельцами

```mermaid
sequenceDiagram
    actor O as Owner плана
    participant G as Gateway
    participant M as MealPlanner
    participant I as Inventory
    participant DB as MySQL
    participant Q as RabbitMQ
    O->>G: PUT /api/public/v1/meal-plans/{id}/inventories
    G->>M: UpdatePlanInventories(selected_ids)
    M->>DB: Загрузить план и проверить Owner
    DB-->>M: Текущий список inventory_ids
    M->>M: Вычислить только newly linked IDs
    alt Добавлены новые инвентари
        M->>I: CheckOwners(actor, newly_linked_ids)
        I->>I: Проверить прямую роль Owner для actor на каждом новом Inventory
        I-->>M: Все новые привязки разрешены или отказ
    else Только сохранение или удаление существующих привязок
        Note over M: Повторно проверять владение уже связанными Inventory не требуется
    end
    alt Новый Inventory не принадлежит actor
        M-->>G: 403
    else Изменение разрешено
        M->>DB: Сохранить inventory_ids, включая пустой список
        M->>Q: AuditRecordRequested
        M->>DB: Увеличить access_version и записать полный snapshot в Outbox
        M-->>G: 204
        Q->>I: MealPlanAccessChanged с inventory_ids и всеми owners плана
    end
```

### Локальные права Inventory и Recipes

```mermaid
sequenceDiagram
    actor O as Owner ресурса
    participant G as Gateway
    participant R as Inventory или Recipes
    participant ID as Identity
    participant DB as MySQL
    participant Q as RabbitMQ
    O->>G: Создать Inventory или Recipe
    G->>R: Create resource
    R->>DB: Begin UOW, INSERT resource
    R->>DB: INSERT direct member с ролью Owner
    R->>Q: Outbox события создания и аудита
    R-->>G: 201
    O->>G: Grant или ChangeRole участника
    G->>R: POST /inventories/{inventoryId}/members или /recipes/{id}/members
    R->>R: Предварительно проверить прямую роль Owner
    R->>ID: UserExists(user_id)
    ID-->>R: Пользователь найден
    R->>DB: Begin UOW и LockResource(resource_id)
    DB-->>R: Direct members
    R->>R: Повторно проверить прямую роль Owner
    alt Self role change или удаление последнего Owner
        R-->>G: 403
    else Новый участник или изменение роли
        R->>DB: INSERT или UPDATE direct member
        R->>Q: AuditRecordRequested и NotificationRequested
        R-->>G: 204
    end
    O->>G: DELETE /inventories/{inventoryId}/members/{userId} или /recipes/{id}/members/{userId}
    G->>R: Revoke
    R->>DB: LockResource и повторно проверить Owner
    alt Прямой grant существует и отзыв допустим
        R->>DB: DELETE direct member
        R->>Q: AuditRecordRequested и NotificationRequested
        R-->>G: 204
    else Отзыв последнего Owner или самого себя
        R-->>G: 403
    end
    Note over R: Recipes использует только direct ACL. Inventory дополнительно объединяет direct и унаследованные права плана
```

### Прямые и унаследованные права Inventory

```mermaid
sequenceDiagram
    actor O as Direct Owner Inventory
    participant G as Gateway
    participant I as Inventory
    participant ID as Identity
    participant DB as MySQL
    participant Q as RabbitMQ
    O->>G: POST /inventories/{inventoryId}/members или PUT/DELETE /inventories/{inventoryId}/members/{userId}
    G->>I: Grant ChangeRole или Revoke
    I->>DB: Begin UOW, LockResource и загрузить direct members
    I->>I: Проверить, что actor имеет прямую роль Owner
    alt Grant или ChangeRole
        I->>ID: UserExists(user_id)
        ID-->>I: Пользователь найден
        alt Direct grant существует
            alt Роль уже совпадает
                I-->>G: 204 no-op
            else Роль действительно меняется
                I->>I: Проверить self role change и запрет понижения последнего Owner
                I->>DB: UPDATE direct member
                opt Прежняя роль была Owner, новая роль не Owner
                    I->>DB: Найти другого plan Owner с direct Owner на Inventory
                    alt Найден другой авторизатор
                        I->>DB: Переназначить granted_by на нового автора
                    else Другого автора нет
                        I->>DB: Удалить унаследованную авторизацию плана для Inventory
                    end
                end
                I->>Q: AuditRecordRequested и NotificationRequested
                I-->>G: 204
            end
        else Direct grant отсутствует
            I->>DB: INSERT direct grant, даже если у target есть inherited grant
            I->>Q: AuditRecordRequested и NotificationRequested
            I-->>G: 204
        end
    else Revoke
        alt Direct grant существует
            I->>I: Проверить запрет self revoke и последнего Owner
            I->>DB: DELETE direct grant
            opt Удалённый direct grant был Owner
                I->>DB: Найти другого plan Owner с direct Owner на Inventory
                alt Найден другой авторизатор
                    I->>DB: Переназначить granted_by на нового автора
                else Другого автора нет
                    I->>DB: Удалить унаследованную авторизацию плана для Inventory
                end
            end
            I->>Q: AuditRecordRequested и NotificationRequested
            I-->>G: 204
        else Direct grant отсутствует
            I->>DB: GetEffective(direct + inherited)
            alt Найден только унаследованный grant
                I-->>G: 403 ErrInheritedGrant
            else Эффективного grant нет
                I-->>G: 204 no-op
            end
        end
    end
```

### Применение snapshot прав в Inventory

```mermaid
sequenceDiagram
    participant Q as RabbitMQ
    participant I as Inventory
    participant DB as MySQL
    Q->>I: MealPlanAccessChanged(plan, owner, version, inventory_ids, members)
    I->>I: Validate snapshot и проверить, что AuthorizerID является Owner
    alt Snapshot некорректен
        I-->>Q: Ошибка обработки события
    else Snapshot корректен
        I->>DB: Ensure version row и SELECT version FOR UPDATE
        alt Snapshot version не новее текущей
            I->>I: Игнорировать stale snapshot
        else Snapshot новее
            I->>DB: Получить старые и новые Inventory IDs
            I->>DB: Заблокировать ресурсы в отсортированном порядке ID
            loop Для каждого нового Inventory
                I->>DB: Прочитать direct members
                alt Хотя бы один plan Owner является direct Owner Inventory
                    I->>I: Выбрать детерминированного authorizer
                else Ни один plan Owner не владеет Inventory
                    I->>I: Не выдавать наследуемый доступ к Inventory
                end
            end
            I->>DB: Удалить старые inherited grants этого плана
            loop Для каждого авторизованного Inventory
                I->>DB: Записать всех plan members как inherited grants
                Note over I: Роль Owner плана преобразуется в Editor Inventory
            end
            I->>DB: Сохранить новую version
        end
    end
```

### Применение snapshot прав в Shopping

```mermaid
sequenceDiagram
    participant Q as RabbitMQ
    participant S as Shopping
    participant DB as MySQL
    Q->>S: MealPlanAccessChanged(plan, owner, version, members)
    S->>S: Validate snapshot и проверить Owner в members
    S->>DB: Получить weekly list IDs плана в порядке ID
    loop Для каждого weekly list
        S->>DB: SELECT list FOR UPDATE
    end
    S->>DB: Ensure shopping_plan_access и SELECT version FOR UPDATE
    alt Snapshot version не новее текущей
        S->>S: Игнорировать stale snapshot
    else Snapshot новее
        S->>DB: DELETE только shopping_plan_members для плана
        loop Для каждого участника плана
            S->>DB: INSERT inherited member с исходной ролью
        end
        S->>DB: Обновить version и owner_id в shopping_plan_access
    end
    Note over S,DB: shopping_list_members не изменяется. Прямые grants остаются независимыми от проекции плана
    Note over S: GetEffective объединяет direct и inherited grants и выбирает более сильную роль
```

Схема ACL рассчитана на чистые базы. Старые миграции и таблицы централизованных
прав не используются; автоматический перенос прежних прав не предусмотрен.
Не запускайте новую версию поверх существующих данных без отдельного плана
миграции. Для проверки используйте изолированное окружение с новыми volumes.

## Сквозной Request ID

Gateway сохраняет входящий `X-Request-ID` либо генерирует случайный ID,
если заголовок отсутствует или пуст. Идентификатор передаётся в
`ProcessingContext.RequestId` и заголовке запроса к сервису.
HTTP/gRPC runtime сохраняет непрозрачный строковый ID в context и передаёт
его через metadata `x-request-id`. Платформа принимает от 1 до 255 печатных
ASCII-символов без пробелов по краям; при отсутствии или недопустимом
значении runtime генерирует новый ID. Это ограничение платформы для
совместимости HTTP, gRPC и хранения, а не требование формата UUID.
HTTP-сервисы возвращают свой ID в заголовке ответа; ошибки, сформированные
самим Gateway, могут не содержать заголовка.
BFF передаёт исходный `X-Request-ID` при вызове Notifications через Gateway
и проверяет совпадение ID в успешном ответе. Request ID не подтверждает
личность, подлинность запроса или его уникальность.

SDK event v0.0.6 самостоятельно управляет своим CorrelationID и не предоставляет
публичный setter. Поэтому исходный Request ID сохраняется в дополнительном
поле protobuf-события `request_id = 100`, а не заменяет CorrelationID, EventID,
revision или operation ID. `lib/event` записывает его перед Outbox и
восстанавливает до Inbox/UOW. Для новых event payloads добавляйте это поле,
а типы принимаемых событий регистрируйте в `domainevent.WithRequestID`.
Старые события и записи без ID остаются совместимыми. XA journal также хранит
исходный ID для восстановления регистрации.

Superuser может найти цепочку бизнес-аудита через
`GET /audit/api/public/v1/audit/entries?requestId=<ID>`. У одного запроса
может быть несколько событий и несколько записей аудита. Новая независимая пользовательская команда без входящего заголовка
получает новый Request ID, даже если работает с той же Saga. Расширенная настройка логирования и distributed tracing не входят
в этот этап.

## Числовые ограничения публичных команд

Каждый домен самостоятельно задаёт пределы новых команд: количество 1…1 000 000 000
базовых единиц, порции рецепта и плана 1…10 000. Внутренние значения int64/uint64
и ранее принятые Saga-операции сохраняют исходный диапазон. Проверка точности
JSON-чисел (0…2^53−1) — инфраструктурная функция `lib/runtime/jsonnumber`,
не бизнес-политика.

Новые ручные пополнения и покупки проверяются транзакционно; покупка также
учитывает запас для известного автоматического дефицита. Точный повтор ранее
принятой покупки сохраняет исходное количество, даже выше нового лимита.
Непредставимые исторические и асинхронные значения возвращают явную ошибку,
а не округляются. Глобальное резервирование числовой ёмкости не вводится.

## Хореографии

### Планирование блюда

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant M as MealPlanner
    participant R as Recipes
    participant Q as RabbitMQ
    participant I as Inventory
    participant S as Shopping
    C->>M: POST /mealplanner/api/public/v1/meal-plans/{planId}/items
    M->>M: Проверить ACL плана и загрузить настройки
    M->>I: gRPC CheckEditors(inventory IDs)
    I-->>M: Доступ к инвентарям
    alt План использует привязанные инвентари
        M->>M: Вычислить week_start в часовом поясе плана
        M->>M: Сохранить week_start, shopping_list_id пуст
    else Legacy-маршрут с явным списком
        M->>S: gRPC CheckEditor(shopping_list_id)
        S-->>M: Доступ к списку
        M->>M: Сохранить shopping_list_id, week_start пуст
    end
    alt Позиция с рецептом
        M->>R: gRPC GetRecipeSnapshot
        R-->>M: Снимок с ингредиентами
    else Отдельный продукт
        M->>I: gRPC GetProduct
        I-->>M: Продукт
    end
    M->>M: Сохранить позицию и Outbox
    M-->>C: 201
    M->>Q: MealPlanningRequested (revision + route)
    Q->>I: MealPlanningRequested
    I->>I: Идемпотентно распределить запасы и сохранить result_version
    I->>Q: AllocationCompleted (allocations, shortages, result_version, route)
    par Состояние блюда
        Q->>M: AllocationCompleted
        M->>M: ready или missing
    and Список покупок
        Q->>S: AllocationCompleted
        S->>S: Заблокировать источник, проверить tombstone и идемпотентность результата
        alt Legacy-маршрут с явным shopping_list_id
            S->>S: Согласовать потребности указанного списка
        else Недельный маршрут
            S->>S: Обработать источник по механике ленивой привязки
            Note over S,M: Создание списка и проверка актуального ACL показаны ниже
        end
    end
```

### Первая привязка недельного списка

До первой привязки недельный маршрут хранит в MealPlanner `week_start` и пустой
`shopping_list_id`. После `WeeklyShortagesRecorded` реальный ID сохраняется в
позиции, но в последующих событиях недельный маршрут по-прежнему передаётся как
`week_start` с пустым `shopping_list_id`. Список уникален для пары
`(plan_id, week_start)`, поэтому разные блюда одной недели используют один список.

```mermaid
sequenceDiagram
    participant I as Inventory
    participant Q as RabbitMQ
    participant S as Shopping
    participant M as MealPlanner
    I->>Q: AllocationCompleted (plan, item, revision, actor, week_start, result_version)
    Q->>S: AllocationCompleted (weekly route, shopping_list_id пуст)
    S->>S: LockWeeklySource(week_start, plan, item, revision)
    S->>S: RegisterAllocation(revision, result_version, hash)
    alt Источник уже отменён/отклонён или результат повторный
        S->>S: Игнорировать событие
    else Список ещё не привязан и дефицита нет
        S->>S: Зафиксировать результат без создания списка
    else Список уже привязан
        S->>S: Согласовать потребности в привязанном списке
    else Первый положительный дефицит
        S->>M: gRPC GetPlanAccess(plan_id)
        M-->>S: Полный актуальный снимок: owner, version, inventories, members
        S->>S: Применить свежую проекцию и проверить роль actor >= editor
        alt Доступ разрешён
            S->>S: EnsureWeekly(plan_id, week_start): создать или переиспользовать список без direct owner
            S->>S: BindWeeklySource(revision, list_id)
            S->>S: Записать Outbox WeeklyShortagesRecorded(week_start, list_id)
            S->>S: Согласовать потребности в том же transaction
            S->>Q: Опубликовать Outbox после commit
            Q->>M: WeeklyShortagesRecorded(plan, item, revision, week_start, list_id)
            M->>M: Привязать ID только если revision и week_start ещё актуальны
        else Доступ запрещён
            S->>S: RejectWeeklySource: tombstone, не привязывать источник и не создавать потребности
            S->>Q: WeeklyShortagesRejected(plan, item, revision, actor, week_start)
            Q->>M: WeeklyShortagesRejected
            M->>M: Проверить текущую revision, перевести в cancelling и отправить уведомление
            M->>Q: MealCancellationRequested(week_start, shopping_list_id пуст)
            par Освобождение резервов
                Q->>I: MealCancellationRequested
                I->>I: Отменить allocation и освободить резервы
                I->>Q: AllocationCancelled(week_start)
                Q->>M: AllocationCancelled
            and Tombstone источника в Shopping
                Q->>S: MealCancellationRequested
                S->>S: Отменить weekly source и его потребности, если они уже появились
                S->>Q: ShortagesCancelled(week_start)
                Q->>M: ShortagesCancelled
            end
            M->>M: Перевести позицию в cancelled после обоих подтверждений
        end
    end
```

### Наследование доступа плана

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant M as MealPlanner
    participant Q as RabbitMQ
    participant I as Inventory
    participant S as Shopping
    C->>M: GET /api/public/v1/meal-plans/{id}/sharing-preview
    M->>M: Проверить, что actor — owner плана
    M->>S: gRPC ListWeeklyLists
    S-->>M: ID и названия существующих недель
    M-->>C: inventoryIds + weeklyLists
    C->>M: Изменить инвентари плана или выдать/изменить/отозвать роль
    M->>M: Изменить membership, увеличить access_version, записать Outbox
    M-->>C: 204
    M->>Q: MealPlanAccessChanged (plan, owner, version, inventoryIds, members)
    par Проекция Inventory
        Q->>I: MealPlanAccessChanged
        I->>I: Inbox, заблокировать версию, пропустить stale snapshot
        I->>I: Заблокировать старые и новые инвентари в порядке ID
        alt Среди owners плана есть direct owner инвентаря
            I->>I: Заменить inherited grants, owner плана → editor инвентаря
        else Нет owner плана с прямым владением инвентарём
            I->>I: Не создавать inherited grants для этого инвентаря
        end
    and Проекция Shopping
        Q->>S: MealPlanAccessChanged
        S->>S: Inbox, заблокировать weekly lists по ID, затем plan_access
        S->>S: Пропустить stale snapshot, заменить inherited members и версию
        S->>S: Сохранить direct list grants, owner плана → owner списка
    end
    Note over I,S: Каждая проекция хранит версию и игнорирует снимки с версией не новее текущей
    Note over I: При отзыве direct owner инвентаря Inventory ищет другого owner плана с direct owner. Если его нет, снимает авторизацию этого плана на инвентарь
```

### Сериализация прямых и унаследованных прав Shopping

Прямые Grant/Revoke и применение снимка плана используют одинаковый порядок
блокировок: строка списка (или списки в стабильном порядке ID), затем строка
`shopping_plan_access`. Проверка эффективной роли выполняется после блокировок.

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant S as Shopping
    participant Q as RabbitMQ
    par Прямой Grant/Revoke участника списка
        C->>S: Grant или Revoke member
        S->>S: LockResource(list_id) FOR UPDATE
        S->>S: Lock plan_access для weekly list
        S->>S: Прочитать direct + inherited ACL и повторно проверить actor
        alt Grant
            S->>S: Создать или изменить только direct grant
            S-->>C: 204
        else Revoke с direct grant
            S->>S: Удалить direct grant, inherited grant остаётся
            S-->>C: 204
        else Revoke только inherited grant
            S-->>C: 403 ErrInheritedGrant (унаследованное право нельзя отозвать напрямую)
        else Revoke без grant
            S-->>C: 204 (no-op)
        end
    and Обновление проекции плана
        Q->>S: MealPlanAccessChanged
        S->>S: Заблокировать связанные weekly lists по ID
        S->>S: Заблокировать shopping_plan_access
        S->>S: Заменить inherited members и обновить version
    end
    Note over S: Общий порядок list → plan_access сериализует операции: прямой Grant/Revoke читает ACL до или после полного обновления, но не посередине
```

### Покупка и пополнение запасов

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant S as Shopping
    participant Q as RabbitMQ
    participant I as Inventory
    participant M as MealPlanner
    C->>S: POST /shopping/api/public/v1/shopping-lists/{listId}/demands/{demandId}/purchases
    S->>S: Проверить effective editor списка, заблокировать Demand
    S->>I: gRPC CheckInventoryAccess
    I-->>S: Доступ к инвентарю
    S->>S: Сохранить Purchase, увеличить purchased, Outbox
    S-->>C: 202
    S->>Q: PurchaseConfirmed
    Q->>I: PurchaseConfirmed
    I->>I: Пополнить stock один раз по operation_id и сохранить source
    I->>Q: StockReplenished (actual list_id + meal source, если есть)
    par Подтверждение пополнения
        Q->>S: StockReplenished
        S->>S: replenished
    and Связь с блюдом
        Q->>M: StockReplenished
        alt Ручная потребность
            M->>M: Нет связанной ревизии, пропустить
        else Совпала текущая revision и источник
            opt WeeklyShortagesRecorded ещё не дошёл, но покупка уже пришла
                M->>M: Привязать фактический list_id из StockReplenished к week_start
            end
            M->>Q: MealPlanningRequested (extend=true, operation_id, actual list_id)
        else Старая или заменённая revision
            M->>Q: MealPlanningRequested (skip_replenishment_allocation)
        end
    end
    opt Автоматическая потребность
        Q->>I: MealPlanningRequested
        I->>I: Проверить operation_id, идемпотентно расширить резерв
        I->>Q: PurchaseAllocationResolved
        par История покупки
            Q->>S: PurchaseAllocationResolved
            S->>S: Сохранить результат привязки покупки
        and Результат распределения
          opt Резерв расширен
            I->>Q: AllocationCompleted (result_version + 1, weekly route)
            par Состояние блюда
                Q->>M: AllocationCompleted
                M->>M: ready или missing
            and Остаток потребности
                Q->>S: AllocationCompleted
                S->>S: Обновить дефицит
            end
          end
        end
    end
```

### Приготовление блюда

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant M as MealPlanner
    participant Q as RabbitMQ
    participant I as Inventory
    C->>M: POST /mealplanner/api/public/v1/meal-plans/{planId}/items/{itemId}/completion
    M->>M: ready → completing, Outbox
    M-->>C: 204
    M->>Q: MealCompletionRequested (revision + route)
    Q->>I: MealCompletionRequested
    I->>I: Проверить revision/route и списать резервы из физических запасов
    I->>Q: AllocationConsumed (weekly: week_start + пустой list_id, legacy: explicit list_id)
    Q->>M: AllocationConsumed
    M->>M: Подтвердить только совпадающую revision/route, completing → completed
```

### Отмена блюда

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant M as MealPlanner
    participant Q as RabbitMQ
    participant I as Inventory
    participant S as Shopping
    C->>M: POST /mealplanner/api/public/v1/meal-plans/{planId}/items/{itemId}/cancellation
    M->>M: cancelling, Outbox с текущей revision и route
    M-->>C: 204
    M->>Q: MealCancellationRequested (weekly: week_start + пустой list_id)
    par Освобождение резервов
        Q->>I: MealCancellationRequested
        I->>I: Отменить allocation и освободить резервы по revision/route
        I->>Q: AllocationCancelled (тот же route)
        Q->>M: AllocationCancelled
    and Отмена потребностей
        Q->>S: MealCancellationRequested
        alt Weekly route (week_start задан)
            S->>S: Поставить tombstone по plan/item/revision/week, list может ещё не существовать
            S->>S: Отменить потребности, если weekly source уже привязан
        else Legacy explicit list route
            S->>S: Поставить tombstone и отменить потребности в указанном list_id
        end
        S->>Q: ShortagesCancelled (тот же route, даже если weekly list ещё не создан)
        Q->>M: ShortagesCancelled
    end
    M->>M: Проверить revision, после обоих подтверждений — cancelled
```

### Замена ревизии и перенос между неделями

```mermaid
sequenceDiagram
    actor C as Клиент через Gateway
    participant M as MealPlanner
    participant Q as RabbitMQ
    participant I as Inventory
    participant S as Shopping
    C->>M: PUT или PATCH /mealplanner/api/public/v1/meal-plans/{planId}/items/{itemId}
    alt Та же неделя и SameDefinition
        M->>M: Изменить время, сохранить revision, route и резервы
        M-->>C: PATCH 204 / PUT 202
    else Изменение определения или перенос в другую неделю
        M->>M: Сохранить pending replacement, cancelling
        M-->>C: PATCH 204 / PUT 202
        M->>Q: MealCancellationRequested (старая revision и старый route)
        par Inventory
            Q->>I: MealCancellationRequested
            I->>I: Освободить старые резервы по старому route
            I->>Q: AllocationCancelled
            Q->>M: AllocationCancelled
        and Shopping
            Q->>S: MealCancellationRequested
            S->>S: Tombstone старого source, отменить его потребности
            S->>Q: ShortagesCancelled
            Q->>M: ShortagesCancelled
        end
        M->>M: После обоих ack создать новую revision
        M->>M: Для weekly route очистить list_id и вычислить новый week_start
        M->>Q: MealPlanningRequested (новая revision и новый route)
        Q->>I: MealPlanningRequested
        I->>Q: AllocationCompleted
        par Новое состояние
            Q->>M: AllocationCompleted
            M->>M: ready или missing
        and Новые потребности
            Q->>S: AllocationCompleted
            alt Положительный дефицит и доступ к списку
                S->>M: gRPC GetPlanAccess (только для первой привязки)
                M-->>S: Текущий snapshot ACL
                S->>S: Проверить actor, создать или переиспользовать список недели
                S->>Q: WeeklyShortagesRecorded
                Q->>M: WeeklyShortagesRecorded
                M->>M: Привязать ID к новой revision, если она ещё актуальна
            else Нулевой дефицит
                S->>S: Сохранить результат без списка
            else Отказ ACL при первой привязке
                S->>Q: WeeklyShortagesRejected
                Q->>M: WeeklyShortagesRejected
                M->>M: cancelling
                M->>Q: MealCancellationRequested (новая revision)
                Note over M,S: Компенсация как на диаграмме отмены
            end
        end
    end
```

## Temporal: оркестрация подписки

Subscription использует Temporal для долгоживущего процесса:
создание → ожидание подтверждения оплаты → выдача доступа → активация →
уведомление → истечение срока и отзыв прав. При неудачной выдаче доступов
workflow выполняет компенсирующий отзыв. Отказ уведомления не отменяет подписку.
MealPlanner/Inventory/Shopping сохраняют событийную хореографию.

Локальный Compose включает Temporal Server 1.29.1, PostgreSQL 16 и отдельный
subscription-worker. Temporal хранит историю workflow в PostgreSQL;
Subscription хранит бизнес-состояние в своей MySQL. Ни один из новых
внутренних портов не публикуется. Это конфигурация для разработки.
Оплата пока симулируется подтверждением Superuser, без денежных операций;
описание публичных маршрутов и состояний — в [Subscription](modules/subscription/README.md).

## Новый модуль и миграции

```sh
mise run generate-module billing
mise run //modules/billing:all
mise run //modules/billing:generate-migration "Create invoices table"
```

Исходник шаблона находится в `mise-tasks/generate-module.d` и не входит в `go.work`
или список модулей mise. Все файлы шаблона имеют суффикс `.tpl`.
Генератор записывает их в `modules/<name>` без этого суффикса, переименовывает module path, импорты,
каталог `internal/template`, protobuf-сервисы, CLI/env-префиксы и модульный Compose.
Затем генерирует Go-код из контрактов и добавляет модуль в `go.work`.
Имя модуля должно соответствовать `[a-z][a-z0-9_]*`; существующий каталог не перезаписывается.

Генерация рекурсивно находит все `.proto` внутри модуля, включая `internal` и
другие директории. Go-файлы создаются рядом с исходными схемами.
Protobuf-дескрипторы используют путь с именем модуля, например
`billing/api/events/events.proto`. Это позволяет импортировать контракты разных
модулей в одном приложении без конфликта регистрации одинаковых имён `.proto`.
В `.proto` import задаётся от общей директории `modules`, например
`import "billing/internal/messages/types.proto";`. Один и тот же файл всегда
должен иметь один канонический путь, включая имя модуля. Для импорта Go-пакетов
между директориями задаётся полный `go_package`, например
`billing/internal/messages;messages`. Импорт контрактов между Go-модулями
оформляется через `require` и локальный `replace` в `go.mod`.

Генератор миграций создаёт `version<timestamp>.go` и регистрирует миграцию в
`factory.go`. Пока `Up` не реализован, миграция возвращает ошибку. Версия всегда
больше существующих, в том числе при генерации нескольких миграций в одну секунду.

Пример gRPC-интерцептора находится в `internal/<name>/infra/handlers/gateway`
каждого нового модуля и подключён к его маршруту. Контракт gateway `v0.0.1`
скопирован в `lib/gateway/interceptor` (изменён только `go_package`);
`mise run //lib:generate` генерирует общий Go-пакет для всех модулей. При обновлении
контракта синхронизируйте `.proto` с gateway. Примеры запросов и решений приведены
в README создаваемого модуля.

Общий exchange `domain-event` описан в `lib/event`. Модули описывают свои очереди
и bindings, сохраняя общий exchange.

## Проверки

```sh
mise run all
mise run //modules/billing:integration-tests
mise run check-generator
mise run check-local-env
mise run check-local-env -- --compose
```

`all` выполняет генерацию, tidy, Linux-сборку, unit и интеграционные тесты, lint. Интеграционные
тесты находятся в `internal/integration-tests` и исключены из обычной задачи `test`.
Задача mise собирает Linux-бинарник и Docker-образ модуля. `TestMain` поднимает
MySQL, RabbitMQ, сервис и consumer в общей изолированной Docker-сети.
Оба приложения запускаются из собранного образа; API доступны через случайные
порты хоста.

Проверка генераторов работает во временной копии: создаёт `sample_echo` и `sample_other`,
проверяет совместный импорт RPC/event-контрактов двух модулей, генерацию вне `api`,
междиректорный Protobuf import, миграции,
объединение Compose и полный `all`, а также отказ при
неверном имени и очистку после ошибки генерации.

## Docker

Dockerfile только копирует готовый бинарник. Сборка выполняется локально:

```sh
mise run //modules/billing:build
docker build -t distributed-programming-billing:local modules/billing
```

`build` создаёт Linux-бинарник в `dist/billing`, с отключённым CGO.
`GOARCH` позволяет выбрать архитектуру вручную; `local-up` выбирает архитектуру
Docker-сервера. Образ запускает `service` по умолчанию; для consumer передаётся
команда `message-handler`.

### Межсервисные E2E-тесты

```sh
mise run e2e        # сборка образов и тесты
mise run e2e-build  # только сборка образов
mise run e2e-test   # повторный запуск без сборки
```

Команда собирает образы всех сервисов, включая отдельный Registration,
и запускает набор `e2e` с Testcontainers Compose. Состав окружения описан
в `e2e/compose.yaml`; тестовые сценарии используют только публичный HTTP через
реальный Gateway. Один MySQL 8.4 содержит независимые схемы и пользователей
модулей; используются RabbitMQ и Temporal. Каждый запуск получает отдельный
Compose-проект с динамическими портами. Тестовые пакеты запускаются
последовательно. SQL-инварианты, XA journal и внутренние gRPC проверяются
в модульных integration-тестах, а не в системных Black Box сценариях.

Registration координирует XA/2PC через внутренние API Auth и Identity;
публичный URL `/api/v1/auth/register` не изменён. При обновлении
`mise run local-up` выполняет остановку старого координатора и перенос журнала.
Подробности и ограничения развёртывания — в
[`modules/registration/README.md`](modules/registration/README.md).

Перед очисткой
выводятся последние строки логов контейнеров, которые
завершились с ошибкой или стали unhealthy. Из логов маскируются значения
секретных переменных окружения и пароли в URL; произвольные секреты из других
источников автоматически определить нельзя. Контейнеры и сеть удаляются после
теста, включая ошибки подготовки;
существующая локальная база и её volumes не используются. Нужен доступ к Docker
и возможность загрузить базовые образы.
