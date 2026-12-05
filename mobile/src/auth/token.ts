// Токен текущего сеанса в памяти процесса. Вне React: его читают и клиент API, и фоновая отправка записей.
// Постоянная копия — в SecureStore (storage.ts).
let current: string | null = null;

export const sessionToken = {
  get: () => current,
  set: (token: string | null) => {
    current = token;
  },
};
