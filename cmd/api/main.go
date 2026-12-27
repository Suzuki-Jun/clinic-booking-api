package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	appsession "clinic-booking-api/internal/application/session"
	appticket "clinic-booking-api/internal/application/ticket"
	"clinic-booking-api/internal/config"
	domainticket "clinic-booking-api/internal/domain/ticket"
	infraauth "clinic-booking-api/internal/infrastructure/auth"
	"clinic-booking-api/internal/infrastructure/clock"
	"clinic-booking-api/internal/infrastructure/postgres"
	presentationhttp "clinic-booking-api/internal/presentation/http"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("設定の読み込みに失敗しました: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	dbCtx, cancelDB := context.WithTimeout(ctx, 10*time.Second)
	pool, err := postgres.NewPool(dbCtx, cfg.DatabaseURL)
	cancelDB()
	if err != nil {
		log.Fatalf("PostgreSQL の初期化に失敗しました: %v", err)
	}
	defer pool.Close()

	authCtx, cancelAuth := context.WithTimeout(ctx, 10*time.Second)
	tokenVerifier, err := infraauth.NewFirebaseVerifier(authCtx, cfg.FirebaseProjectID)
	cancelAuth()
	if err != nil {
		log.Fatalf("Firebase Auth の初期化に失敗しました: %v", err)
	}

	// DI: infrastructure -> application -> presentation
	ticketRepo := postgres.NewTicketRepository(pool)
	sessionRepo := postgres.NewSessionRepository(pool)
	txManager := postgres.NewTxManager(pool)
	jstClock := clock.NewJSTClock()
	patientIDValidator := domainticket.DefaultPatientIDValidator()

	ticketUseCase := appticket.NewUseCase(ticketRepo, sessionRepo, txManager, jstClock, patientIDValidator)
	sessionUseCase := appsession.NewUseCase(sessionRepo, txManager, jstClock)
	ticketHandler := presentationhttp.NewTicketHandler(ticketUseCase)
	sessionHandler := presentationhttp.NewSessionHandler(sessionUseCase)
	router := presentationhttp.NewRouter(ticketHandler, sessionHandler, tokenVerifier)

	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("clinic-booking-api listening on %s", cfg.Addr())
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTPサーバの起動に失敗しました: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("シャットダウンを開始します...")

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("グレースフルシャットダウンに失敗しました: %v", err)
	}
	log.Println("正常に終了しました")
}
