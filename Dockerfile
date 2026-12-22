FROM node:26-alpine AS frontend
WORKDIR /app/frontend
COPY frontend/package.json frontend/package-lock.json* ./
RUN npm ci
COPY frontend/ ./
RUN mkdir -p public/vendor/prettier public/vendor/mathjax/output/chtml/fonts \
 && cp node_modules/@xterm/xterm/lib/xterm.js public/vendor/xterm.js \
 && cp node_modules/@xterm/xterm/css/xterm.css public/vendor/xterm.css \
 && cp node_modules/@xterm/addon-fit/lib/addon-fit.js public/vendor/addon-fit.js \
 && cp node_modules/prettier/standalone.js public/vendor/prettier/standalone.js \
 && cp node_modules/prettier/plugins/markdown.js public/vendor/prettier/markdown.js \
 && cp node_modules/prettier/plugins/html.js public/vendor/prettier/html.js \
 && cp node_modules/mathjax-full/es5/tex-chtml-full.js public/vendor/mathjax/tex-chtml-full.js \
 && cp -r node_modules/mathjax-full/es5/output/chtml/fonts/woff-v2 public/vendor/mathjax/output/chtml/fonts/woff-v2 \
 && npm run build

FROM golang:1.26-alpine AS backend
WORKDIR /app/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN rm -rf web/* && touch web/.gitkeep
COPY --from=frontend /app/frontend/out/ ./web/
COPY --from=frontend /app/frontend/public/boot.html ./web/boot.html
COPY --from=frontend /app/frontend/public/brand.svg ./web/brand.svg
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /sefirot .

FROM alpine:3.25
RUN apk add --no-cache ca-certificates git bash tzdata \
 && adduser -D -u 10001 sefirot \
 && mkdir -p /data && chown sefirot:sefirot /data
COPY --from=backend /sefirot /usr/local/bin/sefirot
USER sefirot
WORKDIR /data
VOLUME ["/data"]
ENV SEFIROT_DATA_DIR=/data \
    SEFIROT_BIND=0.0.0.0 \
    SEFIROT_PORT=8080
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/api/health >/dev/null 2>&1 || exit 1
ENTRYPOINT ["/usr/local/bin/sefirot"]
