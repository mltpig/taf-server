# Linux 服务器部署

当前部署目录为 `/opt/taf-server`。浏览器访问 `http://服务器IP:8080/`，Nginx 提供 Web Mobile 文件，将 `/api/v1/`（含聊天 WebSocket）与 `/healthz` 转发到内部 API 的 18080 端口。MySQL 8.4 与 Redis 7.4 仅在 Compose 网络内提供服务。MySQL 使用 `taf-server_mysql-data` 卷。Redis 用于临时缓存。

服务器目录的 `.env` 权限为 600，保存 `TAF_PORT`、`TAF_ORIGINS`、`TAF_DB_PASSWORD`、`MYSQL_ROOT_PASSWORD` 和 `TAF_REDIS_PASSWORD`。浏览器来源应包含协议、主机和端口，不带路径，多个来源用英文逗号分隔。默认监听所有 IPv4 地址，仅本机预览时可设置 `TAF_BIND=127.0.0.1`。账号名即可登录，请勿公开自己的账号。HTTP 会明文传输账号及会话，正式对外运营前应启用 HTTPS 并加强身份验证。

## 在 Mac 打包

在服务端仓库根目录执行，假设客户端仓库位于 `../ta`。先检查两端测试结果（含 `make integration`）。构建需要 Go、Node.js、客户端依赖和 Cocos Creator 2.4.6。Go 程序内置时区库，周常结算可在精简镜像中加载上海时区。

```sh
(
  set -eu
  make test
  go vet ./...
  (cd ../ta && npm test)
  mkdir -p bin
  stage=$(mktemp -d)
  trap 'rm -rf "$stage"' EXIT
  stage=$(cd "$stage" && pwd -P)
  python3 -m venv "$stage/web-tools"
  "$stage/web-tools/bin/python" -m pip install -r ../ta/scripts/web-requirements.txt
  PYTHON="$stage/web-tools/bin/python" sh ../ta/scripts/build-online.sh "$stage"
  npm install --no-audit --no-fund --prefix "$stage/tools" sharp@0.35.5
  NODE_PATH="$stage/tools/node_modules" node deploy/web-textures.cjs "$stage/web-mobile"
  mkdir "$stage/image"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$stage/image/taf" ./web
  cp etc/etc.toml deploy/image/Dockerfile "$stage/image/"
  cp deploy/compose.yaml deploy/nginx.conf "$stage/"
  COPYFILE_DISABLE=1 tar --no-xattrs -czf bin/taf-server.tar.gz -C "$stage" compose.yaml image nginx.conf web-mobile
  shasum -a 256 bin/taf-server.tar.gz
)
```

Web 构建时使用 Node.js 22.12+，在全新的导出目录为大于 100 KiB 的 PNG 生成 WebP 副本。保留原图和分辨率，使用有损颜色压缩及无损透明通道。Nginx 根据浏览器能力选择文件，副本不存在时返回原图。不要把旧版本的 WebP 文件留在新目录中。调试深渊加载时检查两段进度、实际出招和图片响应的 Content-Type。

Creator 为资源路径加上内容版本号。入口 HTML 和无版本文件每次校验，带版本的文件可缓存一年。保留构建生成的 `.gz`、`.woff2` 及对应原文件，使用支持 `gzip_static` 的 Nginx。发布时先上线所有新资源，最后切换入口，保留上一版资源供已打开的页面使用。验证时分别用全新浏览器和普通刷新检查，确认登录框可用、版本化脚本命中缓存、关卡表在进入战场时可用。

## 更新已有部署

上传压缩包至服务器的 `/opt/taf-server/` 并核对 SHA-256。先备份数据库和旧版本。更新保留原有 `.env` 和数据卷，禁止对线上项目执行 `docker compose down -v` 或开发清档。已有数据库修改密码需要同步更新 MySQL 账号。

```bash
set -eo pipefail
cd /opt/taf-server
sha256sum taf-server.tar.gz
umask 077
backup="backups/$(date -u +%Y%m%d-%H%M%S)"
mkdir -p "$backup"
cp -a .env compose.yaml image "$backup/"
docker compose exec -T mysql sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" exec mysqldump -uroot --single-transaction --no-tablespaces --set-gtid-purged=OFF --routines --events --triggers taf' | gzip > "$backup/taf.sql.gz"
gzip -t "$backup/taf.sql.gz"
stage=$(mktemp -d ./release.XXXXXXXX)
tar --no-same-owner -xzf taf-server.tar.gz -C "$stage"
test -s "$stage/web-mobile/index.html"
chmod -R a+rX "$stage/web-mobile"
docker compose --env-file .env -f "$stage/compose.yaml" config -q
for path in web-mobile nginx.conf; do
  if [ -e "$path" ]; then mv "$path" "$backup/"; fi
done
cp -a "$stage/image/." image/
mv "$stage/compose.yaml" "$stage/web-mobile" "$stage/nginx.conf" .
docker compose up -d --build --wait --wait-timeout 180 --force-recreate --no-deps api web
docker compose ps
curl -fsS http://127.0.0.1:8080/healthz
curl -fsSI http://127.0.0.1:8080/
```

更换静态目录后需重建 web 容器以刷新挂载。用浏览器核验登录界面和 API 来源。若更新失败，查看 `docker compose logs --tail 100 api web`，恢复备份中的程序、配置和原有静态目录后重建对应容器。回退程序时保留当前数据库，避免覆盖上线后的新进度。
