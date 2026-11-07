FROM docker:cli AS docker-cli

FROM nginx
COPY --from=docker-cli /usr/local/bin/docker /usr/local/bin/docker
RUN apt-get update \
 && apt-get install -yy python3 jq curl \
 && curl -fsSL https://github.com/acmesh-official/acme.sh/archive/refs/tags/3.1.6.tar.gz \
    | tar -xz -C /tmp \
 && install -m 0755 /tmp/acme.sh-3.1.6/acme.sh /usr/local/bin/acme.sh \
 && cp -r /tmp/acme.sh-3.1.6/dnsapi /usr/local/bin/dnsapi \
 && rm -rf /tmp/acme.sh-3.1.6 \
 && apt-get clean
ENV DPROXY_VERSION=3
COPY bin /bin
COPY etc /etc
COPY opt /opt
COPY dproxy /usr/local/bin/dproxy
ENTRYPOINT ["/bin/entrypoint"]
