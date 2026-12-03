# Nightly database backup job (Cloud Run job). pg_dump must be at least the
# server's major version (Supabase dashuri-prod runs Postgres 17).
FROM postgres:17-alpine
RUN apk add --no-cache curl openssl
COPY backup.sh /usr/local/bin/backup.sh
RUN chmod 0755 /usr/local/bin/backup.sh
USER postgres
ENTRYPOINT ["/usr/local/bin/backup.sh"]
