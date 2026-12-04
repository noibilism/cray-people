# syntax=docker/dockerfile:1.7
FROM node:22-alpine AS base
ENV NEXT_TELEMETRY_DISABLED=1
RUN apk add --no-cache libc6-compat

FROM base AS deps
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --ignore-scripts

FROM base AS build
WORKDIR /app
# Rewrites, cookie names and NEXT_PUBLIC_* are read at build time. On Railway, service variables are passed as build args.
ARG API_INTERNAL_URL=http://api.railway.internal:8080
ARG NEXT_PUBLIC_API_URL=
ARG NEXT_PUBLIC_APP_DOMAIN=
ARG NEXT_PUBLIC_DEV_TENANT=
ARG NEXT_PUBLIC_DEFAULT_TENANT=
ARG SESSION_COOKIE=cray_at
ARG REFRESH_COOKIE=cray_rt
ARG PLATFORM_SESSION_COOKIE=cray_pat
ARG CSRF_COOKIE=cray_csrf
ARG NEXT_PUBLIC_API_MOCKING=disabled
ENV API_INTERNAL_URL=$API_INTERNAL_URL \
    NEXT_PUBLIC_API_URL=$NEXT_PUBLIC_API_URL \
    NEXT_PUBLIC_APP_DOMAIN=$NEXT_PUBLIC_APP_DOMAIN \
    NEXT_PUBLIC_DEV_TENANT=$NEXT_PUBLIC_DEV_TENANT \
    NEXT_PUBLIC_DEFAULT_TENANT=$NEXT_PUBLIC_DEFAULT_TENANT \
    SESSION_COOKIE=$SESSION_COOKIE REFRESH_COOKIE=$REFRESH_COOKIE \
    PLATFORM_SESSION_COOKIE=$PLATFORM_SESSION_COOKIE CSRF_COOKIE=$CSRF_COOKIE
COPY --from=deps /app/node_modules ./node_modules
COPY . .
# SEC-012: mock mode and the MSW service worker never ship. Refuse a mocked build, drop the worker script,
# and fail if the build output still bundles the MSW runtime.
RUN test "$NEXT_PUBLIC_API_MOCKING" != "enabled" \
 && rm -f public/mockServiceWorker.js \
 && npm run build \
 && ! grep -rIl --include='*.js' -e 'setupWorker' .next/static .next/server 2>/dev/null | grep -q .

FROM base AS runner
WORKDIR /app
ENV NODE_ENV=production \
    HOSTNAME=0.0.0.0 \
    PORT=3000
RUN addgroup -S -g 1001 app && adduser -S -u 1001 -G app app
COPY --from=build --chown=app:app /app/.next/standalone ./
COPY --from=build --chown=app:app /app/.next/static ./.next/static
COPY --from=build --chown=app:app /app/public ./public
USER app
EXPOSE 3000
HEALTHCHECK --interval=30s --timeout=3s --start-period=15s CMD wget -qO- "http://127.0.0.1:${PORT}/offline" >/dev/null || exit 1
# Railway injects $PORT; the standalone server reads it.
CMD ["node", "server.js"]
