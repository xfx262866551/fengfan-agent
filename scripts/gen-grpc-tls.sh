#!/usr/bin/env bash
# Generate internal CA, DocReader server cert, and App client cert for gRPC TLS/mTLS.
#
# Usage:
#   ./scripts/gen-grpc-tls.sh [--out-dir ./certs/grpc] [--days 825] [--san "DNS:docreader,DNS:localhost,IP:127.0.0.1"] [--force]
#
# Outputs (inside OUT_DIR):
#   ca.crt, ca.key         Internal Root CA
#   server.crt, server.key DocReader gRPC server certificate (extendedKeyUsage=serverAuth)
#   client.crt, client.key App gRPC client certificate for mTLS (extendedKeyUsage=clientAuth)

set -euo pipefail

OUT_DIR="./certs/grpc"
DAYS=825
SAN="DNS:docreader,DNS:localhost,IP:127.0.0.1"
FORCE=0

usage() {
  cat <<'EOF'
Usage: ./scripts/gen-grpc-tls.sh [OPTIONS]

Options:
  --out-dir <dir>   Output directory for generated certificates (default: ./certs/grpc)
  --days <n>        Validity period in days for leaf certs (default: 825)
  --san <list>      SubjectAltName list for DocReader server cert
                    (default: DNS:docreader,DNS:localhost,IP:127.0.0.1)
  --force           Overwrite existing certificates in --out-dir
  -h, --help        Show this help
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --out-dir) OUT_DIR="$2"; shift 2 ;;
    --days) DAYS="$2"; shift 2 ;;
    --san) SAN="$2"; shift 2 ;;
    --force) FORCE=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "ERROR: unknown argument: $1" >&2; usage >&2; exit 2 ;;
  esac
done

if ! command -v openssl >/dev/null 2>&1; then
  echo "ERROR: openssl is required on PATH" >&2
  exit 1
fi

case "$DAYS" in
  ''|*[!0-9]*) echo "ERROR: --days must be a positive integer" >&2; exit 2 ;;
esac

mkdir -p "$OUT_DIR"

if [ "$FORCE" -ne 1 ] && [ -f "$OUT_DIR/ca.crt" ] && [ -f "$OUT_DIR/server.crt" ] && [ -f "$OUT_DIR/client.crt" ]; then
  echo "Certificates already exist in $OUT_DIR (use --force to regenerate)."
  exit 0
fi

TMP_CONF="$OUT_DIR/.openssl.cnf"
trap 'rm -f "$TMP_CONF" "$OUT_DIR"/*.csr "$OUT_DIR"/*.srl' EXIT

# 1. Internal Root CA (ECDSA P-256)
cat >"$TMP_CONF" <<'EOF'
[req]
distinguished_name = dn
x509_extensions = v3_ca
prompt = no

[dn]
CN = Fengfan Internal gRPC Root CA

[v3_ca]
basicConstraints = critical, CA:TRUE, pathlen:0
keyUsage = critical, keyCertSign, cRLSign
subjectKeyIdentifier = hash
EOF

openssl ecparam -name prime256v1 -genkey -noout -out "$OUT_DIR/ca.key"
openssl req -x509 -new -nodes -key "$OUT_DIR/ca.key" -sha256 -days 3650 \
  -config "$TMP_CONF" -extensions v3_ca \
  -out "$OUT_DIR/ca.crt"

# 2. DocReader Server Cert
cat >"$TMP_CONF" <<EOF
[req]
distinguished_name = dn
req_extensions = v3_req
prompt = no

[dn]
CN = docreader

[v3_req]
basicConstraints = CA:FALSE
keyUsage = critical, digitalSignature, keyEncipherment
extendedKeyUsage = serverAuth
subjectAltName = ${SAN}
EOF

openssl ecparam -name prime256v1 -genkey -noout -out "$OUT_DIR/server.key"
openssl req -new -key "$OUT_DIR/server.key" -out "$OUT_DIR/server.csr" -config "$TMP_CONF"
openssl x509 -req -in "$OUT_DIR/server.csr" -CA "$OUT_DIR/ca.crt" -CAkey "$OUT_DIR/ca.key" \
  -CAcreateserial -out "$OUT_DIR/server.crt" -days "$DAYS" -sha256 \
  -extfile "$TMP_CONF" -extensions v3_req

# 3. App Client Cert (for mTLS)
cat >"$TMP_CONF" <<'EOF'
[req]
distinguished_name = dn
req_extensions = v3_req
prompt = no

[dn]
CN = fengfan-app

[v3_req]
basicConstraints = CA:FALSE
keyUsage = critical, digitalSignature
extendedKeyUsage = clientAuth
EOF

openssl ecparam -name prime256v1 -genkey -noout -out "$OUT_DIR/client.key"
openssl req -new -key "$OUT_DIR/client.key" -out "$OUT_DIR/client.csr" -config "$TMP_CONF"
openssl x509 -req -in "$OUT_DIR/client.csr" -CA "$OUT_DIR/ca.crt" -CAkey "$OUT_DIR/ca.key" \
  -CAcreateserial -out "$OUT_DIR/client.crt" -days "$DAYS" -sha256 \
  -extfile "$TMP_CONF" -extensions v3_req

# Private keys: 0640/0600 (readable by UID 10001 docreader when mounted :ro or chowned)
chmod 600 "$OUT_DIR/ca.key"
chmod 644 "$OUT_DIR/ca.crt" "$OUT_DIR/server.crt" "$OUT_DIR/client.crt"
chmod 600 "$OUT_DIR/server.key" "$OUT_DIR/client.key"

echo "Generated gRPC TLS/mTLS certificates in: $OUT_DIR"
echo "  SAN: $SAN"
echo "  Verify server cert: $(openssl verify -CAfile "$OUT_DIR/ca.crt" "$OUT_DIR/server.crt")"
echo "  Verify client cert: $(openssl verify -CAfile "$OUT_DIR/ca.crt" "$OUT_DIR/client.crt")"
echo ""
echo "Recommended production .env entries:"
echo "  GRPC_AUTH_TOKEN=$(openssl rand -hex 32)"
echo "  DOCREADER_REQUIRE_AUTH=true"
echo "  GRPC_TLS_ENABLED=true"
echo "  GRPC_MTLS_REQUIRE_CLIENT_CERT=true"
echo "  GRPC_TLS_CA=/etc/docreader/tls/ca.crt"
echo "  GRPC_TLS_CERT=/etc/docreader/tls/client.crt   # server.crt on docreader"
echo "  GRPC_TLS_KEY=/etc/docreader/tls/client.key    # server.key on docreader"
echo "  GRPC_TLS_SERVER_NAME=docreader"
