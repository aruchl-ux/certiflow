# CertiFlow backend — Node.js runtime (Dokploy / any Docker host)
# Hono app bundled with esbuild into a single file; no Prisma at runtime
# (data access goes through Supabase).

# ---------- build ----------
FROM node:20-alpine AS builder
WORKDIR /app

COPY package*.json ./
RUN npm ci --no-audit --no-fund

COPY tsconfig.json ./
COPY src ./src
RUN npm run build:node

# ---------- runtime ----------
FROM node:20-alpine
WORKDIR /app
ENV NODE_ENV=production \
    PORT=3001

COPY --from=builder --chown=node:node /app/dist/server.cjs ./dist/server.cjs

USER node
EXPOSE 3001

HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=3 \
  CMD wget -qO- http://127.0.0.1:3001/health >/dev/null || exit 1

CMD ["node", "dist/server.cjs"]
