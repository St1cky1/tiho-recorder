package rabbitmq

import "time"

// SetRetryDelay укорачивает паузу перед повтором для тестов (очереди каждого теста в своём vhost).
func SetRetryDelay(d time.Duration) { retryDelay = d }
