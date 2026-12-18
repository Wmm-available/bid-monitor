package main

import (
	"context"
	"github.com/Wmm-available/bid-monitor/internal/store"
	"github.com/Wmm-available/bid-monitor/internal/workflow"
	"log"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, e := store.Open(ctx)
	if e != nil {
		log.Fatal("数据库连接或迁移失败")
	}
	defer db.Close()
	log.Print("标讯任务服务就绪")
	workflow.Serve(ctx, db)
}
