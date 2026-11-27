# Garage ships as a minimal image with only the /garage binary and no shell,
# so it can't self-bootstrap (cluster layout, dev access key, buckets) on its
# own. This wraps it in Alpine (which has one) so `docker compose up` gets a
# fully usable, pre-provisioned instance.
FROM dxflrs/garage:v2.4.1 AS garage

FROM alpine:3.24
COPY --from=garage /garage /usr/local/bin/garage
COPY garage.toml /etc/garage.toml
COPY garage-bootstrap.sh /usr/local/bin/garage-bootstrap.sh
COPY entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod +x /usr/local/bin/garage-bootstrap.sh /usr/local/bin/entrypoint.sh

EXPOSE 9000

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
