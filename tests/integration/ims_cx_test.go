// +build ignore

// Integration test for IMS Cx mode against freeDiameter.
// This test requires a running freeDiameter instance (via docker-compose).
// Run with: go run tests/integration/ims_cx_test.go
package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/org/sigma/internal/hlr"
	"github.com/org/sigma/internal/storage"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
	"github.com/org/sigma/pkg/sigma-core/diameter/cx"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
)

func main() {
	zerolog.SetGlobalLevel(zerolog.InfoLevel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Configuration for sigma-hlr in IMS mode
	redisAddr := getEnv("REDIS_ADDR", "localhost:6379")
	listenAddr := getEnv("HLR_LISTEN", "0.0.0.0:3870")
	originHost := getEnv("HLR_HOST", "sigma-hlr.example.com")
	originRealm := getEnv("HLR_REALM", "example.com")

	// Create in-memory subscriber store with test data
	subs := storage.NewMemorySubscribers(1000)
	testIMSI := "001010000000001"
	if err := subs.Create(ctx, &storage.Subscriber{
		IMSI:       testIMSI,
		MSISDN:     "15551234567",
		AuthKey:    []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff},
		OPc:        []byte{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff},
		AuthVector: "EUTRAN",
		Status:     "active",
	}); err != nil {
		log.Fatalf("create subscriber: %v", err)
	}

	redisClient := redis.NewClient(&redis.Options{Addr: redisAddr})
	defer redisClient.Close()

	// Create HLR service
	recorder := storage.NewMemoryCDRs(1000)
	service := hlr.NewService(subs, []byte("sigma-lab-auth-secret"), recorder, nil)

	// Create Diameter config with IMS mode
	diameterCfg := &base.Config{
		LocalHost:  originHost,
		LocalRealm: originRealm,
		ListenAddr: listenAddr,
		WatchdogInterval: 30 * time.Second,
	}

	// Create Cx handler with IMS mode enabled
	cxAdapter := hlr.NewCxAdapter(service, originHost, originRealm, true) // imsMode = true

	server, err := base.NewPeer(nil, diameterCfg)
	if err != nil {
		log.Fatalf("create peer: %v", err)
	}

	// Start HLR Diameter server
	handler := cx.NewHandler(server, cxAdapter)
	go func() {
		if err := server.Start(ctx); err != nil {
			log.Printf("HLR server error: %v", err)
		}
	}()

	// Wait for server to start
	time.Sleep(1 * time.Second)
	log.Printf("HLR (IMS mode) listening on %s", listenAddr)

	// Now act as MME and connect to HLR
	mmePeer := connectAsMME(ctx, "mme.example.com", "example.com", listenAddr)
	if mmePeer == nil {
		log.Fatal("failed to connect as MME")
	}
	defer mmePeer.Stop()

	// Send MAR and verify SIP-Auth-Data-Item response
	if err := testIMSAuth(mmePeer, testIMSI); err != nil {
		log.Fatalf("IMS auth test failed: %v", err)
	}

	log.Println("✓ IMS Cx integration test PASSED")

	// Keep running until signal
	<-ctx.Done()
	log.Println("Shutting down...")
}

func connectAsMME(ctx context.Context, host, realm, targetAddr string) *base.Peer {
	cfg := &base.Config{
		LocalHost:  host,
		LocalRealm: realm,
	}

	peer, err := base.Dial(ctx, targetAddr, cfg)
	if err != nil {
		log.Printf("dial HLR: %v", err)
		return nil
	}

	// Wait for CER/CEA exchange to complete
	select {
	case <-peer.Done():
		log.Printf("connection closed: %v", peer.ctx.Err())
		return nil
	case <-time.After(5 * time.Second):
	}

	if peer.State() != base.PeerStateOpen {
		log.Printf("peer not open: %s", peer.State())
		return nil
	}

	log.Printf("MME connected to HLR at %s", targetAddr)
	return peer
}

func testIMSAuth(peer *base.Peer, imsi string) error {
	// Send MAR (Multimedia-Auth-Request, cmd 303)
	mar := &cx.AAR{
		SessionID:        fmt.Sprintf("mar-%d;%s", time.Now().UnixNano(), "mme.example.com"),
		OriginHost:       "mme.example.com",
		OriginRealm:      "example.com",
		DestinationRealm: "example.com",
		DestinationHost:  "sigma-hlr.example.com",
		UserName:         fmt.Sprintf("imsi-%s", imsi),
		AuthRequestType:  cx.AuthRequestTypeAuthorizeAuthenticate,
		AuthSessionState: cx.AuthSessionStateStateMaintained,
		NumberOfVectors:  1,
	}

	avps, err := mar.Encode()
	if err != nil {
		return fmt.Errorf("encode MAR: %w", err)
	}

	msg := peer.NewRequest(cx.CmdCodeAAR, cx.AppID)
	msg.AVPs = avps

	log.Printf("Sending MAR for %s", imsi)

	answer, err := peer.SendRequest(msg, 10*time.Second)
	if err != nil {
		return fmt.Errorf("send MAR: %w", err)
	}

	if answer == nil {
		return fmt.Errorf("no answer received")
	}

	log.Printf("Received MAA: ResultCode=%d", answer.CommandCode)

	// Decode MAA
	maa, err := cx.DecodeAAA(answer.AVPs)
	if err != nil {
		return fmt.Errorf("decode MAA: %w", err)
	}

	if maa.ResultCode != cx.ResultCodeSuccess {
		return fmt.Errorf("auth failed: result=%d, error=%s", maa.ResultCode, maa.ErrorMessage)
	}

	// Verify SIP-Auth-Data-Item is present (IMS mode)
	if maa.SIPAuthDataItem == nil {
		return fmt.Errorf("expected SIP-Auth-Data-Item (IMS mode), got nil")
	}

	item := maa.SIPAuthDataItem
	log.Printf("SIP-Auth-Data-Item:")
	log.Printf("  ItemNumber: %d", item.ItemNumber)
	log.Printf("  SIPAuthenticationScheme: %s", item.SIPAuthenticationScheme)
	log.Printf("  SIPServerName: %s", item.SIPServerName)

	if item.SIPAuthenticationScheme != "EAP-AKA" {
		return fmt.Errorf("expected EAP-AKA, got %s", item.SIPAuthenticationScheme)
	}

	// Verify embedded AuthenticationInfo with EUTRAN vectors
	if item.AuthenticationInfo == nil || len(item.AuthenticationInfo.EUTRAN) == 0 {
		return fmt.Errorf("missing embedded AuthenticationInfo/EUTRAN vectors")
	}

	vec := item.AuthenticationInfo.EUTRAN[0]
	log.Printf("  EUTRAN Vector #%d:", vec.ItemNumber)
	log.Printf("    RAND: %d bytes", len(vec.RAND))
	log.Printf("    XRES: %d bytes", len(vec.XRES))
	log.Printf("    AUTN: %d bytes", len(vec.AUTN))
	log.Printf("    KASME: %d bytes", len(vec.KASME))

	if len(vec.RAND) != 16 || len(vec.AUTN) != 16 || len(vec.KASME) != 32 {
		return fmt.Errorf("invalid vector lengths")
	}

	return nil
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}