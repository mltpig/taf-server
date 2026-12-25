# Linux 服务器部署

当前部署目录为 `/opt/taf-server`。API 通过宿主机 TCP 8080 转发到容器的 18080。MySQL 8.4、Redis 7.4 只在 Compose 网络内提供服务。MySQL 数据卷为 `taf-server_mysql-data`，Redis 用于临时缓存。

服务器目录中的 `.env` 包含 `TAF_PORT`、`TAF_ORIGINS`、`TAF_DB_PASSWORD`、`MYSQL_ROOT_PASSWORD` 和 `TAF_REDIS_PASSWORD`。文件权限为 600。请单独备份该文件和数据库，更新代码时保留它们。修改已有数据库的密码需要同步修改 MySQL 账号。不要执行 `docker compose down -v`，该命令会删除数据卷。

## 更新现有服务

在本地仓库根目录执行以下命令，生成适用于 Linux x86-64 的压缩包。包中只包含编译后的程序、运行配置、Dockerfile 和 Compose 配置。

```sh
(
  set -eu
  make test
  mkdir -p bin
  stage=$(mktemp -d)
  trap 'rm -rf "$stage"' EXIT
  mkdir "$stage/image"
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$stage/image/taf" ./web
  cp etc/etc.toml deploy/image/Dockerfile "$stage/image/"
  cp deploy/compose.yaml "$stage/"
  COPYFILE_DISABLE=1 tar -czf bin/taf-server.tar.gz -C "$stage" compose.yaml image
)
```

将 `bin/taf-server.tar.gz` 上传到服务器的 `/opt/taf-server/`，然后在服务器上执行以下命令。更新涉及表结构时先备份 MySQL。

```sh
cd /opt/taf-server
tar --no-same-owner -xzf taf-server.tar.gz
docker compose config -q && docker compose up -d --build --wait
docker compose ps
curl -fsS http://127.0.0.1:8080/healthz
```

可用 `docker compose logs --tail 100 api` 查看服务日志。浏览器跨域联调时，把客户端实际来源（协议、主机和端口）加入 `TAF_ORIGINS`，多个来源用英文逗号分隔，再执行 `docker compose up -d --wait`。
