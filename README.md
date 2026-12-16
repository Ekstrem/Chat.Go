# Chat.Go

В репозитории два самостоятельных событийно-управляемых хоста на Go с библиотекой
[DigiTFactory.Go.Libraries](https://github.com/Ekstrem/DigiTFactory.Go.Libraries):

- `cmd/chat` — legacy support-chat (профили Single/CQRS/CEQRS);
- `cmd/messages` — новый BC-Messages (профиль `budgetCQRS`, порт 8090), не заменяющий
  и не изменяющий legacy-хост.

[![CI](https://github.com/Ekstrem/Chat.Go/actions/workflows/ci.yml/badge.svg)](https://github.com/Ekstrem/Chat.Go/actions/workflows/ci.yml)

---

## Messages.Go — BC-Messages в профиле budgetCQRS

`cmd/messages` — отдельный процесс текущего ограниченного контекста Messages. Он
использует один процесс на все роли, PostgreSQL Event Store в схеме `Commands`,
проекции в схеме `ReadModel` и in-process durable-event-bus; внешний брокер не нужен.
Legacy-хост `cmd/chat` при этом не меняется и остаётся отдельным сервисом.

Маршруты:

| Метод | Маршрут | Назначение |
|-------|---------|------------|
| `POST` | `/messages/send` | Отправить сообщение |
| `POST` | `/messages/{id}/attachments` | Добавить вложение |
| `POST` | `/messages/{id}/read` | Отметить прочтение |
| `GET` | `/messages/inbox` | Входящие с курсором |
| `GET` | `/messages/read-cursor` | Текущий курсор без изменения |
| `GET` | `/messages/recent` | Последние сообщения |
| `GET` | `/messages/search` | Поиск |
| `GET` | `/messages/last-timestamp` | Максимальная метка времени |
| `GET` | `/hc` | Health check |

В этот срез не входят authorization/AccessControl, SSE и notification-журнал,
metrics, раскрытие `ALL` и внешний integration/outbox transport.

### Конфигурация budgetCQRS

| Переменная | По умолчанию | Назначение |
|------------|--------------|------------|
| `DEPLOYMENT_PROFILE` | `budgetCQRS` | Поддерживается только `budgetCQRS` (без учёта регистра) |
| `SERVER_PORT` | `8090` | HTTP-порт |
| `COMMAND_STORE_CONNECTION` | — | Обязательный PostgreSQL DSN Event Store |
| `READ_STORE_CONNECTION` | = Command Store | PostgreSQL DSN проекций; может быть отдельным |
| `COMMAND_STORE_SCHEMA` | `Commands` | Схема Event Store |
| `READ_STORE_SCHEMA` | `ReadModel` | Схема проекций |
| `REBUILD_BATCH_SIZE` | `0` | Размер batch rebuild; `0` — значение библиотеки по умолчанию |

Локальный запуск:

```powershell
$env:DEPLOYMENT_PROFILE = "budgetCQRS"
$env:SERVER_PORT = "8090"
$env:COMMAND_STORE_CONNECTION = "postgres://postgres:postgres@127.0.0.1:5432/chat_messages?sslmode=disable"
go run ./cmd/messages
```

```bash
curl -s http://127.0.0.1:8090/hc
```

Docker Compose (только PostgreSQL + новый Messages, legacy Chat не запускается):

```bash
docker compose -f docker/docker-compose.budget-cqrs.yml up --build
```

Kubernetes (отдельный PostgreSQL и deployment `messages`):

```bash
kubectl apply -k k8s/overlays/messages-budget-cqrs
```

Образ: `ghcr.io/ekstrem/chat-go:messages-budget-cqrs`. Локальный compose слушает
`127.0.0.1:8090` и не содержит production-аутентификации; это dev-конфигурация.

---

Разделы ниже описывают legacy-хост `cmd/chat` и его профили, если не указано иное.

## Архитектура

```
┌─────────────────────────────────┐
│  API  (chi router, handlers)    │  ← HTTP-интерфейс
├─────────────────────────────────┤
│  Application  (commands/queries)│  ← CQRS-обработчики
├─────────────────────────────────┤
│  Domain Services  (notifier,    │  ← Координация агрегата
│    bus adapter, aggregate prov.)│     и Event Store/Bus
├─────────────────────────────────┤
│  Domain  (aggregate, VO,        │  ← Чистая бизнес-логика,
│    specifications, anemic model)│     без зависимостей
├─────────────────────────────────┤
│  Storage  (event store,         │  ← Адаптеры к БД
│    projections, read model)     │
└─────────────────────────────────┘
```

---

## Домен

**Bounded Context:** Chat (Core Domain)
**Агрегат:** Chat — управление жизненным циклом сессии чата

### Операции агрегата

| Команда | Описание |
|---------|----------|
| `SubscriberRequestQuestion` | Клиент инициирует чат |
| `BotRepliedToUser` | Бот отвечает клиенту |
| `OperatorDequeueRequest` | Оператор принимает запрос из очереди |
| `OperatorRepliedToMessage` | Оператор отвечает на сообщение |
| `OperatorClarifiedQuestion` | Оператор уточняет вопрос |
| `SubscriberGaveFeedback` | Клиент оставляет оценку |
| `SubscriberDownloadMedia` | Клиент загружает медиафайл |
| `OperatorDownloadMedia` | Оператор загружает медиафайл |
| `SessionEndingByTrigger` | Автоматическое завершение сессии |

### Жизненный цикл сессии

```
[New] ──SubscriberRequestQuestion──▸ [Active]
                                        │
                        OperatorDequeue  │
                                        ▾
                                   [InProgress]
                                        │
                    SessionEndingByTrigger│
                                        ▾
                                    [Closed]
```

### Инварианты (Specifications)

- **IsNewSubscriberRequest** — создание чата только для нового агрегата (version = 0)
- **IsNotAlreadyDequeued** — оператор не может быть назначен повторно
- **IsSessionActive** — операции только над активной сессией (version > 0)

---

## API

### Команды (Write Side)

| Метод | Эндпоинт | Операция |
|-------|----------|----------|
| `POST` | `/api/chat` | Создать чат (SubscriberRequestQuestion) |
| `POST` | `/api/chat/{id}/dequeue` | Оператор принял запрос |
| `POST` | `/api/chat/{id}/reply` | Оператор ответил |
| `POST` | `/api/chat/{id}/end` | Завершить сессию |

### Запросы (Read Side)

| Метод | Эндпоинт | Описание |
|-------|----------|----------|
| `GET` | `/api/chat/{id}` | История событий чата |

### Администрирование

| Метод | Эндпоинт | Описание |
|-------|----------|----------|
| `POST` | `/api/admin/rebuild-projections` | Пересобрать Read Model из Event Store |

### Формат ответа команд

```json
{
  "aggregateId": "550e8400-e29b-41d4-a716-446655440000",
  "version": 1,
  "result": "Success",
  "reasons": [],
  "isSuccess": true
}
```

---

## Профили развёртывания

Один бинарник — три конфигурации масштабирования:

| Профиль | Процессы | Event Bus | Пропускная способность |
|---------|----------|-----------|----------------------|
| **Single** | 1 (All) | InMemory | Dev / демо |
| **CQRS** | 2 (Command + Query) | PostgreSQL Outbox | Средняя нагрузка |
| **CEQRS** | 3 (Command + Event + Query) | Kafka | Высокая нагрузка |

Роль процесса задаётся переменной `DEPLOYMENT_ROLE`: `All`, `Command`, `Event`, `Query`.

---

## Конфигурация

Все параметры задаются через переменные окружения:

| Переменная | По умолчанию | Описание |
|-----------|-------------|----------|
| `DEPLOYMENT_ROLE` | `All` | Роль процесса |
| `SERVER_PORT` | `8080` | HTTP-порт |
| `COMMAND_STORE_CONNECTION` | `postgres://...` | Event Store DSN |
| `COMMAND_STORE_SCHEMA` | `commands` | Схема Event Store |
| `EVENT_BUS_STRATEGY` | `InMemory` | `InMemory` / `Postgres` / `Kafka` |
| `EVENT_BUS_KAFKA_BOOTSTRAP` | `localhost:9092` | Kafka-брокеры |
| `EVENT_BUS_KAFKA_TOPIC_PREFIX` | `chat-events` | Префикс топиков Kafka |
| `EVENT_BUS_KAFKA_GROUP_ID` | `chat-group` | Consumer group Kafka |
| `READ_STORE_CONNECTION` | _(= Command Store)_ | Read Store DSN |
| `READ_STORE_SCHEMA` | `read_model` | Схема проекций |

---

## Быстрый старт

### Локально

```bash
go build -o chat-api ./cmd/chat
export COMMAND_STORE_CONNECTION="postgres://postgres:postgres@localhost:5432/chat_events?sslmode=disable"
./chat-api
```

### Docker Compose

```bash
# Single — один процесс, всё в одном
docker compose -f docker/docker-compose.single.yml up

# CQRS — Command + Query, PostgreSQL Outbox
docker compose -f docker/docker-compose.cqrs.yml up

# CEQRS — Command + Event + Query, Kafka
docker compose -f docker/docker-compose.ceqrs.yml up
```

### Kubernetes (Kustomize)

Деплой одной командой — выберите нужный профиль:

```bash
# Single
kubectl apply -k k8s/overlays/single

# CQRS
kubectl apply -k k8s/overlays/cqrs

# CEQRS
kubectl apply -k k8s/overlays/ceqrs

# Messages, профиль budgetCQRS
kubectl apply -k k8s/overlays/messages-budget-cqrs
```

Каждый overlay включает инфраструктуру (PostgreSQL, Kafka/Zookeeper при необходимости), ConfigMap с настройками профиля и Deployment/Service для каждой роли.

Удаление:

```bash
kubectl delete -k k8s/overlays/<профиль>
```

---

## Структура проекта

```
Chat.Go/
├── cmd/chat/                    # Точка входа
│   └── main.go
├── cmd/messages/                # Отдельный BC-Messages host (budgetCQRS)
│   └── main.go
├── internal/
│   ├── api/                     # HTTP-обработчики, роутер
│   │   └── dto/                 # Request/Response DTO
│   ├── application/             # CQRS-обработчики
│   │   ├── commands/            #   команды (write)
│   │   └── queries/             #   запросы (read)
│   ├── config/                  # Конфигурация из env
│   ├── messages/                # BC-Messages: domain/commands/queries/httpapi/persistence/runtime
│   ├── domain/                  # Агрегат, VO, спецификации
│   │   └── specifications/
│   ├── domainservices/          # AggregateProvider, BusAdapter, Notifier
│   └── storage/                 # Event Store, Read Model
│       └── readmodel/           #   проекции, ребилд, схема
├── test/                        # Доменные тесты
├── docker/                      # Docker Compose для каждого профиля
│   └── docker-compose.budget-cqrs.yml
├── k8s/                         # Kubernetes-манифесты
│   ├── base/                    #   namespace, secrets, SA
│   ├── infrastructure/          #   postgres, kafka
│   └── overlays/                #   single / cqrs / ceqrs / messages-budget-cqrs
├── Docs/Discovery/              # Bounded Context & Aggregate Canvas
├── Dockerfile
├── Dockerfile.messages
└── go.mod
```

---

## Стек технологий

- **Go 1.23** — язык
- **[DigiTFactory.Go.Libraries](https://github.com/Ekstrem/DigiTFactory.Go.Libraries)** — DDD/Event Sourcing фреймворк
- **[chi](https://github.com/go-chi/chi)** — HTTP-роутер
- **[pgx](https://github.com/jackc/pgx)** — PostgreSQL-драйвер
- **PostgreSQL 16** — Event Store и Read Store
- **Apache Kafka** — Event Bus (профиль CEQRS)
- **Docker** & **Kubernetes** — контейнеризация и оркестрация

---

## CI/CD

GitHub Actions (`ci.yml`):

1. **Build & Test** — `go build ./...` && `go test ./... -v`
2. **Docker** — сборка и push в GHCR для каждого профиля (matrix: single, cqrs, ceqrs, messages-budget-cqrs)

Образы: `ghcr.io/ekstrem/chat-go:{single|cqrs|ceqrs|messages-budget-cqrs}`

---

## Документация домена

Подробная документация по проектированию в [`Docs/Discovery/`](Docs/Discovery/):

1. [Bounded Context Canvas](Docs/Discovery/1-bounded-context-canvas.md)
2. [Aggregate Design Canvas](Docs/Discovery/2-aggregate-design-canvas.md)
3. [Command API](Docs/Discovery/3-command-api.md)
4. [Query API](Docs/Discovery/4-query-api.md)
5. [Materialized Views](Docs/Discovery/5-materialized-views.md)
