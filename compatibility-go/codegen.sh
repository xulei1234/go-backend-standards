#!/bin/sh
set -eu
root=$(pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
goctl --version
protoc --version
protoc-gen-go --version
protoc-gen-go-grpc --version
for pass in a b; do
    dest="$work/$pass"
    mkdir -p "$dest/pb" "$dest/api"
    cp go.mod go.sum "$dest/"
    (
        cd "$dest"
        goctl api go --api "$root/contracts/probe.api" --dir api
        protoc -I "$root/contracts" --go_out=paths=source_relative:pb \
            --go-grpc_out=paths=source_relative:pb "$root/contracts/probe.proto"
    )
done
diff -qr "$work/a/api" "$work/b/api"
diff -qr "$work/a/pb" "$work/b/pb"
(cd "$work/a" && go test -mod=readonly ./pb)
printf '%s\n' 'API and RPC regeneration matched; generated RPC package compiled.'
