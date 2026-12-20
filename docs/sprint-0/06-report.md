# Отчёт и решение о переходе
## Заполняет Cursor по фактическим результатам
Дата: 20.12.2026. ОС: darwin 27.2.0 arm64. Фактический Go: 1.26.0. Task: v3.42.1. Docker client: 28.3.2, server: 29.7.2. gofumpt: v0.11.0. Образ линтера: golangci/golangci-lint:v2.12.2, сборка `go1.26.2`. Модуль: `mail-gateway`. IMAP-клиент: `github.com/emersion/go-imap/v2` `v2.0.0-beta.10`. MIME: `github.com/emersion/go-message` `v0.18.2`, `golang.org/x/net` `v0.48.0`. Ревизия: коммитов нет, рабочее дерево без записи в Git.

Согласованные решения владельца от 19.12.2026:
- IMAP: go-imap/v2 beta.10, EXAMINE через `SelectOptions.ReadOnly`, BODY.PEEK, свой dialer 10 с, DebugWriter выключен.
- MIME: go-message + `golang.org/x/net/html`, лимиты 5 МиБ / 50 частей / 8 уровней.
- UID: `ListRecentUIDs` для sample и первого delta, `ListUIDs(after, limit)` для следующих delta.
- Ключ аккаунта: SHA-256 от profile и нормализованного логина, hex; логин в состояние и stdout не писать.
- probe: одна JSON-строка без имён папок.
- CLI всегда обезличенный; полный JSON только в тестах на фикстурах.
- Коды: 0 успех, 2 настройки, 3 tls/auth/timeout/сеть, 4 cancelled/malformed/too_large/epoch_changed/state_io/частичная обработка.
- received_at: INTERNALDATE, иначе Date; text_chars в рунах; attachments без multipart и выбранного текста; status ok/malformed/too_large.
- sample продолжает после битого UID и завершается кодом 4; delta останавливается и не двигает курсор.
- Яндекс по умолчанию imap.yandex.ru, MAIL_IMAP_HOST=imap.ya.ru для запасного хоста.
- Смена UIDVALIDITY: стоп, старый файл сохранить, новый путь --state.
- --state только абсолютный путь вне проекта после EvalSymlinks, файл 0600.
- FLAGS читать до и после через PEEK, в stderr только число расхождений.
- A02: локальный in-process IMAP на imapserver той же библиотеки.
- golangci.yml не добавлять, пока нет ложных срабатываний.

### S0-01
Результат: выбор зафиксирован. go-imap/v2 v2.0.0-beta.10, MIT, поддерживает EXAMINE, PEEK, DialTLS и TLSConfig. Риск: beta API, нет context у команд, dial timeout по умолчанию 30 с. Компенсация в адаптере. Запасной вариант: go-imap v1.2.1. Файлы: docs/sprint-0/06-report.md.

### S0-01T
Результат: выполнен. `go.mod` содержит `go 1.26.0`, корневой `Taskfile.yml` активирован. `task doctor` код 0. A00 PASS.

### S0-02
Результат: выполнен каркас CLI. Добавлены `cmd/mail-poc`, `internal/app`, `internal/config`, `internal/domain`, заготовка `internal/providers/imap`, `.gitignore`. CLI принимает `--mode`, `--profile`, `--state`. Профили yandex/mailru, порт 993, бюджет запуска 120 с. Ошибки классифицируются и наружу отдают только безопасный код. Секреты читаются из `MAIL_LOGIN` и `MAIL_APP_PASSWORD` и в вывод не попадают. `--state` для delta проверяется как абсолютный путь вне проекта. Probe в тестах идёт через fake Source. Живой IMAP, sample и delta ещё не реализованы: боевой адаптер возвращает `network` до S0-03. Файлы: `.gitignore`, `cmd/mail-poc/*`, `internal/app/*`, `internal/config/*`, `internal/domain/*`, `internal/providers/imap/client.go`.

### S0-04
Результат: выполнен. Добавлены `internal/domain/message.go`, `internal/parser/mime`, синтетические фикстуры UTF-8, Windows-1251, RFC 2047, base64, quoted-printable, multipart/alternative, вложение и HTML. Парсер ограничивает поток 5 МиБ, 50 частей и 8 уровней, предпочитает text/plain, из HTML берёт видимый текст без script/style и без сетевых запросов. Полная модель проверяется в тестах, JSONL-запись обезличена. Sample/delta в CLI ещё не подключены: это этап IMAP. Файлы: `go.mod`, `go.sum`, `internal/domain/message.go`, `internal/parser/mime/*`.

### S0-03
Результат: выполнен. IMAP-адаптер открывает TLS 993 с проверкой имени и цепочки, своим dialer 10 с и выключенным DebugWriter. После входа читает CAPABILITY, LIST и EXAMINE INBOX. Выборка идёт через UID SEARCH и UID FETCH с BODY.PEEK; RFC822.SIZE больше 5 МиБ даёт `too_large` без тела. Sample читает последние 20 UID, пишет обезличенный JSONL и сравнивает FLAGS до и после. Одна повторная попытка probe/sample допускается только при пустом stdout и ошибке сети или таймаута. Delta ещё не реализован. Файлы: `go.mod`, `go.sum`, `internal/providers/imap/*`, `internal/services/sync/*`, `internal/app/*`, `internal/domain/raw.go`, `cmd/mail-poc/main_test.go`.

### S0-05
Результат: выполнен. Первый delta без файла состояния читает последние 20 UID и создаёт курсор. Следующие запуски берут только UID больше `last_uid`, отбрасывая повтор `n:*`. Файл хранит версию схемы, ключ аккаунта, папку, UIDVALIDITY и last_uid, без логина. Запись атомарная: временный файл в том же каталоге, права 0600, затем rename. Курсор двигается только после успешной выдачи JSONL. Ошибка на UID останавливает delta и не перескакивает сбой. Смена UIDVALIDITY останавливает запуск и сохраняет старый файл. Чужая учётка в состоянии даёт `settings`. Повтор delta при сети или таймауте один раз продолжается от последнего зафиксированного UID. Файлы: `internal/domain/checkpoint.go`, `internal/store/checkpoint/*`, `internal/services/sync/sync.go`, `internal/app/*`, `internal/providers/imap/imaptest/*`.

### S0-06
Результат: выполнен. Автономные A00–A06 прогнаны без подключения к почте. Тесты ходят только на локальный TLS IMAP `127.0.0.1` либо на fake Source. Владелец отдельно закрыл A07 и A08 на Mail.ru и Яндексе. Агент к реальным ящикам не подключался. Файлы: `docs/sprint-0/05-acceptance.md`, `docs/sprint-0/06-report.md`, `docs/sprint-0/09-owner-runs.md`.

### S0-07
Результат: выполнен. Сопоставлены CAPABILITY Яндекса и Mail.ru. Оба объявили IDLE, UIDPLUS, UNSELECT и IMAP4rev1. CONDSTORE, QRESYNC, NOTIFY и IMAP4rev2 нет. LIST-STATUS есть только у Mail.ru, ENABLE — только у Яндекса. Рекомендация: переходить к постоянному хранилищу с прежним ключом UID, новые письма искать polling через текущий delta, IDLE отложить до появления демона. Документ: `docs/sprint-0/10-adr-next-sprint.md`.

### A00
Команда: `task doctor`, `task --list`, изолированная копия `/tmp/mail-gateway-a00.*`. Ожидание: Go 1.26.0, линтер собран на Go ≥ 1.26, цели 07 на месте, lint:check ловит нарушение без записи, lint исправляет, без Docker ненулевой выход. Факт: `task doctor` код 0, Go 1.26.0, golangci-lint v2.12.2 built with go1.26.2. `task --list` показывает doctor/lint/lint:check/verify/probe/sample/delta. В копии `if ok == true` дал lint:check код 201, checksum файла не изменился. `task lint` код 0 исправил на `if ok`. Недоступный Docker дал код 201. После исправления `task verify` в копии код 0. Рабочее дерево не менялось. Статус: PASS.

### A01
Команда: `task lint`, затем `task verify`. Ожидание: lint без скрытых ошибок, verify целиком, исходники после verify неизменны. Факт: первый `task lint` код 201 из‑за errcheck на `fmt.Fprint*`; после исправления lint код 0, новых автоправок нет. Первый `task verify` код 201 из‑за EOF proxy.golang.org при `gofumpt`; повтор код 0: fmt:check, lint:check, vet, race test, build. Контрольные суммы исходников до и после verify совпали. Статус: PASS для каркаса S0-02. После S0-04 повторный `task lint` и `task verify` код 0, контрольные суммы исходников совпали. После S0-03 первый `task lint` код 201 из‑за errcheck на `client.Close` в тестах; после исправления lint код 0. `task verify` код 0, контрольные суммы исходников совпали. После S0-05 `task lint` код 0, `task verify` код 0, контрольные суммы исходников совпали. На S0-06 повторный `task lint` код 0 без автоправок, `task verify` код 0: fmt:check, lint:check, vet, race test, build. Контрольные суммы исходников совпали. Свидетельство: вывод `task verify` 20.12.2026.

### A03
Команда: `go test ./internal/parser/mime`. Ожидание: UTF-8, Windows-1251, RFC 2047, base64, quoted-printable, multipart/alternative и вложение дают ожидаемые поля, внешние ссылки не открываются. Факт: фикстуры разобраны, HTML оставил видимый текст `Visible link` без `example.invalid`. Статус: PASS. Свидетельство: `internal/parser/mime/parser_test.go`.

### A04
Команда: `go test ./internal/parser/mime`. Ожидание: битый MIME, лимиты и HTML со скриптом без паники, исполнения и утечки. Факт: multipart без boundary даёт `malformed`, превышение 5 МиБ / 50 частей / 8 уровней даёт `too_large`, script не попал в текст. Статус: PASS. Свидетельство: `TestBrokenAndLimits`, `TestHTMLDoesNotKeepScriptOrRemoteMarkup`.

### A02
Команда: `go test ./internal/app ./internal/providers/imap`. Ожидание: локальный IMAP фиксирует EXAMINE и BODY.PEEK, без команд записи; пустая папка даёт 0 записей, 3 письма дают 3, 25 дают последние 20. Факт: журнал содержит EXAMINE и BODY.PEEK, нет SELECT/STORE/COPY/APPEND/EXPUNGE/BODY без PEEK. Sample выдал 0, 3 и 20 записей, для 25 писем UID 6…25. FLAGS выбранных UID не изменились. Вывод не содержит логин, пароль, тему и тело. Статус: PASS. Свидетельство: `internal/app/a02_test.go`, `internal/providers/imap/client_test.go`.

### A05
Команда: `go test ./internal/app`. Ожидание: пропуски UID, повтор последнего UID, 21 новое письмо за два запуска, смена эпохи и чужой профиль; курсор не перескакивает сбой. Факт: после удаления UID 2 и 4 первый delta выдал 1, 3, 5; повтор дал 0. Затем 21 новое письмо дали 20 и 1. Смена UIDVALIDITY вернула `epoch_changed` и не изменила старый файл. Чужой ключ аккаунта вернул `settings`. Сбой на UID 2 оставил last_uid=1 и выдал только UID 1. Статус: PASS. Свидетельство: `internal/app/a05_a06_test.go`.

### A06
Команда: `go test ./internal/app ./internal/store/checkpoint`. Ожидание: разрыв связи, отмена контекста, ошибка записи состояния; повтор ограничен, соединения закрыты, после аварии повтор имеет тот же ключ. Факт: сетевой сбой на UID 2 после фиксации UID 1 повторился один раз и дочитал UID 2, оба источника закрыты. Отмена вернула `cancelled` и закрыла источник. Ошибка записи после выдачи UID 1 вернула `state_io`; следующий запуск снова выдал UID 1. Статус: PASS. Свидетельство: `internal/app/a05_a06_test.go`, `internal/store/checkpoint/store_test.go`.

### A07
Статус: PASS. Mail.ru: probe и sample код 0, папок 11, записей 2, оба письма INBOX были непрочитанными, `flag_mismatches=0`. Письмо в папке «Рассылки» в выборку не попало: спринт читает только INBOX. Яндекс: probe и sample код 0, папок 6, записей 3, два из трёх писем INBOX были непрочитанными, `flag_mismatches=0`. Инструкции: `docs/sprint-0/09-owner-runs.md`.

### A08
Статус: PASS. Mail.ru: серия delta `2 / 0 / 1 / 0`, все запуски `flag_mismatches=0`. После доставки пришёл UID 5 при курсоре 3: пропуск UID 4 не помешал выбрать новое письмо. Яндекс: серия delta `3 / 0 / 1 / 0`, все запуски `flag_mismatches=0`. После доставки пришёл UID 4. Инструкции: `docs/sprint-0/09-owner-runs.md`.

task lint: код 0, 0 issues, diff после lint без новых изменений. task verify: код 0.

## Яндекс • A07 и A08
Статус A07 и A08 — PASS. Endpoint: `imap.yandex.ru`. Probe: код 0, `duration_ms=424`, папок 6, сообщений в INBOX 3, UIDVALIDITY 1797795506, CAPABILITY `CHILDREN ENABLE ID IDLE IMAP4rev1 LITERAL+ MOVE NAMESPACE UIDPLUS UNSELECT XLIST`. Sample: код 0, `duration_ms=808`, `records=3`, `flag_mismatches=0`, UID 1, 2 и 3, все `status=ok`. Владелец подтвердил: два из трёх писем INBOX до sample были непрочитанными. A08: первый delta с новым состоянием код 0, `duration_ms=872`, `records=3`, UID 1, 2 и 3, `flag_mismatches=0`; повтор код 0, `duration_ms=401`, `records=0`, `flag_mismatches=0`. После ручной доставки: код 0, `duration_ms=560`, `records=1`, UID 4, `status=ok`, `flag_mismatches=0`; повтор код 0, `duration_ms=343`, `records=0`, `flag_mismatches=0`. UIDVALIDITY не менялся.
## Mail.ru • A07 и A08
Статус A07 и A08 — PASS. Endpoint: `imap.mail.ru`. Probe: код 0, `duration_ms=417`, папок 11, сообщений в INBOX 2, UIDVALIDITY 1797791937, CAPABILITY `ID IDLE IMAP4rev1 LIST-STATUS MOVE UIDPLUS UNSELECT XLIST`. Sample: код 0, `duration_ms=641`, `records=2`, `flag_mismatches=0`, UID 2 и 3, оба `status=ok`. Владелец подтвердил: оба письма INBOX до sample были непрочитанными. Ещё одно письмо лежало в «Рассылках» и в выборку не вошло. A08: первый delta с новым состоянием код 0, `duration_ms=657`, `records=2`, UID 2 и 3, `flag_mismatches=0`; повтор код 0, `duration_ms=1279`, `records=0`, `flag_mismatches=0`. После ручной доставки: код 0, `duration_ms=502`, `records=1`, UID 5, `status=ok`, `flag_mismatches=0`; повтор код 0, `duration_ms=308`, `records=0`, `flag_mismatches=0`. UIDVALIDITY не менялся.
## Решение
GO по P0. A00–A08 закрыты для Mail.ru и Яндекса. S0-07 подготовлен: хранилище допустимо, источник новых писем — polling, IDLE отложен. Переход к реализации следующего спринта ждёт согласования ADR владельцем.
## Откат
Остановить CLI, отключить профиль и по решению владельца отозвать отдельный пароль приложения. Изолировать локальное состояние вне проекта. Сохранить исходные файлы и не изменять почту. Для возврата к предыдущей реализации подготовить обратный diff на согласование.
## Основания • 19.12.2026
- github.com/FischukSergey/my-chat • c3b840e • internal/app/mainservice, internal/services/chat и review/my-chat-sprint12-cursor.zip
- https://cursor.com/docs/context/rules
- https://cursor.com/docs/context/skills
- https://www.rfc-editor.org/rfc/rfc9051
- https://www.rfc-editor.org/rfc/rfc2177
- https://pkg.go.dev/github.com/emersion/go-imap/v2/imapclient
- https://help.mail.ru/mail/login/mailer/
- https://yandex.ru/support/yandex-360/customers/mail/ru/mail-clients/others
- https://github.com/emersion/go-imap/releases/tag/v2.0.0-beta.10
- https://github.com/emersion/go-message/releases/tag/v0.18.2
- https://go.dev/doc/go1.26
