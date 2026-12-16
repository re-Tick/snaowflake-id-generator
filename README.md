# Distributed Blog Service & Snowflake Unique ID Generator

A hands-on Go + PostgreSQL project demonstrating **64-bit Snowflake unique ID generation** across multiple load-balanced API instances and sharded PostgreSQL databases.

## Architecture

- **Load Balancer:** `nginx` on port `7070` (round-robin across `app-1` and `app-2`)
- **API Servers:** Two Go (`chi`) instances (`app-1`, `app-2`) with `pgxpool`, `viper` config, and `zap` logging
- **Sharded Databases:** Two PostgreSQL 17 instances (`db-shard-0` on `5432`, `db-shard-1` on `5433`)
- **Worker ID Registry:** `db-shard-0` hosts the `servers` table (`sql/v1/up.sql`) to dynamically assign and reclaim 5-bit `worker_id` values (`0–31`)
- **Snowflake ID Layout (`int64`):**
  ```text
  | 1 bit (0) | 41 bits (ms since 2023-01-01) | 5 bits (datacenter_id=9) | 5 bits (worker_id) | 12 bits (sequence) |
  ```

---

## Startup Commands

### Start the distributed stack
```bash
docker compose up --build -d
```

### Verify services & worker IDs
Hit `/health` multiple times to see `nginx` alternate between `app-1` and `app-2`:
```bash
curl http://localhost:7070/health
```

### Stop gracefully (keeps DB volumes, marks `servers.active = FALSE`)
```bash
docker compose down
```

### Fresh reset (wipes DB volumes so init SQL re-runs)
```bash
docker compose down -v && docker compose up --build -d
```

### API Endpoints
- **Health:** `GET /health`
- **Authors:** `POST /authors`, `GET /authors`, `GET /authors/{id}`, `PUT /authors/{id}`, `DELETE /authors/{id}`
- **Blogs:** `POST /blogs`, `GET /blogs` (supports `?author_id=`), `GET /blogs/{id}`, `PUT /blogs/{id}`, `DELETE /blogs/{id}`

---

## Testing & Benchmarking the ID Generator

### 1. Concurrency & race-detector test
Verifies 16 goroutines generating 1,000 IDs each with zero duplicates and zero data races:
```bash
go test -race -v ./...
```

### 2. In-memory Snowflake microbenchmark
Measures pure Snowflake ID throughput (`GenerateUniqueID` and `BenchmarkGenerateUniqueIDParallel`) without touching disk or Postgres:
```bash
go test -bench=. -benchmem ./utils
```

#### Benchmark Results & Number Crunching
Observed on `11th Gen Intel(R) Core(TM) i5-1135G7 @ 2.40GHz` (`linux/amd64`):
```text
BenchmarkGenerateUniqueID-8           	 3901803	       308.2 ns/op	       0 B/op	       0 allocs/op
BenchmarkGenerateUniqueIDParallel-8   	 3978207	       314.1 ns/op	       0 B/op	       0 allocs/op
```

- **Observed throughput:**
  - Single goroutine: `1,000,000,000 ns / 308.2 ns` ≈ **3.24 million IDs/sec** (`0` heap allocations)
  - Parallel goroutines: `1,000,000,000 ns / 314.1 ns` ≈ **3.18 million IDs/sec** (`0` heap allocations)
- **Theoretical Snowflake ceiling (per worker):**
  - 12-bit sequence = `2^12 = 4,096` IDs/ms → `4,096 × 1,000` = **4,096,000 IDs/sec** (`~244.1 ns/ID` minimum)
  - Our implementation hits **~79% of the theoretical single-worker ceiling** (the ~64 ns/op difference comes from `sync.Mutex`, `time.Now()`, and `waitNextMillis` pauses when a millisecond's 4,096-ID quota fills up).
- **Cluster-wide capacity:**
  - Across 32 workers (`5-bit worker_id` in 1 datacenter): `32 × 4.096M` ≈ **131M IDs/sec**
  - Across all 1,024 nodes (`5-bit datacenter_id × 5-bit worker_id`): `1,024 × 4.096M` ≈ **4.19B IDs/sec**
- **Timestamp lifespan (`41 bits`):**
  - `2^41 ms` ≈ **69.7 years** from the custom epoch (`2023-01-01`).

### 3. HTTP load testing (without filling your disk)
To benchmark the full HTTP + DB stack with tools like [`hey`](https://github.com/rakyll/hey):

1. **Test pure HTTP/router throughput (`GET /health`):**
   ```bash
   hey -n 20000 -c 100 http://localhost:7070/health
   ```

2. **Test DB writes (`POST /blogs`):**
   Create an author first via `POST /authors`, then load-test blog creation:
   ```bash
   hey -n 10000 -c 50 -m POST -T "application/json" \
     -d '{"author_id":<AUTHOR_ID>,"title":"bench","content":"hello"}' \
     http://localhost:7070/blogs
   ```

> **Disk-space tip:** After heavy DB benchmarks, run `docker compose down -v` to reclaim disk space from `db_shard_0_data` and `db_shard_1_data` (or mount `/var/lib/postgresql/data` as `tmpfs` in a compose override so benchmark data stays in RAM).

---

## What to Learn from This Project

1. **Why distributed systems need Snowflake IDs:** Single-DB `IDENTITY`/`AUTO_INCREMENT` collides across shards and creates a central bottleneck; 64-bit Snowflake IDs are globally unique, k-sortable by time, and require zero runtime coordination.
2. **Bit-packing & concurrency edge cases:** Packing timestamp, datacenter ID, worker ID, and sequence into an `int64` with `sync.Mutex`, handling sequence overflow (>4,096 IDs/ms), and guarding against backward clock skew.
3. **Race-free worker ID leasing:** Using PostgreSQL transactions with `SELECT ... FOR UPDATE SKIP LOCKED` to safely claim/reuse inactive server slots at startup and release them on `SIGINT`/`SIGTERM` graceful shutdown.
4. **Database sharding basics:** Routing queries across multiple Postgres pools (`db.ShardRouter`) and co-locating child records (`blogs`) on the same shard as their parent (`author_id`).
5. **Go & Docker Compose fundamentals:** Structuring a Go service with `chi`, `pgxpool`, `viper`, `zap`, multi-stage `Dockerfile`, healthchecks, and `nginx` load balancing.
