# SpecStore

Реестр OpenAPI-контрактов с хранением версий в PostgreSQL, сравнением контрактов, документацией Redoc и генерацией Go-клиентов.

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
| GET | `/services/{name}/diff?from=1.0.0&to=2.0.0` | Изменения между двумя версиями |
| POST | `/services/{name}/versions/{version}/generate` | ZIP с Go-клиентом |

Все операции чтения публичны. Для POST, PATCH и DELETE передавайте `X-API-Key`. Команда `api-key create` выводит секрет один раз, в БД сохраняется его SHA‑256. Аудит версии содержит ID ключа в `created_by` и время загрузки в `created_at`. Удалённый сервис скрывается из API и каталога, его имя остаётся зарезервированным.

Для списка версий и карточки сервиса можно указать `?limit=20&offset=0`. `limit` принимает значения от 1 до 100. Запрос без этих параметров по-прежнему возвращает все версии. PostgreSQL отдаёт версии в порядке SemVer и использует тот же индекс для поиска последней версии каждого сервиса в каталоге.

## Сравнение версий

После загрузки двух версий сравните их в направлении от `from` к `to`.

```sh
curl --fail-with-body 'http://localhost:8080/services/petstore/diff?from=1.0.0&to=2.0.0'
curl --fail-with-body 'http://localhost:8080/services/petstore/diff?from=1.0.0&to=2.0.0&format=markdown'
```

JSON содержит `summary` и список `changes`. Для каждого изменения указаны `kind`, `classification`, `location` и, где применимо, `before` и `after`. `location` использует сегменты JSON Pointer. Для параметров применяются сегменты `parameters/{in}/{name}`, чтобы позиция в массиве не влияла на результат. Если формат не указан, возвращается JSON.

Сравнение учитывает пути, методы, параметры, коды ответа, MIME-типы и поля в запросах, ответах и компонентах. К `breaking` относятся удаление поддерживаемого пути, метода, параметра или поля, изменение типа или формата и появление обязательного поля запроса. Для ответа потеря обязательности поля считается `breaking`, появление нового поля — `non-breaking`. Новое объявление `deprecated` помечается отдельной категорией.

Алгоритм раскрывает внутренние ссылки, объединяет поля и `required` при наследовании объектов через `allOf`, обходит вложенные объекты, массивы и схемы значений словарей. Изменения сериализации параметров учитывают значения `style` и `explode` по умолчанию. Запрет `null` в запросе и появление `null` в ответе считаются `breaking`. Изменения альтернатив `oneOf` и `anyOf`, ограничений наподобие `enum` и `minimum` и схем авторизации находятся за рамками базового сравнения. Если вычисления или размер отчёта превышают лимиты сравнения, API возвращает `422 diff_too_complex`.

## Генерация Go-клиента

После загрузки схемы скачайте клиент по ключу API и соберите модуль. Ниже используется сервис `petstore` из примера.

```sh
curl --fail-with-body http://localhost:8080/services/petstore/versions/1.0.0/generate \
  -H "X-API-Key: $API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"language":"go"}' \
  -o petstore-go-client.zip
unzip petstore-go-client.zip -d petstore-client
cd petstore-client
go build ./...
```

Архив содержит `go.mod` и `client.go`. Клиент использует стандартную библиотеку Go 1.22 и новее. `NewClient(baseURL, httpClient)` принимает абсолютный URL и необязательный `*http.Client`. Пустой URL использует первый элемент `servers` с подстановкой значений переменных по умолчанию. Если спецификация задаёт относительный URL или опускает `servers`, передайте абсолютный адрес API.

Генератор создаёт методы для `GET`, `POST`, `PUT` и `DELETE`. Имя метода берётся из `operationId` или строится из HTTP-метода и пути. Клиент поддерживает параметры пути, строки запроса, заголовков и cookie, JSON-тела и типизированные JSON-ответы с общей схемой успешного результата. Нетипизированный результат доступен через `Response.RawBody`, а для HTTP-ошибок возвращается `*APIError` со статусом, заголовками и телом.

Модели поддерживают примитивы, массивы, простые объекты и ссылки на компоненты. Составные схемы `oneOf`, `anyOf` и `allOf` отображаются в `any`. Для типов содержимого вне JSON тело можно передать как `io.Reader`. Автоматическое формирование multipart, авторизация в сгенерированном клиенте и методы PATCH относятся ко второй итерации.

В типизированных моделях запросов исключаются поля `readOnly`, а в моделях ответов — `writeOnly`. Если модель зависит от направления, для запроса генерируется тип с суффиксом `Input`. Указатели сохраняют `null` отдельно от нулевых значений, в том числе в элементах массивов и значениях словарей.

По умолчанию клиент буферизует до 16 МиБ успешного ответа. Опция `WithMaxResponseBytes(n)` меняет лимит, при его превышении возвращается `*ResponseTooLargeError`. Опция `WithStreamingResponses()` передаёт тело успешного ответа в `Response.Body` как поток. В этом режиме чтение и закрытие потока выполняет вызывающий код, а лимит буфера относится только к обычному режиму.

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
