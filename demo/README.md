# Demo databases

Local services and sample data for screenshots of the Database screen.

```sh
docker compose -f demo/docker-compose.yml up -d
docker compose -f demo/docker-compose.yml ps
```

The services join the web app's Docker network (`melaio-db_default`), so the
connections already seeded in the app reach them by service name:

| Connection        | Service      | Host:port         | User / password        |
| ----------------- | ------------ | ----------------- | ---------------------- |
| Shop — PostgreSQL | demo-postgres | demo-postgres:5432 | demo/demo, demo_ro/demo_ro |
| CRM — MySQL       | demo-mysql   | demo-mysql:3306   | demo/demo, demo_ro/demo_ro |
| Catalog — MongoDB | demo-mongo   | demo-mongo:27017  | demo/demo              |
| Sessions — Redis  | demo-redis   | demo-redis:6379   | (none)                 |
| Assets — SeaweedFS | demo-seaweedfs | demo-seaweedfs:8333 | demo/demodemo |
| Orders — Kafka   | demo-kafka   | demo-kafka:9092   | (none)                 |

From the host the same services are on 55440 (Postgres), 33306 (MySQL),
27018 (MongoDB), 6380 (Redis) and 8334 (S3), 9334 (master), 8889 (filer UI).

The data lives in the `melaio-demo_*` volumes. `down` keeps it; `down -v` wipes
it, and the next `up` runs the seed scripts again.

If the app runs in another Docker network, connect its container to this one
(`docker network connect melaio-db_default <app-container>`) or change
`networks.app` in the compose file, then update the connections' hosts.
