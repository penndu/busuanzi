package webutil

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/soxft/busuanzi/app/middleware"
	"github.com/soxft/busuanzi/config"
	"github.com/spf13/viper"
)

func Init() {
	if viper.GetBool("web.debug") == false {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	trustedProxies := strings.Split(viper.GetString("web.trustedProxies"), ",")
	if viper.GetString("web.trustedProxies") == "" {
		trustedProxies = nil
	}
	if err := r.SetTrustedProxies(trustedProxies); err != nil {
		log.Fatalf("[ERROR] invalid Web.TrustedProxies: %v", err)
	}

	// middleware
	if viper.GetBool("web.log") {
		r.Use(gin.LoggerWithFormatter(func(param gin.LogFormatterParams) string {
			referer := "N/A"
			if refererURL, err := url.Parse(param.Request.Referer()); err == nil && refererURL.Host != "" {
				referer = refererURL.Host
			}

			// Keep routine health checks out of application logs.
			if param.Request.URL.Path == "/ping" || param.Request.URL.Path == "/readyz" || param.Method == "OPTIONS" {
				return ""
			}

			return fmt.Sprintf("[GIN] %v | %d | %13v | %20s | %40s | %-6s \"%s\"\n",
				param.TimeStamp.Format("2006/01/02 - 15:04:05"),
				param.StatusCode,
				param.Latency,
				referer,
				param.ClientIP,
				param.Method,
				param.Path,
			)
		}))
	}
	r.Use(gin.Recovery())
	r.Use(middleware.Security())
	r.Use(middleware.Cors())
	r.LoadHTMLFiles(config.DistPath + "/index.html")

	// routers
	initRoute(r)

	// start server with explicit timeouts and graceful shutdown.
	log.SetOutput(os.Stdout)
	address := viper.GetString("web.address")
	server := &http.Server{
		Addr:              address,
		Handler:           r,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Println("[INFO] server running on", address)
		errCh <- server.ListenAndServe()
	}()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(signals)

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[ERROR] web 服务启动失败: %s", err)
		}
	case sig := <-signals:
		log.Printf("[INFO] received %s, shutting down", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("[ERROR] graceful shutdown failed: %v", err)
		}
	}
}
