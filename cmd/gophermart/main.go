package main

import (
	"diploma-1/internal/auth"
	"diploma-1/internal/handlers"
	"diploma-1/pkg/config"
	"diploma-1/pkg/db"
	"diploma-1/pkg/logger"
	"diploma-1/pkg/logger/message"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
)

func waitForShutdown() {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	fmt.Println("Gracefully shutting down...")

	// Shutdown PG
	conn, err := db.SqlInstance()
	if conn == nil || err != nil {
		logger.Log.Error(&message.LogMessage{Message: "Error closing database"})
	} else {
		conn.CloseSqlInstance()
	}
}

func addrFromBaseURL(raw, fallback string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fallback // например ":8080"
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return net.JoinHostPort(host, port)
}

func main() {

	// Init Config
	config.InitConfig()

	// Init logger
	_ = logger.New("info")

	// Init Postgres
	instance, err := db.SqlInstance()
	if err != nil {
		fmt.Println("DB prepare issues", err)
	} else {
		db.PrepareDB(instance)
	}

	// Gracefully shutting down
	go waitForShutdown()

	// Start app
	gin.SetMode(gin.ReleaseMode)
	rout := gin.New()
	rout.Use(gin.Recovery())
	rout.Use(auth.MiddlewareAuth())
	rout.GET("health", handlers.GetHealthCheck)

	rout.GET("/api/user/orders", handlers.GetOrders)
	rout.GET("/api/user/balance", handlers.GetBalance)
	rout.GET("/api/user/withdrawals", handlers.GetWithdrawals)
	rout.GET("/api/orders/:number", handlers.GetAccrualByNumber)

	rout.POST("/api/user/register", handlers.PostRegister)
	rout.POST("/api/user/login", handlers.PostLogin)
	rout.POST("/api/user/orders", handlers.PostOrders)
	rout.POST("/api/user/balance/withdraw", handlers.PostWithdraw)

	addr := addrFromBaseURL(config.AppConfig.BaseURL, config.AppConfig.ServerAddr)
	Srv := &http.Server{
		Addr:    addr,
		Handler: rout,
	}
	if err := Srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
