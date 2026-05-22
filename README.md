# my-finace-app-backend

私人投资资产管理系统后端，基于 Go + Gin + Gorm。

## 本地启动

```bash
go mod tidy
go run ./cmd/server
```

默认连接本地 Docker MySQL：

```text
myfinance:myfinance_dev@tcp(127.0.0.1:3306)/my_finance_app
```

如果本地还没有 MySQL 容器：

```bash
docker run --name my-finance-app-mysql \
  -e MYSQL_ROOT_PASSWORD=myfinance_root \
  -e MYSQL_DATABASE=my_finance_app \
  -e MYSQL_USER=myfinance \
  -e MYSQL_PASSWORD=myfinance_dev \
  -p 3306:3306 \
  -d mysql:8.4 \
  --character-set-server=utf8mb4 \
  --collation-server=utf8mb4_0900_ai_ci
```

查看中文 seed 数据时建议指定客户端字符集：

```bash
docker exec my-finance-app-mysql mysql --default-character-set=utf8mb4 \
  -umyfinance -pmyfinance_dev -D my_finance_app
```

健康检查：

```bash
curl http://127.0.0.1:8080/api/v1/health
```
