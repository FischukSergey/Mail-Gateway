# Отчёт Sprint 0.1
Дата: 21.12.2026. Базовая ревизия: `69cb0fe86e5064f577f722f8944f28d87788aae8`. ОС: darwin 27.2.0 arm64. Фактический Go: 1.26.10 (`~/.local/go`). Системный Go в `/usr/local/go`: 1.26.0. Task: v3.42.1. Docker client: 28.3.2, server: 29.7.2. golangci-lint: v2.12.2, сборка go1.26.2. govulncheck: v1.11.0. Модуль: `go 1.26.0`. Коммитов нет.

Суждения ревьюера по MG-001…005 подтверждены кодом и воспроизводящими тестами. MG-006 и MG-007 закрыты отдельными проверками. Агент реальные ящики не открывал.

## Проверки
- `task doctor`: код 0. Go 1.26.10, `go 1.26.0` в модуле, линтер собран на go1.26.2.
- `task --list`: есть doctor/lint/lint:check/verify/vuln/probe/sample/delta.
- `task verify`: код 0. fmt:check, lint:check, vet, `go test -race -count=1`, build. Контрольная сумма исходников до и после совпала. `task lint` в этом закрывающем прогоне не запускался: режим отчёта использует проверочные цели.
- `task vuln`: код 0. База доступна. `No vulnerabilities found`. Вызываемых уязвимостей 0. Модульные зависимости не обновлялись.
- A00: doctor и `--list` повторены. В изолированной копии `/tmp/mail-gateway-a00.*` нарушение `if inside == true` дало lint:check код 201, checksum файла не изменился. `task lint` код 0 исправил на `if inside`. Недоступный Docker дал код 201. После исправления `task verify` в копии код 0. Рабочее дерево не менялось.
- A02–A06: повторный race-прогон пакетов app, imap, mime, checkpoint — код 0. Тесты ходят на локальный TLS IMAP `127.0.0.1` либо на fake Source.
- A07–A08: владелец сообщил, что повторный прогон после смены окон UID SEARCH ошибок не выявил. Подробные обезличенные счётчики в этом сообщении не приложены. Агент реальные ящики не открывал.

## Таблица
| ID | Файл и строка | Тест и условия | До | После | PASS / FAIL / BLOCKED |
|---|---|---|---|---|---|
| MG-001 | `internal/app/app.go`, `internal/services/sync/sync.go` | checkpoint last_uid=100, 50 новых UID, обрыв на 20-м | 39 строк, stderr `records=20` | 20 уникальных строк, `records=20`; далее 20/10/0; второй сбой без третьей попытки | PASS |
| MG-002 | `internal/store/checkpoint/lock.go` | два процесса, один путь, авария держателя, разные пути | блокировки не было | второй ждёт в пределах контекста; после kill lock свободен; разные пути независимы | PASS |
| MG-003 | `internal/providers/imap/client.go` | 0/3/25/100000, разреженные UID, удаления | SEARCH ALL и весь хвост `n:*` | окна UID от UIDNEXT, fallback без UIDNEXT; курсор по UID | PASS |
| MG-004 | `internal/services/sync/sync.go` | пропуск до/после/оба, пустые наборы, Seen, порядок | nil==nil считалось совпадением | неполные снимки не дают успех; множества без учёта порядка | PASS |
| MG-005 | `internal/services/sync/sync.go`, `internal/app/app.go` | после 20 UID обрыв второго FetchFlags | пустой retry давал `records=0` и код 0 | перепроверка прежних UID, 20 строк без повторной выдачи; повторный разрыв и пропавший UID — ненулевой код | PASS |
| MG-006 | `Taskfile.yml` | `task vuln`, govulncheck v1.11.0, Go 1.26.10 | цели не было; на Go 1.26.0 было 17 вызываемых CVE stdlib | цель отделена от verify; вызываемых находок 0; зависимости не обновлялись | PASS |
| MG-007 | проверки и отчёт | doctor/verify/vuln, A00–A06, сообщение владельца по A07–A08 | vuln код 3; изолированный A00 не повторён | verify код 0; vuln код 0; A00–A06 PASS; владелец: повтор A07–A08 без ошибок | PASS |

## Diff
Изменены: `Taskfile.yml`, `internal/app/app.go`, `internal/app/a05_a06_test.go`, `internal/services/sync/sync.go`, `internal/services/sync/sync_test.go`, `internal/providers/imap/client.go`, `internal/providers/imap/client_test.go`, `docs/sprint-0/09-owner-runs.md`. Добавлены: `internal/store/checkpoint/lock.go`, `internal/store/checkpoint/lock_test.go`, этот отчёт. Файл задания ревьюера не менялся.

## Остаточные риски
- Системный Go в `/usr/local/go` остаётся 1.26.0. Интерактивный zsh и текущая сессия берут 1.26.10 из `~/.local/bin`. Неинтерактивный login-shell без `~/.zshrc` всё ещё может вызвать системный 1.26.0.
- govulncheck на Go 1.26.10 не нашёл вызываемых уязвимостей. Есть 7 находок в импортированных пакетах `golang.org/x/net` и 16 в требуемых модулях, включая stdlib, которые код не вызывает. Часть stdlib закрывается в 1.26.11 и 1.26.12. HTML читается токенайзером `html.NewTokenizer`, без полного разбора дерева. Зависимости по MG-006 не обновлялись.
- flock рассчитан на Unix. Блокировка не переживает сетевую ФС без flock.
- Повтор A07–A08 подтверждён сообщением владельца без приложения обезличенных счётчиков.

## Решение
GO по Sprint 0.1. P1 MG-001, MG-002, MG-005 и MG-007 закрыты. MG-003, MG-004 и MG-006 закрыты. Вызываемые CVE stdlib на фактическом Go 1.26.10 не обнаружены. Переход к реализации Sprint 1 ждёт согласования ADR: носитель хранилища, полный текст или обезличенная запись, интервал опроса.
