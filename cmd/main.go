package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	gojson "github.com/goccy/go-json"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/compress"
	"github.com/sirini/goapi/internal/changes"
	"github.com/sirini/goapi/internal/configs"
	"github.com/sirini/goapi/internal/gnuboard"
	"github.com/sirini/goapi/internal/handlers"
	"github.com/sirini/goapi/internal/importer"
	"github.com/sirini/goapi/internal/middlewares"
	"github.com/sirini/goapi/internal/repositories"
	"github.com/sirini/goapi/internal/rhymix"
	"github.com/sirini/goapi/internal/routers"
	"github.com/sirini/goapi/internal/securitylog"
	"github.com/sirini/goapi/internal/services"
	"github.com/sirini/goapi/internal/wordpress"
	"github.com/sirini/goapi/pkg/models"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "install" {
		installDatabase()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "import-gnuboard5" {
		importSite(gnuboard.Run, os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "import-rhymix" {
		importSite(rhymix.Run, os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "import-wordpress" {
		importSite(wordpress.Run, os.Args[2:])
		return
	}

	if isInstalled := configs.Install(); !isInstalled {
		log.Fatalln("💣 Failed to install NUBO, the database connection details you provided may be incorrect ",
			"or you may not have the necessary permissions to create a new .env file. ",
			"Please leave a support request on the [nubohub.org] website!")
	}

	if err := configs.LoadConfig(); err != nil {
		log.Fatal(err)
	}
	if secret := strings.TrimSpace(configs.Env.JWTSecretKey); secret == "" || secret == "#jwtsecret#" {
		log.Fatal("JWT_SECRET_KEY must be set to a long random value; an empty key lets anyone forge an administrator session")
	} else if len(secret) < 16 {
		log.Println("⚠️ JWT_SECRET_KEY is shorter than 16 characters; replace it with a long random value")
	}
	db := models.Connect(&configs.Env)
	defer db.Close()
	if len(os.Args) > 1 && os.Args[1] == "update" {
		configs.Update(db, configs.Env.Prefix)
	}

	repo := repositories.NewRepository(db)
	saveHits := repositories.StartHitBuffer(db)
	defer saveHits()
	service := services.NewService(repo)
	handler := handlers.NewHandler(service, db)

	sizeLimit := configs.GetFileSizeLimit()
	app := fiber.New(fiber.Config{
		BodyLimit:    sizeLimit,
		JSONEncoder:  gojson.Marshal,
		JSONDecoder:  gojson.Unmarshal,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 130 * time.Second,
		IdleTimeout:  60 * time.Second,
	})
	app.Use(compress.New(compress.Config{
		Level: compress.LevelBestSpeed,
	}))

	days, parseErr := strconv.Atoi(configs.Env.SecurityLogDays)
	if parseErr != nil || days < 1 || days > 90 {
		log.Fatal("invalid NUBO_SECURITY_LOG_DAYS (1-90)")
	}
	maskedIP, parseErr := strconv.ParseBool(configs.Env.SecurityLogMaskedIP)
	if parseErr != nil {
		log.Fatal("invalid NUBO_SECURITY_LOG_MASKED_IP")
	}
	if err := securitylog.ValidatePrivateDirectory(configs.Env.SecurityLogDir, configs.Env.UploadDir); err != nil {
		log.Fatal("security log directory must be private and outside uploads")
	}
	var logErr error
	securitylog.Default, logErr = securitylog.New(configs.Env.SecurityLogDir, days, 10*1024*1024, maskedIP)
	if logErr != nil {
		log.Fatal("cannot initialize private security log directory")
	}
	securitylog.Audit, logErr = securitylog.NewAudit(filepath.Join(configs.Env.SecurityLogDir, "audit"), 0)
	if logErr != nil {
		log.Fatal("cannot initialize private administrator audit journal")
	}
	if err := securitylog.ValidatePrivateDirectory(filepath.Join(configs.Env.SecurityLogDir, "visits"), configs.Env.UploadDir); err != nil {
		log.Fatal("visitor log directory must be private and outside uploads")
	}
	securitylog.Visits, logErr = securitylog.NewVisits(filepath.Join(configs.Env.SecurityLogDir, "visits"))
	if logErr != nil {
		log.Fatal("cannot initialize visitor logs")
	}
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			if err := securitylog.Default.Prune(); err != nil {
				log.Print("security log expiry cleanup failed")
			}
		}
	}()
	go services.RunReminders(service.FollowUp)
	go services.RunPublishing(service.Publish)
	go services.RunTrashCleanup(service.Manage)
	go services.PrepareMediumPhotos(db)
	go services.RunSuppressionSync(service.Consent)
	app.Use(securitylog.Middleware)

	log.Printf("⚙️ Goapi base: %s\n", configs.Env.GoapiBase)
	log.Printf("⚙️ Domain: %s\n", configs.Env.Domain)
	log.Printf("⚙️ Title: %s\n", configs.Env.Title)
	log.Printf("⚙️ Listen: %s:%s\n", configs.Env.GoHost, configs.Env.GoPort)
	log.Printf("⚙️ Max body size: %d bytes", sizeLimit)

	goapi := app.Group(fmt.Sprintf("/%s", configs.Env.GoapiBase))
	goapi.Use(handler.IpBlock.Guard)
	goapi.Use(middlewares.CountContentChanges)
	// 설정을 바꾸는 요청이 모두 위 미들웨어를 거치므로 메모리에 두고 쓸 수 있다.
	changes.EnableSettings()
	routers.RegisterRouters(goapi, handler)

	address := net.JoinHostPort(configs.Env.GoHost, configs.Env.GoPort)
	log.Printf("🚀 GOAPI for NUBO %v is running on %v\n", configs.Env.Version, address)

	shutdownCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	go func() {
		<-shutdownCtx.Done()
		log.Println("🛑 Shutting down GOAPI gracefully...")
		if err := app.ShutdownWithTimeout(10 * time.Second); err != nil {
			log.Printf("⚠️ Graceful shutdown error: %v\n", err)
		}
	}()

	if err := app.Listen(address); err != nil {
		log.Printf("❌ Failed to start the goapi for NUBO: %v\n", err)
	}
}

// 외부 환경 파일을 기준으로 DB와 기본 데이터를 재실행 가능하게 준비한다.
func installDatabase() {
	if err := configs.LoadConfig(); err != nil {
		log.Fatal(err)
	}
	db, err := openInstallDatabase()
	if err != nil {
		log.Fatalf("Failed to prepare database connection: %v", err)
	}
	defer db.Close()
	admin := configs.AdminInfo{Id: configs.Env.AdminID, Pw: configs.Env.AdminPW}
	if err := configs.BootstrapDatabase(db, configs.Env.Prefix, admin); err != nil {
		log.Fatalf("Failed to install database: %v", err)
	}
	// 그림을 저장하지 못해도 DB 준비는 끝났으므로 알리기만 한다. 다음 install에서 다시 시도한다.
	if err := services.InstallBuiltInStickers(repositories.NewRepository(db).Sticker); err != nil {
		log.Printf("⚠️ Built-in stickers were not added: %v", err)
	}
	log.Println("✅ Database installation completed")
}

// 다른 프로그램으로 만든 사이트를 새로 설치한 NUBO로 옮긴다(베타).
func importSite(run func([]string, func() (*sql.DB, error), string) error, args []string) {
	if err := configs.LoadConfig(); err != nil {
		log.Fatal(err)
	}
	if err := run(args, func() (*sql.DB, error) { return models.Open(&configs.Env, true) }, configs.Env.Prefix); err != nil {
		if !errors.Is(err, importer.ErrReported) {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}

// 기존 DB에는 그대로 연결하고, 없을 때만 서버 연결로 생성한 뒤 다시 연다.
func openInstallDatabase() (*sql.DB, error) {
	db, err := models.Open(&configs.Env, true)
	if err == nil {
		return db, nil
	}
	serverDB, serverErr := models.Open(&configs.Env, false)
	if serverErr != nil {
		return nil, serverErr
	}
	defer serverDB.Close()
	if createErr := configs.EnsureDatabase(serverDB, configs.Env.DBName); createErr != nil {
		return nil, createErr
	}
	return models.Open(&configs.Env, true)
}
