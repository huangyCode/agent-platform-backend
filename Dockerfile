# 后端单体二进制镜像。前后端分离部署，这里不打包任何前端产物。
FROM golang:1.26.4-alpine AS builder
WORKDIR /app
# 先只拷依赖清单：go.mod / go.sum 没变时这一层直接命中缓存，不用重下依赖
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# -trimpath 去掉构建机的绝对路径，-s -w 去符号表，产物小一半
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM alpine:3.20
# ca-certificates：容器里要发 HTTPS 请求（调外部系统）时没有根证书会直接失败
# tzdata 不装：二进制里已经用 _ "time/tzdata" 内嵌了时区库
RUN apk add --no-cache ca-certificates \
    && adduser -D -H -u 65532 nonroot
WORKDIR /app
COPY --from=builder /out/server ./server

# APP_ENV 必须显式指定，不指定进程直接退出（见 cmd/server/main.go）
ENV APP_ENV=prod \
    APP_ADDR=:8080 \
    GIN_MODE=release

EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/server"]
