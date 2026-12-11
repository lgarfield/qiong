package main

import "github.com/lgarfield/qiong/internal/platform/health"

func main() {
	health.Run("worker", "QIONG_WORKER_ADDR", "127.0.0.1:8081")
}
