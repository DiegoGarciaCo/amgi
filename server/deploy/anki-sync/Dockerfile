# Anki's own self-hosted sync server, built from the same release the app's
# engine is pinned to (anki-upstream submodule → tag 26.05). Keep them in step:
# a newer engine may speak a newer sync protocol.
FROM rust:1-alpine AS build
ARG ANKI_VERSION=26.05
RUN apk add --no-cache build-base protobuf protobuf-dev git
RUN cargo install --locked --git https://github.com/ankitects/anki.git --tag ${ANKI_VERSION} \
      --root /out anki-sync-server

FROM alpine:3
RUN adduser -D -h /home/anki anki && mkdir -p /data && chown anki /data
COPY --from=build /out/bin/anki-sync-server /usr/local/bin/anki-sync-server
USER anki
ENV SYNC_BASE=/data SYNC_HOST=0.0.0.0 SYNC_PORT=8080
EXPOSE 8080
CMD ["anki-sync-server"]
