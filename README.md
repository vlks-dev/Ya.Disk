# yadisk-worker

Автономный воркер: **Яндекс.Диск** (last-uploaded → скачивание) → **HTTP STT** → **Chat Completions API** → **Telegram**.

Зависимости только по HTTP и переменным окружения; отдельные репозитории бота/STT не нужны.

## Сборка

```bash
go build -o yadisk-worker ./cmd/yadisk-worker
```

## Первичные токены Яндекс OAuth

Используется **официальный хост** [`oauth.yandex.ru`](https://oauth.yandex.ru/) (см. [документацию Яндекс ID](https://yandex.ru/dev/id/doc/ru/)); не путайте с устаревшими примерами на `oauth.yandex.com`.

1. Зарегистрируйте приложение в [Яндекс OAuth](https://oauth.yandex.ru/), получите `client_id` и `client_secret`, задайте права на Диск.

2. Выберите сценарий получения кода:

   - **Код на странице (7 цифр)** — для консольных приложений. В настройках приложения в поле Redirect URI укажите `https://oauth.yandex.ru/verification_code`. Откройте в браузере:

     `https://oauth.yandex.ru/authorize?response_type=code&client_id=<CLIENT_ID>&redirect_uri=https%3A%2F%2Foauth.yandex.ru%2Fverification_code`

     После входа скопируйте **7-значный** код. Его обмен не требует `-redirect-uri` (воркер подставит тот же URI автоматически).

   - **Код в URL редиректа (длинная строка, часто начинается с `y0__`)** — в ссылке `/authorize` должен быть **тот же** `redirect_uri`, что зарегистрирован в приложении. При обмене **обязательно** передайте этот же URI:

     `-redirect-uri=<ВАШ_REDIRECT_URI>` или переменная окружения `YANDEX_REDIRECT_URI`.

     Иначе Яндекс вернёт ошибку вроде `bad_verification_code` / `Invalid code`.

3. Обменяйте код на токены:

   ```bash
   set YANDEX_CLIENT_ID=...
   set YANDEX_CLIENT_SECRET=...
   yadisk-worker oauth-exchange -code=<КОД> -token-file=data/yandex_tokens.json
   ```

   Для длинного кода из URL добавьте, например: `-redirect-uri=https://localhost:8080/callback` (подставьте свой зарегистрированный URI).

   В файл попадут `access_token`, `refresh_token` и время жизни; при обновлении access воркер перезапишет файл.

## Запуск воркера

Скопируйте `.env.example` в `.env`, заполните переменные. Опционально: [godotenv](https://github.com/joho/godotenv) подхватит `.env` автоматически при старте.

```bash
yadisk-worker
```

### Параллельная обработка

Переменная **`PIPELINE_WORKERS`** (1–32, по умолчанию **4**) задаёт размер пула горутин: за один цикл `last-uploaded` все отобранные новые файлы обрабатываются **конкурентно** (скачивание → STT → AI → Telegram). Значение **1** ведёт себя как последовательная обработка. Учитывайте лимиты STT, AI и Telegram при увеличении числа воркеров.

## Звонки по длительности

По умолчанию обрабатываются **только** файлы **длиннее `MIN_CALL_DURATION_SECONDS` секунд** (8). Короткие записи помечаются в SQLite как обработанные и в Telegram не отправляются.

Длительность определяется локально после скачивания (WAV, MP3, M4A/MP4). Для форматов без разбора: при `MIN_CALL_DURATION_SKIP_UNKNOWN=true` файл пропускается; иначе фильтр по длительности не применяется.

## Telegram

Сообщения отправляются с **`parse_mode=HTML`**. Транскрипт **всегда** в блоке `<blockquote>` (цитата в клиентах Telegram). При успехе AI сначала идёт **резюме**, затем цитата с полным распознанным текстом; при ошибке AI — предупреждение и тот же формат цитаты с транскриптом.

## Контракты

- **Диск**: `Authorization: OAuth <access_token>`; `GET .../disk/resources/last-uploaded`; скачивание через `resources/download` → `href`.
- **STT**: `POST` multipart, поле файла `audio`, ответ JSON `{"text":"..."}` (как в типичном Whisper-сервисе).
- **AI**: `POST {AI_BASE_URL}/chat/completions`, заголовок `Authorization: Bearer <AI_API_KEY>`, тело в формате OpenAI Chat Completions.
- **Telegram**: `sendMessage` с `parse_mode=HTML` (резюме + транскрипт в `<blockquote>`).

Дедупликация: пара `resource_id` + `revision` в SQLite (`SQLITE_PATH`).

## Системный промпт AI по умолчанию

Роль — ассистент для **кратких записей в журнал** по транскриптам звонков. Текст зашит в коде (`internal/config/config.go`, константа `defaultJournalSystemPrompt`); переопределение через переменную **`AI_SYSTEM_PROMPT`**. Краткая суть: сжатая выжимка по-русски, факты без выдумок, структура «с кем / о чём / итог / шаги», без полного пересказа транскрипта.

## Лицензия

По усмотрению автора проекта.
