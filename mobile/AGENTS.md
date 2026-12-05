# mobile · правила

Общие правила — в [../AGENTS.md](../AGENTS.md). Здесь — то, что относится только к приложению.

## Expo меняется каждый SDK

Не полагайся на память об API Expo и React Native. Сверяйся с документацией своей версии:
`https://docs.expo.dev/versions/v<major>.0.0/` (major — из `expo` в `package.json`) и `https://docs.expo.dev/llms.txt`.
Пакеты ставь через `npx expo install <pkg>` — он подбирает версии под SDK.

## Устройство

- `src/app/` — только экраны (expo-router), остальное — рядом: `api/` (клиент), `auth/` (сеанс, SecureStore),
  `ui/` (компоненты мудборда), `theme/`, `i18n/`, `lib/` (чистая логика с тестами).
- Клиент API — `openapi-fetch` по типам из `contracts/openapi.yaml` (`npm run gen:api`, файл `src/api/schema.d.ts`
  в git, CI проверяет актуальность). Ошибки — `ApiError` с `code` из контракта; решения принимаются по `code`.
- Токен — только в SecureStore и в заголовке `Authorization`. Не логировать токены, коды, тексты записей.
- `ios/` и `android/` генерируются (`npx expo prebuild`) и не коммитятся; нативные настройки — в `app.json` и плагинах.
- Строки интерфейса — в `src/i18n/ru.ts`, не в компонентах.
- Шрифт Manrope встроен плагином `expo-font`: стили через `font(weight)` из `theme` (на iOS — PostScript-имена).

## Команды

```sh
npm run typecheck && npm run lint && npm test   # то же, что CI
npx expo run:ios                                # сборка для разработки на симуляторе
npx expo-doctor                                 # проверка зависимостей
```
