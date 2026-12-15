#!/usr/bin/env bats
load $BATS_TEST_DIRNAME/setup/common.bash

setup() {
    setup_common
    openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost \
        -keyout server.key -out server.crt
}

teardown() {
    teardown_common
}

# start_tls_server starts a server with a TLS certificate and a Unix socket in the current directory.
# The first argument sets listener.require_secure_transport.
start_tls_server() {
    PORT=$( definePORT )
    cat > config.yaml <<EOF
log_level: warn
listener:
  host: 127.0.0.1
  port: $PORT
  tls_cert: server.crt
  tls_key: server.key
  require_secure_transport: $1
  socket: $(pwd)/.s.PGSQL.$PORT
EOF
    start_sql_server_with_args -data-dir=. -config=config.yaml
}

@test 'tls: require_secure_transport rejects connections without TLS' {
    start_tls_server true

    run psql "host=127.0.0.1 port=$PORT user=postgres dbname=postgres sslmode=disable" -c "SELECT 1;"
    [ "$status" -ne 0 ]
    [[ "$output" =~ 'FATAL:  no pg_hba.conf entry for host "127.0.0.1", user "postgres", database "postgres", no encryption' ]] || false

    run psql "host=127.0.0.1 port=$PORT user=postgres dbname=postgres sslmode=require" -c "\conninfo"
    [ "$status" -eq 0 ]
    [[ "$output" =~ "SSL connection" ]] || false

    # libpq's default sslmode is prefer, which negotiates TLS
    run psql "host=127.0.0.1 port=$PORT user=postgres dbname=postgres" -c "\conninfo"
    [ "$status" -eq 0 ]
    [[ "$output" =~ "SSL connection" ]] || false

    # Unix socket connections are exempt
    run psql "host=$(pwd) port=$PORT user=postgres dbname=postgres" -At -c "SELECT 1;"
    [ "$status" -eq 0 ]
    [ "$output" = "1" ]
}

@test 'tls: connections without TLS are allowed when require_secure_transport is false' {
    start_tls_server false

    run psql "host=127.0.0.1 port=$PORT user=postgres dbname=postgres sslmode=disable" -c "\conninfo"
    [ "$status" -eq 0 ]
    [[ ! "$output" =~ "SSL connection" ]] || false
}
