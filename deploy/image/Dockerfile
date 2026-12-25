FROM alpine:3.22
WORKDIR /app
RUN mkdir run log && chown 10001:10001 run log
COPY etc.toml /app/etc/etc.toml
COPY taf /app/taf
ENV DUE_ETC=/app/etc
USER 10001:10001
ENTRYPOINT ["/app/taf"]
