# Demo databases

Local services and sample data for screenshots of the Database screen.

```sh
docker compose -f demo/docker-compose.yml up -d
docker compose -f demo/docker-compose.yml ps
```

The services join the web app's Docker network (`melaio-db_default`), so the
connections in `seed/connections.json` reach them by service name:

| Connection        | Service      | Host:port         | User / password        |
| ----------------- | ------------ | ----------------- | ---------------------- |
| Shop — PostgreSQL | demo-postgres | demo-postgres:5432 | demo/demo, demo_ro/demo_ro |
| CRM — MySQL       | demo-mysql   | demo-mysql:3306   | demo/demo, demo_ro/demo_ro |
| Catalog — MongoDB | demo-mongo   | demo-mongo:27017  | demo/demo              |
| Analytics — ClickHouse | demo-clickhouse | demo-clickhouse:9000 | (none)            |
| Search — Elasticsearch | demo-elasticsearch | demo-elasticsearch:9200 | (none)       |
| Sessions — Redis  | demo-redis   | demo-redis:6379   | (none)                 |
| Assets — SeaweedFS | demo-seaweedfs | demo-seaweedfs:8333 | demo/demodemo |
| Orders — Kafka   | demo-kafka   | demo-kafka:9092   | (none)                 |

From the host the same services are on 55440 (Postgres), 33306 (MySQL),
27018 (MongoDB), 6380 (Redis), 8334 (S3), 9334 (master), 8889 (filer UI),
59000 (ClickHouse), 58123 (ClickHouse HTTP) and 59200 (Elasticsearch).

The data lives in the `melaio-demo_*` volumes. `down` keeps it; `down -v` wipes
it, and the next `up` runs the seed scripts again.

If the app runs in another Docker network, connect its container to this one
(`docker network connect melaio-db_default <app-container>`) or change
`networks.app` in the compose file, then update the connections' hosts.

## Seeding the connections

`seed/connections.json` holds the eight connections — the seven databases
above and the Kafka broker. Mount it in the app and name it:

```yaml
# the app's compose file
    volumes:
      - melaio-web-db-data:/data
      - ./demo/seed:/seed:ro
    environment:
      SEED_CONNECTIONS_FILE: /seed/connections.json
```

At startup the server creates every connection of the file it doesn't have
yet (by name) and leaves one that already exists as it is, so a restart never
overwrites an admin's edit. Deleting a seeded connection brings it back on the
next restart.
