// Сборка для телефона против сервера на Mac в домашней сети (http://192.168.…:8080): Android в релизной сборке
// по умолчанию запрещает незашифрованный HTTP. Разрешаем его, только когда адрес сервера сборки — http://;
// сборки с https://-сервером остаются без исключения. На iOS локальная сеть уже разрешена
// (NSAllowsLocalNetworking в шаблоне Expo).
const { withAndroidManifest } = require('expo/config-plugins');

module.exports = function withLanHttp(config) {
  const url = process.env.EXPO_PUBLIC_TIHO_API_URL ?? '';
  if (!url.startsWith('http://')) return config;
  return withAndroidManifest(config, (cfg) => {
    const app = cfg.modResults.manifest.application?.[0];
    if (app) app.$['android:usesCleartextTraffic'] = 'true';
    return cfg;
  });
};
