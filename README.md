# Chat.Go

Событийно-управляемый микросервис чата технической поддержки на Go.
Реализует **DDD**, **Event Sourcing** и **CQRS/CEQRS** с библиотекой [DigiTFactory.Go.Libraries](https://github.com/Ekstrem/DigiTFactory.Go.Libraries).

[![CI](https://github.com/Ekstrem/Chat.Go/actions/workflows/ci.yml/badge.svg)](https://github.com/Ekstrem/Chat.Go/actions/workflows/ci.yml)

---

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
├── internal/
│   ├── api/                     # HTTP-обработчики, роутер
│   │   └── dto/                 # Request/Response DTO
│   ├── application/             # CQRS-обработчики
│   │   ├── commands/            #   команды (write)
│   │   └── queries/             #   запросы (read)
│   ├── config/                  # Конфигурация из env
│   ├── domain/                  # Агрегат, VO, спецификации
│   │   └── specifications/
│   ├── domainservices/          # AggregateProvider, BusAdapter, Notifier
│   └── storage/                 # Event Store, Read Model
│       └── readmodel/           #   проекции, ребилд, схема
├── test/                        # Доменные тесты
├── docker/                      # Docker Compose для каждого профиля
├── k8s/                         # Kubernetes-манифесты
│   ├── base/                    #   namespace, secrets, SA
│   ├── infrastructure/          #   postgres, kafka
│   └── overlays/                #   single / cqrs / ceqrs
├── Docs/Discovery/              # Bounded Context & Aggregate Canvas
├── Dockerfile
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
2. **Docker** — сборка и push в GHCR для каждого профиля (matrix: single, cqrs, ceqrs)

Образы: `ghcr.io/ekstrem/chat-go:{single|cqrs|ceqrs}`

---

## Документация домена

Подробная документация по проектированию в [`Docs/Discovery/`](Docs/Discovery/):

1. [Bounded Context Canvas](Docs/Discovery/1-bounded-context-canvas.md)
2. [Aggregate Design Canvas](Docs/Discovery/2-aggregate-design-canvas.md)
3. [Command API](Docs/Discovery/3-command-api.md)
4. [Query API](Docs/Discovery/4-query-api.md)
5. [Materialized Views](Docs/Discovery/5-materialized-views.md)
