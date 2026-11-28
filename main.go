package main

import (
	"net"
	"os"
	"strings"

	"transfer_service/gatewaylog"
	"transfer_service/middleware"
	_ "transfer_service/routers"

	gctrace "github.com/msys/go-common/trace"

	"github.com/beego/beego/v2/client/orm"
	"github.com/beego/beego/v2/core/logs"
	beego "github.com/beego/beego/v2/server/web"
	beecontext "github.com/beego/beego/v2/server/web/context"
	"github.com/beego/beego/v2/server/web/filter/cors"
	_ "github.com/go-sql-driver/mysql"
)

func main() {
	// Single-format structured logging: new logs and the legacy beego `logs.*`
	// calls both flow through slog (JSON on stdout by default).
	gctrace.Configure(getenv("LOG_LEVEL", "info"), getenv("LOG_FORMAT", "json"))

	// Route legacy beego logs through the slog adapter (no call-site changes).
	logs.Register("slogjson", func() logs.Logger {
		return gatewaylog.NewSlogJSONAdapter("transfer_service")
	})
	if err := logs.SetLogger("slogjson", ""); err != nil {
		logs.Error("failed to install slog log adapter: %v", err)
	}
	logs.SetLevel(logs.LevelDebug) // slog performs the final level filtering

	sqlConn, err := beego.AppConfig.String("sqlconn")
	if err != nil {
		logs.Error("sqlconn config missing: %v", err)
	}
	orm.RegisterDataBase("default", "mysql", sqlConn)

	beego.InsertFilter("*", beego.BeforeRouter, cors.Allow(&cors.Options{
		AllowOrigins:     []string{"http://localhost:3000", "http://localhost:8000", "http://13.40.60.131", "http://13.40.60.131:8001", "http://167.86.115.44:8002", "makufoodsltd.com", "makufoodsltd.net", "https://makufoodsltd.net", "https://www.makufoodsltd.net", "https://www.makufoodsltd.com", "https://makufoodsltd.com", "https://admin.bridgeafrica.group"},
		AllowMethods:     []string{"PUT", "PATCH", "POST", "GET", "DELETE"},
		AllowHeaders:     []string{"Origin", "Content-Type", "X-Requested-With"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
	}))

	// Tracing: the BeforeRouter filter mirrors the validated IDs into the Beego
	// context and sets the response headers on every matched path.
	beego.InsertFilter("*", beego.BeforeRouter, middleware.TraceFilter)

	if beego.BConfig.RunMode == "dev" {
		beego.BConfig.WebConfig.DirectoryIndex = true
		beego.BConfig.WebConfig.StaticDir["/swagger"] = "swagger"
	}

	// orm.Debug is off by default and refused in production: its output contains
	// raw SQL parameters (account numbers).
	enableDebug := os.Getenv("ORM_DEBUG") == "true"
	if !enableDebug {
		if v, err := beego.AppConfig.Bool("ormDebug"); err == nil {
			enableDebug = v
		}
	}
	if enableDebug {
		if beego.BConfig.RunMode == beego.PROD {
			logs.Error("orm.Debug requested but refused: not allowed in production (SQL parameters include account numbers)")
		} else {
			orm.Debug = true
		}
	}

	// The tracing middleware owns panic recovery and the single access log line.
	// Disable Beego's built-in recovery/access log so we do not double-handle.
	beego.BConfig.RecoverPanic = false
	beego.BConfig.Log.AccessLogs = false

	// RecoverFunc override: do not log or render here. Re-panic so the outer
	// middleware recovers, logs the structured panic (stack only server-side),
	// and writes the standard 500 envelope. ErrAbort (StopRun) passes through.
	beego.BConfig.RecoverFunc = func(ctx *beecontext.Context, cfg *beego.Config) {
		if r := recover(); r != nil {
			if r == beego.ErrAbort {
				return
			}
			panic(r)
		}
	}

	cfg := middleware.Config{
		ServiceName:   "transfer_service",
		TrustedProxies: parseCIDRs(os.Getenv("TRUSTED_PROXIES")),
		LogFormat:     getenv("LOG_FORMAT", "json"),
	}

	// Outer wrapper: RunWithMiddleWares wraps the Beego handler with the tracing
	// middleware before the server starts.
	beego.RunWithMiddleWares("", middleware.Middleware(beego.BeeApp.Handlers, cfg))
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// parseCIDRs parses a comma-separated list of IPs/CIDRs into trusted proxy ranges.
// An empty string yields an empty slice (directly internet-facing behavior).
func parseCIDRs(s string) []net.IPNet {
	var out []net.IPNet
	if s == "" {
		return out
	}
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		var ipnet *net.IPNet
		if strings.Contains(p, "/") {
			_, n, err := net.ParseCIDR(p)
			if err != nil {
				continue
			}
			ipnet = n
		} else {
			ip := net.ParseIP(p)
			if ip == nil {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil {
				ipnet = &net.IPNet{IP: ip4, Mask: net.CIDRMask(32, 32)}
			} else {
				ipnet = &net.IPNet{IP: ip, Mask: net.CIDRMask(128, 128)}
			}
		}
		out = append(out, *ipnet)
	}
	return out
}
