# CertiFlow Deployment — Hostinger VPS + Dokploy

**Architecture**

```
Internet ──HTTPS──> Traefik (Dokploy) ──> frontend (nginx :80) ──/api──> backend (Node/Hono :3001)
                                                                              │
                                              Supabase (self-hosted on same VPS, Dokploy template)
                                              Postgres + Storage (bucket "documents")
```

- One VPS, everything managed in the Dokploy panel.
- Frontend and backend share one domain: nginx proxies `/api` to the backend, so no CORS issues and auth cookies are first-party.
- **Capacity for 200+ concurrent users** comes from two built-in queues:
  - **Waiting room** (`backend/src/middleware/admission.ts`): at most `ADMISSION_MAX_ACTIVE` API requests run at once, up to `ADMISSION_MAX_WAITING` wait in line. Past that, users see a full-screen waiting room (`frontend/src/components/WaitingRoom.tsx`) that retries automatically.
  - **Document queue** (`backend/src/services/jobQueue.ts`): PDFs are generated `DOC_CONCURRENCY` at a time. Employees see "Queue #N" / "Generating" on their dashboard.

> [!IMPORTANT]
> Both queues live in memory. Run **exactly one backend replica**. Don't scale it horizontally in Dokploy.

---

## 1. Hostinger VPS

1. hPanel → **VPS** → buy a plan. **KVM 2 (2 vCPU / 8 GB RAM)** is the minimum when self-hosting Supabase on the same box. **KVM 4** is safer for go-live.
2. Choose **OS with Panel → Dokploy** as the template. This installs Ubuntu + Docker + Dokploy. (On plain Ubuntu, run `curl -sSL https://dokploy.com/install.sh | sh` instead.)
3. Hostinger VPS **Firewall**: allow **22, 80, 443** and temporarily **3000** (Dokploy panel). Close 3000 after you put the panel behind a domain.
4. DNS (your domain registrar or Hostinger DNS), A records pointing to the VPS IP:
   - `certiflow.your-domain.com` (app)
   - `supabase.your-domain.com` (Supabase API / Studio)
   - `dokploy.your-domain.com` (panel, optional)
5. Open `http://<VPS-IP>:3000`, create the Dokploy admin account. Under **Settings → Server → Domain**, set `dokploy.your-domain.com` with Let's Encrypt, then close port 3000.

## 2. Supabase on the VPS (database + storage)

1. Dokploy → **Projects → Create Project** `certiflow`.
2. Inside it: **Create Service → Template → Supabase** → Deploy.
3. In the template's **Environment**, change every generated secret you're unsure about (`POSTGRES_PASSWORD`, `JWT_SECRET`, `ANON_KEY`, `SERVICE_ROLE_KEY`, `DASHBOARD_PASSWORD`). Assign domain `supabase.your-domain.com` to the **kong** service, port **8000**, HTTPS on.
4. Create the schema. Apply the SQL in `backend/prisma/migrations/*/migration.sql` **in folder order** using Supabase Studio → SQL editor, **or** from your PC:
   ```bash
   cd backend
   # DIRECT_URL / DATABASE_URL = postgresql://postgres:<POSTGRES_PASSWORD>@<VPS-IP>:5432/postgres
   npx prisma migrate deploy
   ```
   (Only expose Postgres port 5432 temporarily for this. Close it afterwards.)
5. **Migrating existing data from Supabase cloud** (if UAT data must carry over):
   ```bash
   pg_dump "<cloud-connection-string>" --data-only --schema=public -Fc -f certiflow.dump
   pg_restore -d "<vps-connection-string>" --data-only certiflow.dump
   ```
   Generated PDFs are regenerated on demand (admin → re-trigger), so storage does not need copying.
6. Seed the first super admin if the DB is empty: `npx prisma db seed` with the same connection env.

## 3. CertiFlow app (Compose service)

1. In the same project: **Create Service → Compose**.
2. **Provider**: GitHub (connect the repo), branch `main` (UAT: use your UAT branch).
   **Compose Path**: `./docker-compose.dokploy.yml`.
3. **Environment** tab:
   ```env
   SUPABASE_URL=https://supabase.your-domain.com
   SUPABASE_SERVICE_ROLE_KEY=<SERVICE_ROLE_KEY from the Supabase template>
   JWT_SECRET=<openssl rand -base64 64>
   FRONTEND_URL=https://certiflow.your-domain.com
   ADMISSION_MAX_ACTIVE=40
   ADMISSION_MAX_WAITING=300
   ADMISSION_WAIT_MS=15000
   DOC_CONCURRENCY=2
   ```
4. **Domains** tab → Add: host `certiflow.your-domain.com`, service **frontend**, port **80**, path `/`, HTTPS + Let's Encrypt.
5. **Deploy**. Check `https://certiflow.your-domain.com/health`. You should see `"status":"ok"` plus live `admission` / `doc_queue` counters.
6. Optional: **General → Autodeploy** (webhook on push) for UAT.

## 4. UAT / go-live checklist

- [ ] `/health` returns ok over HTTPS.
- [ ] Log in as employee, submit a request, and see "Queue #N" then "Generating" then a PDF link.
- [ ] Admin dashboard loads requests; re-trigger works.
- [ ] Load test before go-live (from a PC, not the VPS):
  ```bash
  npx autocannon -c 250 -d 30 https://certiflow.your-domain.com/health
  ```
  Then simulate logins with real test accounts. Watch `admission.waiting` on `/health`.
- [ ] Dokploy → **Monitoring**: CPU and RAM stay below ~80% during the test.
- [ ] Backups: Dokploy → Supabase service → **Backups** → schedule a daily Postgres dump to S3 / Hostinger object storage.
- [ ] Hostinger weekly VPS snapshot enabled.

## 5. Tuning the queues

| Variable | Default | Raise when | Lower when |
|---|---|---|---|
| `ADMISSION_MAX_ACTIVE` | 40 | CPU is low but users still see the waiting room | CPU is pegged or requests time out |
| `ADMISSION_MAX_WAITING` | 300 | Many users get "busy" instantly | rarely |
| `ADMISSION_WAIT_MS` | 15000 | — | Users wait too long before the waiting-room screen shows |
| `DOC_CONCURRENCY` | 2 | VPS has 4+ vCPU | PDF generation slows API responses |

Change the values in Dokploy → Environment, then **Redeploy**. Documents queued during a redeploy are re-queued automatically on boot.

## Local Docker run

```bash
cp backend/.env.docker.example backend/.env.docker   # fill values
docker compose up --build                            # http://localhost:8080
```

## Local development (unchanged)

```bash
cd backend && npm run dev     # wrangler, http://localhost:8787 (set VITE_API_URL accordingly)
cd frontend && npm run dev
```
