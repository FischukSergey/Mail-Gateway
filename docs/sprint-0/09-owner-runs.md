# Прогоны владельца • A07 и A08
Агент эти команды не запускает. Реальные ящики открывает только владелец. В чат и отчёт попадают только обезличенные счётчики: endpoint, CAPABILITY, число папок, число записей, `flag_mismatches`, коды ошибок и длительность. Логин, пароль, темы, адреса, текст писем и имена вложений не присылать.

## Подготовка
1. Работать из корня проекта.
2. Для каждого профиля взять отдельный тестовый ящик. Другие почтовые клиенты на время прогона закрыть.
3. В INBOX заранее положить хотя бы одно непрочитанное письмо.
4. Задать секреты только в текущей оболочке, не записывая их в файлы проекта:

```sh
export MAIL_LOGIN='...'
export MAIL_APP_PASSWORD='...'
```

5. Состояние delta хранить вне проекта, отдельный файл на аккаунт:

```sh
export MAIL_STATE_YANDEX="$HOME/.mail-gateway/yandex.state"
export MAIL_STATE_MAILRU="$HOME/.mail-gateway/mailru.state"
mkdir -p "$HOME/.mail-gateway"
chmod 700 "$HOME/.mail-gateway"
```

Яндекс по умолчанию идёт на `imap.yandex.ru`. Запасной хост: `export MAIL_IMAP_HOST=imap.ya.ru`. Mail.ru всегда `imap.mail.ru`. Если `flag_mismatches` не 0, прогон остановить.

## Яндекс • A07
```sh
export MAIL_PROFILE=yandex
unset MAIL_IMAP_HOST
task probe
task sample
```

Ожидание: код 0. Probe печатает одну JSON-строку без имён папок. Sample печатает не больше 20 обезличенных JSONL-записей. В выборке должно быть непрочитанное письмо. В stderr у sample смотреть `records` и `flag_mismatches=0`.

## Яндекс • A08
Нужен новый путь состояния. Старый файл не переиспользовать.

```sh
export MAIL_PROFILE=yandex
export MAIL_STATE="$MAIL_STATE_YANDEX"
rm -f "$MAIL_STATE"
task delta
task delta
```

Ожидание: первый запуск создаёт файл `0600` и фиксирует текущий срез. Второй запуск даёт `records=0`.

Затем владелец вручную доставляет одно тестовое письмо в INBOX и повторяет:

```sh
task delta
task delta
```

Ожидание: сначала `records=1`, затем `records=0`. FLAGS не меняются: `flag_mismatches=0`.

## Mail.ru • A07
```sh
export MAIL_PROFILE=mailru
unset MAIL_IMAP_HOST
task probe
task sample
```

Ожидание то же, что у Яндекса: код 0, обезличенный вывод, непрочитанное письмо в выборке, `flag_mismatches=0`.

## Mail.ru • A08
```sh
export MAIL_PROFILE=mailru
export MAIL_STATE="$MAIL_STATE_MAILRU"
rm -f "$MAIL_STATE"
task delta
task delta
```

После ручной доставки одного тестового письма:

```sh
task delta
task delta
```

Ожидание: повтор первого delta даёт 0, после доставки 1 и 0, `flag_mismatches=0`.

## Повтор после Sprint 0.1
Выборка UID больше не делает `UID SEARCH ALL` и не материализует весь хвост `n:*`. Команды остались чтением: EXAMINE, UID SEARCH по окну, BODY.PEEK. Если владелец повторяет A07–A08, использовать те же обезличенные счётчики. Агент реальные ящики не открывает.

## Что вернуть
Для каждого профиля отдельно: endpoint, список CAPABILITY, число папок, число записей sample, были ли непрочитанные, `flag_mismatches`, серия delta `N / 0 / 1 / 0`, коды завершения и `duration_ms`. При ошибке — только безопасный код из stderr.
