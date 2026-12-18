package main

import (
	"context"
	"github.com/Wmm-available/bid-monitor/internal/httpapi"
	"github.com/Wmm-available/bid-monitor/internal/store"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, e := store.Open(ctx)
	if e != nil {
		log.Fatal("数据库连接或迁移失败")
	}
	defer db.Close()
	web := os.Getenv("WEB_DIR")
	if web == "" {
		web = "web/dist"
	}
	server := http.Server{Addr: ":8080", Handler: httpapi.Router(db, web), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 90 * time.Second}
	go func() {
		<-ctx.Done()
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(deadline)
	}()
	log.Print("标讯工作台就绪")
	if e = server.ListenAndServe(); e != nil && e != http.ErrServerClosed {
		log.Fatal("HTTP 服务启动失败")
	}
}
