# SpecStore

Реестр OpenAPI-контрактов. К базовому серверу с PostgreSQL будут добавлены хранение версий схем, документация, сравнение версий и генерация Go-клиентов.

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

## Ветки и CI

Базовый каркас находится в `main`. Для новой задачи создайте ветку от `develop` и откройте pull request в `develop`.

```sh
git switch develop
git switch -c feature/registry
```

GitHub Actions проверяет форматирование, выполняет `go vet` и тесты с детектором гонок, собирает сервер и проверяет запуск с PostgreSQL, миграции и HTTP-эндпоинты. CI запускается при push в `main`, `develop` и `feature/*` и при pull request в `main` или `develop`.

Для ручного запуска выберите **Actions → CI → Run workflow**.
