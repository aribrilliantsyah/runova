# shellcheck shell=bash disable=SC2034,SC2153
# Image scenarios (10-13): deploy Docker images from the local registries of stack.sh.
# Sourced by run.sh after its own scenarios (needs ADMIN_JAR, WORK, PANEL and lib.sh);
# it is not run on its own.
#
# Fixtures: test/fixtures/image-app (non-root, writes /data, listens on $PORT) and
# test/fixtures/image-root (entrypoint su-exec, needs a start command).

REG="localhost:$REG_PORT"
REG_AUTH="localhost:$REG_AUTH_PORT"
CITRA_JAR="$WORK/citra.jar"
CITRA_PASSWORD="citra-password-789"
DOCKER_CFG="$WORK/docker-config"
FIXTURES="$REPO/test/fixtures"

# build_push DIR REF [docker build args...]: builds a fixture and pushes it to REF's registry.
build_push() {
	local dir=$1 ref=$2
	shift 2
	docker build -q "$@" -t "$ref" "$FIXTURES/$dir" >/dev/null || fail "build $dir gagal"
	docker --config "$DOCKER_CFG" push -q "$ref" >/dev/null || fail "push $ref gagal"
}

# inspect_image REF [CREDENTIAL_ID]: sets CODE and BODY; on 200 also UP.
inspect_image() {
	local data
	data=$(jq -nc --arg ref "$1" --argjson c "${2:-null}" '{ref: $ref} + (if $c then {credential_id: $c} else {} end)')
	req "$CITRA_JAR" POST /api/images/inspect "$data"
	UP=$(jq -r '.id // ""' <<<"$BODY")
}

# create_image_app NAME [EXTRA_JSON]: creates an app from the upload in UP without waiting; sets BODY and APP_ID.
create_image_app() {
	local extra=${2-}
	[[ -n $extra ]] || extra='{}'
	req "$CITRA_JAR" POST /api/apps "$(jq -nc --arg up "$UP" --arg n "$1" --argjson extra "$extra" \
		'{upload_id: $up, name: $n, internal_port: 8080, memory_mb: 128, ip_access: true, env: []} + $extra')"
	expect 201
	APP_ID=$(jq -r .app.id <<<"$BODY")
	IP_PORT=$(jq -r .app.ip_port <<<"$BODY")
}

# wait_failed ID: waits until the app is failed and no deploy is in flight; the answer stays in BODY.
wait_failed() {
	local i
	for ((i = 0; i < 180; i++)); do
		req "$CITRA_JAR" GET "/api/apps/$1"
		expect 200
		if [[ $(jq -r .app.status <<<"$BODY") == failed && $(jq -r .busy <<<"$BODY") == false ]]; then
			return 0
		fi
		sleep 1
	done
	fail "aplikasi $1 tidak berstatus failed dalam 180 detik: $BODY"
}

# set_image_settings FILTER: edits the settings JSON with a jq filter (the allowlist is kept by the server).
set_image_settings() {
	req "$ADMIN_JAR" GET /api/settings
	expect 200
	req "$ADMIN_JAR" PUT /api/settings "$(jq -c "$1" <<<"$BODY")"
	expect 200
}

# ---------------------------------------------------------------------------
scenario "10 image-setup"
command -v docker >/dev/null || fail "docker tidak ditemukan"
mkdir -p "$DOCKER_CFG"
printf '%s' "$REG_PASSWORD" | docker --config "$DOCKER_CFG" login "$REG_AUTH" -u "$REG_USER" --password-stdin >/dev/null ||
	fail "login ke registry $REG_AUTH gagal"
build_push image-app "$REG/image-app:1" --build-arg VERSION=1
build_push image-app "$REG/image-app:2" --build-arg VERSION=2
build_push image-app "$REG/image-arm:1" --build-arg VERSION=1 --platform linux/arm64
build_push image-root "$REG/image-root:1"
build_push image-app "$REG_AUTH/private-app:1" --build-arg VERSION=private

req "$ADMIN_JAR" POST /api/users "$(jq -nc --arg p "$CITRA_PASSWORD" '{username: "citra", password: $p, role: "user"}')"
expect 201
login "$CITRA_JAR" citra "$CITRA_PASSWORD"

# The image runtime is off and the allowlist empty until the admin sets them.
inspect_image "$REG/image-app:1"
expect 403
set_image_settings '.runtimes.image = true'
inspect_image "$REG/image-app:1"
expect 400
[[ $(jq -r .error <<<"$BODY") != "" ]] || fail "tanpa allowlist, pesan error kosong: $BODY"
"$RUNOVA_BIN" panel set --images "$REG/*,$REG_AUTH/*" >/dev/null || fail "runova panel set --images gagal"
req "$ADMIN_JAR" GET /api/server
expect 200
[[ $(jq -r '.images_allowlist | length' <<<"$BODY") == 2 ]] || fail "allowlist di /api/server: $BODY"
# PUT /api/settings keeps the list the CLI stored.
set_image_settings '.image_max_mb = 2048'
req "$ADMIN_JAR" GET /api/server
expect 200
[[ $(jq -r '.images_allowlist | length' <<<"$BODY") == 2 ]] || fail "PUT /api/settings mengubah allowlist: $BODY"
pass "image dimatikan dan allowlist kosong menolak; setelah runtime dinyalakan dan allowlist diisi lewat CLI, daftar bertahan setelah PUT /api/settings"

# ---------------------------------------------------------------------------
scenario "11 image-deploy"
inspect_image "$REG/image-app:1"
expect 200
[[ $(jq -r .report.kind <<<"$BODY") == image ]] || fail "laporan image: $BODY"
digest1=$(jq -r .report.digest <<<"$BODY")
[[ $digest1 == sha256:* ]] || fail "digest image tidak ada: $BODY"
create_image_app imgapp
IMG_ID=$APP_ID
IMG_PORT=$IP_PORT
wait_app "$CITRA_JAR" "$IMG_ID"
body=$(curl_ok "http://127.0.0.1:$IMG_PORT/index.html")
[[ $body == "image 1" ]] || fail "GET / = $body"
req "$CITRA_JAR" GET "/api/apps/$IMG_ID"
expect 200
[[ $(jq -r .deployment.image_digest <<<"$BODY") == "$digest1" ]] || fail "digest deployment: $BODY"
pass "image-app:1 berjalan di 127.0.0.1:$IMG_PORT dari $digest1"

# Redeploy without a gap: a request loop sees only 200s from start to finish.
: >"$WORK/image-loop.log"
rm -f "$WORK/image-loop.stop"
(
	while [[ ! -e $WORK/image-loop.stop ]]; do
		out=$(curl -s -m 3 -w ' %{http_code}' "http://127.0.0.1:$IMG_PORT/index.html" 2>/dev/null) || out=curl-error
		printf '%s\n' "${out//$'\n'/}" >>"$WORK/image-loop.log"
		sleep 0.05
	done
) &
LOOP_PID=$!
sleep 1
req "$CITRA_JAR" POST "/api/apps/$IMG_ID/deploy"
expect 202
sleep 2
wait_app "$CITRA_JAR" "$IMG_ID"
sleep 2
touch "$WORK/image-loop.stop"
wait "$LOOP_PID" || true
LOOP_PID=""
total=$(wc -l <"$WORK/image-loop.log")
bad=$(grep -vcE '^image 1 200$' "$WORK/image-loop.log" || true)
((total > 0 && bad == 0)) || fail "$bad dari $total permintaan gagal saat deploy ulang; contoh: $(grep -vE '^image 1 200$' "$WORK/image-loop.log" | sort | uniq -c | head -n 3 | tr '\n' ';')"
pass "deploy ulang tanpa jeda: $total permintaan, 0 gagal"

# A new version from tag 2.
inspect_image "$REG/image-app:2"
expect 200
digest2=$(jq -r .report.digest <<<"$BODY")
req "$CITRA_JAR" POST "/api/apps/$IMG_ID/versions" "$(jq -nc --arg up "$UP" '{upload_id: $up}')"
expect 201
wait_app "$CITRA_JAR" "$IMG_ID"
[[ $(curl_ok "http://127.0.0.1:$IMG_PORT/index.html") == "image 2" ]] || fail "versi baru tidak berjalan"
pass "versi baru dari image-app:2 ($digest2) menggantikan tag 1"

# Rollback to tag 1 after its image is gone from the server: the digest is pulled again.
req "$CITRA_JAR" GET "/api/apps/$IMG_ID/deployments"
expect 200
did1=$(jq -r '[.[] | select(.image_digest == "'"$digest1"'")] | last | .id' <<<"$BODY")
[[ $did1 =~ ^[0-9]+$ ]] || fail "deployment tag 1 tidak ditemukan: $BODY"
docker rmi -f "$REG/image-app:1" "$REG/image-app@$digest1" >/dev/null 2>&1 || true
if docker image inspect "$REG/image-app@$digest1" >/dev/null 2>&1; then
	fail "image tag 1 masih ada di server, rollback tidak menguji pull ulang"
fi
req "$CITRA_JAR" POST "/api/apps/$IMG_ID/deployments/$did1/rollback"
expect 202
wait_app "$CITRA_JAR" "$IMG_ID"
[[ $(curl_ok "http://127.0.0.1:$IMG_PORT/index.html") == "image 1" ]] || fail "rollback tidak mengembalikan tag 1"
docker image inspect "$REG/image-app@$digest1" >/dev/null 2>&1 || fail "image tag 1 tidak ditarik ulang"
pass "rollback ke tag 1 menarik ulang $digest1 dan app menjawab image 1"

req "$CITRA_JAR" DELETE "/api/apps/$IMG_ID" '{"confirm":"imgapp"}'
expect 200

# ---------------------------------------------------------------------------
scenario "12 image-refused"
inspect_image "ghcr.io/runova-e2e/di-luar-allowlist:1"
expect 400
pass "image di luar allowlist: 400 ($(jq -r .error <<<"$BODY"))"
inspect_image "$REG/image-arm:1"
expect 400
[[ $(jq -r .error <<<"$BODY") == *linux/amd64* ]] || fail "pesan arm64: $BODY"
pass "image arm64 saja ditolak: $(jq -r .error <<<"$BODY")"
# The same without an index: the engine reports no platform for such a manifest.
tar -C "$FIXTURES" -c image-app | docker import --platform linux/arm64 - "$REG/image-arm:plain" >/dev/null || fail "import image-arm gagal"
docker --config "$DOCKER_CFG" push -q "$REG/image-arm:plain" >/dev/null || fail "push image-arm:plain gagal"
docker rmi -f "$REG/image-arm:plain" >/dev/null
inspect_image "$REG/image-arm:plain"
expect 400
[[ $(jq -r .error <<<"$BODY") == *linux/amd64* ]] || fail "pesan arm64 tanpa index: $BODY"
pass "image arm64 tanpa index ditolak: $(jq -r .error <<<"$BODY")"
# The limit counts what the engine reports while it downloads, so the image needs a layer this server
# does not have and that takes longer than one progress tick: 60 MB of random data. docker import
# leaves no build cache behind, so removing the image removes the layer.
mkdir -p "$WORK/image-big"
head -c 60000000 /dev/urandom >"$WORK/image-big/blob"
tar -C "$WORK/image-big" -c blob | docker import --change 'USER 10001' --change 'CMD ["/blob"]' - "$REG/image-big:1" >/dev/null || fail "import image-big gagal"
docker --config "$DOCKER_CFG" push -q "$REG/image-big:1" >/dev/null || fail "push image-big gagal"
docker rmi -f "$REG/image-big:1" >/dev/null
set_image_settings '.image_max_mb = 20'
inspect_image "$REG/image-big:1"
expect 409
[[ $(jq -r .error <<<"$BODY") == *"batas 20 MB"* ]] || fail "pesan batas ukuran: $BODY"
set_image_settings '.image_max_mb = 2048'
inspect_image "$REG/image-big:1"
expect 200
pass "image_max_mb=20 menolak image (409), 2048 menerimanya lagi"

# image-root: fails with the root diagnosis, healthy once the start command is set.
inspect_image "$REG/image-root:1"
expect 200
create_image_app rootapp
ROOT_ID=$APP_ID
ROOT_PORT=$IP_PORT
wait_failed "$ROOT_ID"
title=$(jq -r '(.latest.problem.title // "") + " | " + (.latest.problem.hint // "")' <<<"$BODY")
[[ $title == "Entrypoint image butuh root"* && $title == *"Perintah start"* ]] || fail "diagnosis root: $title"
req "$CITRA_JAR" PATCH "/api/apps/$ROOT_ID" "$(jq -nc '{start_cmd: "sh -c '"'"'echo ok > /tmp/index.html && exec httpd -f -p $PORT -h /tmp'"'"'"}')"
expect 200
req "$CITRA_JAR" POST "/api/apps/$ROOT_ID/deploy"
expect 202
wait_app "$CITRA_JAR" "$ROOT_ID"
[[ $(curl_ok "http://127.0.0.1:$ROOT_PORT/index.html") == ok ]] || fail "image-root tidak menjawab setelah Perintah start diisi"
pass "image-root gagal dengan 'Entrypoint image butuh root', lalu sehat setelah Perintah start diisi"
req "$CITRA_JAR" DELETE "/api/apps/$ROOT_ID" '{"confirm":"rootapp"}'
expect 200

# ---------------------------------------------------------------------------
scenario "13 image-private"
inspect_image "$REG_AUTH/private-app:1"
expect 400
[[ $(jq -r .error <<<"$BODY") == *"login registry"* ]] || fail "pesan tanpa kredensial: $BODY"
req "$CITRA_JAR" POST /api/registry-credentials "$(jq -nc --arg h "$REG_AUTH" --arg u "$REG_USER" '{host: $h, username: $u, token: "token-salah"}')"
expect 201
CRED_ID=$(jq -r .id <<<"$BODY")
[[ $BODY != *token* ]] || fail "respons kredensial memuat token: $BODY"
inspect_image "$REG_AUTH/private-app:1" "$CRED_ID"
expect 400
# Rotating the token fixes the login without touching anything else.
req "$CITRA_JAR" PUT "/api/registry-credentials/$CRED_ID" "$(jq -nc --arg u "$REG_USER" --arg t "$REG_PASSWORD" '{username: $u, token: $t}')"
expect 200
[[ $BODY != *"$REG_PASSWORD"* ]] || fail "respons rotasi memuat token: $BODY"
inspect_image "$REG_AUTH/private-app:1" "$CRED_ID"
expect 200
create_image_app privapp "$(jq -nc --argjson c "$CRED_ID" '{registry_credential_id: $c}')"
PRIV_ID=$APP_ID
PRIV_PORT=$IP_PORT
wait_app "$CITRA_JAR" "$PRIV_ID"
[[ $(curl_ok "http://127.0.0.1:$PRIV_PORT/index.html") == "image private" ]] || fail "app privat tidak menjawab"
req "$CITRA_JAR" DELETE "/api/registry-credentials/$CRED_ID"
expect 409
req "$CITRA_JAR" PATCH "/api/apps/$PRIV_ID" '{"registry_credential_id":null}'
expect 200
req "$CITRA_JAR" DELETE "/api/apps/$PRIV_ID" '{"confirm":"privapp"}'
expect 200
req "$CITRA_JAR" DELETE "/api/registry-credentials/$CRED_ID"
expect 204
if grep -qF -e "$REG_PASSWORD" -e token-salah "$STATE/runova.log"; then
	fail "token registry muncul di log Runova"
fi
req "$ADMIN_JAR" GET "/api/activity/search?q=registry"
expect 200
[[ $BODY != *"$REG_PASSWORD"* && $BODY != *token-salah* ]] || fail "token registry muncul di Aktivitas"
pass "tanpa login ditolak, token salah ditolak, setelah rotasi berhasil; hapus kredensial yang dipakai 409; token tidak ada di respons, log, Aktivitas"
