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

## Контракты

- **Диск**: `Authorization: OAuth <access_token>`; `GET .../disk/resources/last-uploaded`; скачивание через `resources/download` → `href`.
- **STT**: `POST` multipart, поле файла `audio`, ответ JSON `{"text":"..."}` (как в типичном Whisper-сервисе).
- **AI**: `POST {AI_BASE_URL}/chat/completions`, заголовок `Authorization: Bearer <AI_API_KEY>`, тело в формате OpenAI Chat Completions.
- **Telegram**: `https://api.telegram.org/bot<token>/sendMessage`, JSON с `chat_id` и опционально `message_thread_id`.

Дедупликация: пара `resource_id` + `revision` в SQLite (`SQLITE_PATH`).

## Лицензия

По усмотрению автора проекта.
