## Изучите [README.md](.\README.md) файл и структуру проекта.

# Задание 1

1. Спроектируйте to be архитектуру КиноБездны, разделив всю систему на отдельные домены и организовав интеграционное взаимодействие и единую точку вызова сервисов.
Результат представьте в виде контейнерной диаграммы в нотации С4.
Добавьте ссылку на файл в этот шаблон

[ссылка на файл](cinemaabyss-tobe-c4.drawio)

### Описание To-Be архитектуры

Целевая архитектура разделена на следующие домены:

| Домен | Сервис | Ответственность |
|-------|--------|-----------------|
| Gateway | Proxy (API Gateway) | Единая точка входа, маршрутизация, Strangler Fig |
| Пользователи | Monolith | Users, аутентификация |
| Платежи | Monolith | Payments, Subscriptions, Discounts |
| Метаданные | Movies Service | Фильмы, жанры, рейтинги |
| События | Events Service | Асинхронные события User/Payment/Movie |
| Данные | PostgreSQL | Единое хранилище (на этапе миграции) |
| Messaging | Apache Kafka | Топики movie-events, user-events, payment-events |

**Интеграционное взаимодействие:**
- Клиенты (Web, Mobile, Smart TV) обращаются только к API Gateway
- Proxy маршрутизирует `/api/movies` в Movies Service (с постепенным переключением %) или Monolith
- Proxy маршрутизирует `/api/users`, `/api/payments`, `/api/subscriptions` в Monolith
- Proxy маршрутизирует `/api/events/*` в Events Service
- Events Service публикует и потребляет сообщения через Kafka
- Рекомендательная система — асинхронное внешнее взаимодействие
- CI/CD (GitHub Actions) → GHCR → Kubernetes (Helm)

# Задание 2

### 1. Proxy

Реализован сервис в `./src/microservices/proxy` на Go с паттерном **Strangler Fig**:

- **Единая точка входа** — все запросы проходят через proxy на порту 8000
- **Фиче-флаг `GRADUAL_MIGRATION`** — включает/выключает постепенную миграцию
- **`MOVIES_MIGRATION_PERCENT`** — процент запросов к `/api/movies`, направляемых в Movies Service (остальные — в Monolith)
- Маршрутизация `/api/events/*` → Events Service
- Остальные маршруты → Monolith
- Health check: `GET /health` → `Strangler Fig Proxy is healthy`

**Тестирование:**
```bash
curl http://localhost:8000/api/movies
curl http://localhost:8000/health
```

Для проверки постепенного перехода измените `MOVIES_MIGRATION_PERCENT` в `docker-compose.yml` (0, 50, 100) и сравните логи monolith/movies-service.

### 2. Kafka

Реализован MVP сервис events в `./src/microservices/events`:

- **Producer** — при POST-запросах публикует события в топики Kafka
- **Consumer** — фоновые goroutine читают топики и логируют события
- **API endpoints:**
  - `POST /api/events/movie` → топик `movie-events`
  - `POST /api/events/user` → топик `user-events`
  - `POST /api/events/payment` → топик `payment-events`
  - `GET /api/events/health` → `{"status": true}`

**Запуск тестов:**
```bash
cd tests/postman
npm install
npm run test:local
```

**Скриншот Postman-тестов** (42/42 assertions passed):

![Postman tests](postman.png)

**Скриншот Kafka UI** (http://localhost:8090):

![Kafka UI](Kafka.png)

![Kafka Topics](Kafka-Topics.png)


# Задание 3

### CI/CD

Обновлён `.github/workflows/api-tests.yml` (переименован в **CI/CD Pipeline**):
- **Job 1: Run API Tests** — тесты через Docker Compose + Newman
- **Job 2: Build and Push Docker Images** — сборка и push всех 4 образов в GHCR после успешных тестов
- Образы: `ghcr.io/timofeevkoffice/sprint2/{monolith,movies-service,events-service,proxy-service}:latest`
- Триггер: push в `main` / `cinema` при изменении кода

> После push в ветку `cinema` в GitHub Actions появятся обе джобы. Убедитесь, что пакеты в GHCR **публичные** (Package settings → Change visibility → Public).

### Proxy в Kubernetes

#### Шаг 1
- Образы обновлены на `ghcr.io/timofeevkoffice/sprint2/*`
- `dockerconfigsecret.yaml` — заполнен base64 docker config для GHCR
- Для локального деплоя: создайте PAT с правом `read:packages` и обновите секрет

#### Шаг 2
Созданы/доработаны:
- `src/kubernetes/proxy-service.yaml` — Deployment + Service
- `src/kubernetes/events-service.yaml` — Deployment + Service
- `src/kubernetes/ingress.yaml` — маршрут `/` → proxy-service, `/api/events` → events-service
- `src/kubernetes/configmap.yaml` — добавлен `EVENTS_SERVICE_URL`

**Деплой:**
```bash
kubectl apply -f src/kubernetes/namespace.yaml
kubectl apply -f src/kubernetes/configmap.yaml
kubectl apply -f src/kubernetes/secret.yaml
kubectl apply -f src/kubernetes/dockerconfigsecret.yaml
kubectl apply -f src/kubernetes/postgres-init-configmap.yaml
kubectl apply -f src/kubernetes/postgres.yaml
kubectl apply -f src/kubernetes/kafka/kafka.yaml
kubectl apply -f src/kubernetes/monolith.yaml
kubectl apply -f src/kubernetes/movies-service.yaml
kubectl apply -f src/kubernetes/events-service.yaml
kubectl apply -f src/kubernetes/proxy-service.yaml
minikube addons enable ingress
kubectl apply -f src/kubernetes/ingress.yaml
# /etc/hosts: 127.0.0.1 cinemaabyss.example.com
minikube tunnel
curl http://cinemaabyss.example.com/api/movies
```

#### Шаг 3
> Скриншоты вывода `https://cinemaabyss.example.com/api/movies` и логов events-service — приложить после деплоя в minikube.

# Задание 4

Helm-чарты доработаны:

1. **`src/kubernetes/helm/values.yaml`** — образы `ghcr.io/timofeevkoffice/sprint2/*`, `imagePullSecrets.enabled: false` (публичный GHCR)
2. **`templates/dockerconfigsecret.yaml`** — секрет создаётся только при `imagePullSecrets.enabled: true`
3. Для приватного реестра: создайте PAT с `read:packages`, сгенерируйте `.dockerconfigjson` и установите:
   ```bash
   helm install cinemaabyss ./src/kubernetes/helm \
     --set imagePullSecrets.enabled=true \
     --set imagePullSecrets.dockerconfigjson="$(cat ~/.docker/config.json | base64 -w0)"
   ```
4. **`templates/services/proxy-service.yaml`** — Deployment + Service с envFrom configmap, probes
5. **`templates/services/events-service.yaml`** — Deployment + Service с KAFKA_BROKERS, probes
6. Исправлен `MOVIES_SERVICE_URL` в helm configmap: `movies-service` вместо `movies`

**Установка:**
```bash
kubectl delete all --all -n cinemaabyss
kubectl delete namespace cinemaabyss
helm install cinemaabyss ./src/kubernetes/helm --namespace cinemaabyss --create-namespace
kubectl get pods -n cinemaabyss
minikube tunnel
curl http://cinemaabyss.example.com/api/movies
```

> Скриншот helm-деплоя и вывода API — приложить после установки.

## Удаляем все

```bash
kubectl delete all --all -n cinemaabyss
kubectl delete namespace cinemaabyss
```
