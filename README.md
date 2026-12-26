# SpecStore

Реестр OpenAPI-контрактов с хранением версий в PostgreSQL и публичной документацией Redoc.

## Запуск

Для контейнерного запуска нужен Docker с Compose v2.

```sh
docker compose up --build --wait
```

Та же команда доступна через `make up`. Приложение применяет миграции при старте. Отдельно их можно запустить через `make migrate` или `docker compose run --build --rm app migrate`.

| Адрес | Назначение |
|---|---|
| <http://localhost:8080/healthz> | Проверка HTTP-сервера |
| <http://localhost:8080/readyz> | Проверка подключения к PostgreSQL |
| <http://localhost:8080/metrics> | Счётчик и длительность HTTP-запросов в формате Prometheus |

Compose публикует порты только на локальном интерфейсе. При конфликте переопределите `APP_PORT` или `POSTGRES_PORT`. Учётные данные из Compose предназначены для локальной разработки.

## Первая схема

После запуска Compose создайте ключ, зарегистрируйте сервис и загрузите пример. Команды ниже рассчитаны на Bash.

```sh
API_KEY="$(docker compose run --rm -T app api-key create local-dev)"

curl --fail-with-body http://localhost:8080/services \
  -H "X-API-Key: $API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"name":"petstore","description":"Petstore API","owner_team":"catalog"}'

curl --fail-with-body http://localhost:8080/services/petstore/versions \
  -H "X-API-Key: $API_KEY" \
  -F 'file=@examples/petstore.yaml' \
  -F 'version=1.0.0' \
  -F 'changelog=Первый контракт'
```

Откройте [документацию Petstore](http://localhost:8080/docs/petstore/1.0.0) или [каталог сервисов](http://localhost:8080/docs). Redoc загружается с CDN. Версия принимает самодостаточную схему OpenAPI 3.0.x в YAML или JSON объёмом до 5 МиБ. Внутренние ссылки `$ref` поддерживаются. Для ссылок на другие файлы сначала соберите единую схему.

| Метод | Путь | Результат |
|---|---|---|
| POST | `/services` | Регистрация сервиса |
| GET | `/services?limit=20&offset=0` | Страница списка сервисов |
| GET | `/services/{name}` | Карточка сервиса с версиями |
| PATCH | `/services/{name}` | Изменение `description` и/или `owner_team` |
| DELETE | `/services/{name}` | Мягкое удаление сервиса |
| POST | `/services/{name}/versions` | Загрузка новой неизменяемой версии |
| GET | `/services/{name}/versions` | Версии от старшей к младшей по SemVer |
| GET | `/services/{name}/versions/{version}` | Исходный YAML или JSON |
| GET | `/services/{name}/versions/{version}/spec.json` | Нормализованный JSON |

Все операции чтения публичны. Для POST, PATCH и DELETE передавайте `X-API-Key`. Команда `api-key create` выводит секрет один раз, в БД сохраняется его SHA‑256. Аудит версии содержит ID ключа в `created_by` и время загрузки в `created_at`. Удалённый сервис скрывается из API и каталога, его имя остаётся зарезервированным.

## Локальная разработка

Установите Go 1.26.3 или новее. Скопируйте `.env.example` в `.env` и запустите следующие команды.

```sh
docker compose up --wait postgres
go run ./cmd/server
```

Сервер читает `HTTP_ADDR`, `DATABASE_URL` и `LOG_LEVEL` из окружения и `.env`. Значения из окружения имеют приоритет. По умолчанию сервер слушает `:8080` и пишет JSON-логи уровня `info`.

```sh
go vet ./...
go test ./...
go build -o bin/specstore ./cmd/server
```

Интеграционный тест использует PostgreSQL. Для запущенной локальной БД из Compose выполните:

```sh
SPECSTORE_TEST_DATABASE_URL='postgres://specstore:specstore@127.0.0.1:5432/specstore?sslmode=disable' \
  go test -count=1 -run '^TestRegistryPostgres$' ./internal/handler
```

## Ветки и CI

Базовый каркас находится в `main`. Для новой задачи создайте ветку от `develop` и откройте pull request в `develop`.

```sh
git switch develop
git switch -c feature/registry
```

GitHub Actions проверяет форматирование, выполняет `go vet` и тесты с детектором гонок, собирает сервер и проверяет запуск с PostgreSQL, миграции и HTTP-эндпоинты. CI запускается при push в `main`, `develop` и `feature/*` и при pull request в `main` или `develop`.

Для ручного запуска выберите **Actions → CI → Run workflow**.
