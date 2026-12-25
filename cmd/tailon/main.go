package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/fulldump/goconfig"

	"github.com/fulldump/tailon/api"
	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/queue"
)

var VERSION = "dev"

type Config struct {
	HttpAddr   string `usage:"Service address"`
	Statics    string `usage:"statics directory or http address"`
	DataDir    string `usage:"directory where queues are saved"`
	SyncWrites bool   `usage:"wait for the disk on each write, ack and nack (slower): otherwise a power failure loses the last second"`
	Version    bool   `usage:"Show version and exit"`
}

func main() {

	c := &Config{
		HttpAddr: ":8080",
		DataDir:  "data",
	}
	goconfig.Read(c)

	if c.Version {
		fmt.Println(VERSION)
		os.Exit(0)
	}

	verifier, err := holaidentity.NewVerifierFromEnv()
	if err != nil {
		log.Fatalln("ERROR: identity verifier:", err)
	}
	if !verifier.HasKeys() && !verifier.AllowLegacy {
		// Migration default (temporary): behave like the old trust in
		// Glue's unsigned X-Glue-Authentication header. Only safe while the
		// service is reachable exclusively through Glue.
		log.Println("WARNING: no HOLA_IDENTITY_KEYS / HOLA_IDENTITY_KEYS_URL configured: accepting unsigned legacy X-Glue-Authentication identities. Configure Glue's public keys to verify signed X-Hola-Identity tokens.")
		verifier.AllowLegacy = true
	}

	queueService, err := queue.NewDiskService(c.DataDir, c.SyncWrites)
	if err != nil {
		log.Fatalln("ERROR: queues:", err)
	}

	b := api.Build(VERSION, c.Statics, queueService)

	b.WithInterceptors(
		api.AccessLog(log.Default()),
		api.RecoverFromPanic,
		api.PrettyErrorInterceptor,
	)

	s := &http.Server{
		Addr: c.HttpAddr,
		// /v1/admin/resources (platform admins) is served ahead of the
		// box API, whose /v1 requires a tenant project
		Handler: verifier.Middleware(api.WithAdminResources(b, queueService)),
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-signals
		signal.Stop(signals) // another one ends it at once
		s.Close()
	}()

	fmt.Println("Server listening on", s.Addr)
	serveErr := s.ListenAndServe()
	if err := queueService.Close(); err != nil {
		log.Println("ERROR:", err)
	}
	if serveErr != http.ErrServerClosed {
		log.Fatalln("ERROR:", serveErr)
	}
}
