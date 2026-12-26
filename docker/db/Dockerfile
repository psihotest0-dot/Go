# The database of the project: PostgreSQL 19 with pgvector (the search by meaning) and
# pg_textsearch (BM25, the search by words). Used by docker-compose.override.yml (db, backup) and
# by .github/workflows/go.yml, so that the tests run on the server the books live on.
#
# Everything is pinned: the base image by digest (its publisher pushes the same tag again when
# PostgreSQL gets a minor release), the extension by the checksum of its release file. A new
# version is a decision: dump first, change it here, build, then recreate db and backup.
FROM alpine:3.23 AS unpack
ADD --checksum=sha256:d8001c7a8e314670434135e955416e3ed33838168db4e7052845b3746280b3ac \
    https://github.com/timescale/pg_textsearch/releases/download/v1.6.1/pg-textsearch-v1.6.1-pg19-amd64.zip /in.zip
RUN mkdir /out && unzip /in.zip -d /out && mv /out/*.deb /out/pg_textsearch.deb

FROM pgvector/pgvector:0.8.7-pg19-bookworm@sha256:89879f41d564f67b0c1462a491d16fcbc6de39ac10db17e7a4bba2138a5e0ba5
COPY --from=unpack /out/pg_textsearch.deb /tmp/
RUN dpkg -i /tmp/pg_textsearch.deb && rm /tmp/pg_textsearch.deb
# pg_textsearch works only when the server loads it at its start.
CMD ["postgres", "-c", "shared_preload_libraries=pg_textsearch"]
