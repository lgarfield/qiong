package main

import "github.com/lgarfield/qiong/internal/platform/health"

func main() {
	health.Run("api", "QIONG_API_ADDR", "127.0.0.1:8080")
}
