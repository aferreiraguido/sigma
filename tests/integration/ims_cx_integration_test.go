// Package integration provides integration tests against freeDiameter.
// This test requires a running freeDiameter instance and Redis.
// Run with: go test -tags=integration ./tests/integration/...
// +build integration

package integration

import (
	"context"
	"fmt"
	"log"
	"os"
	"testing"
	"time"

	"github.com/org/sigma/internal/cdr"
	"github.com/org/sigma/internal/hlr"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
	"github.com/org/sigma/pkg/sigma-core/diameter/cx"
	"github.com/redis/go-redis/v9"
)

// TestIMSModeAgainstFreeDiameter tests the MME -> SIGMA HLR (IMS mode) flow
// against a running freeDiameter instance.
// Requires:
//   - freeDiameter running on localhost:3868 (via docker-compose up freediameter)
//   - Redis running on localhost:6379
func TestIMSModeAgainstFreeDiameter(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Configuration
	redisAddr := getEnv("REDIS_ADDR", "localhost:6379")
	hlrListenAddr := getEnv("HLR_LISTEN", "0.0.0.0:3870")
	originHost := getEnv("HLR_HOST", "sigma-hlr.example.com")
	originRealm := getEnv("HLR_REALM", "example.com")
	freeDiameterAddr := getEnv("FREEDIAMETER_ADDR", "localhost:3868")

	// Create in-memory subscriber store with test data
	subs := storage.NewMemorySubscribers()
	testIMSI := "001010000000001"
	if err := subs.Create(ctx, &proto.Subscriber{
		IMSI:   testIMSI,
		MSISDN: "15551234567",
		Status: "active",
	}); err != nil {
		t.Fatalf("create subscriber: %v", err)
	}

	redisClient := redis.NewClient(&redis.Options{Addr: redisAddr})
	defer redisClient.Close()

	// Create HLR service
	cdrStore := storage.NewMemoryCDRs(1000)
	recorder := cdr.NewRecorder(cdrStore)
	service := hlr.NewService(subs, []byte("sigma-lab-auth-secret"), recorder, nil)

	// Create Diameter config with IMS mode
	diameterCfg := &base.Config{
		LocalHost:        originHost,
		LocalRealm:       originRealm,
		ListenAddr:       hlrListenAddr,
		WatchdogInterval: 30 * time.Second,
	}

	// Create Cx handler with IMS mode enabled
	cxAdapter := hlr.NewCxAdapter(service, originHost, originRealm, true) // imsMode = true
	cxHandler := cx.NewHandler(nil, cxAdapter)

	server, err := base.Listen(diameterCfg)
	if err != nil {
		t.Fatalf("create listener: %v", err)
	}
	defer server.Close()

	// Start accepting connections in background
	go func() {
		for {
			peer, err := server.Accept()
			if err != nil {
				return
			}
			go handlePeer(ctx, peer, cxHandler)
		}
	}()

	// Wait for server to start
	time.Sleep(500 * time.Millisecond)
	log.Printf("HLR (IMS mode) listening on %s", hlrListenAddr)

	// Connect to freeDiameter as MME
	mmePeer, err := base.Dial(ctx, freeDiameterAddr, &base.Config{
		LocalHost:  "mme.example.com",
		LocalRealm: "example.com",
	})
	if err != nil {
		t.Fatalf("dial freeDiameter: %v", err)
	}
	defer mmePeer.Stop()

	// Wait for CER/CEA
	select {
	case <-mmePeer.Done():
		t.Fatal("connection closed")
	case <-time.After(5 * time.Second):
	}
	if mmePeer.State() != base.PeerStateOpen {
		t.Fatalf("peer not open: %v", mmePeer.State())
	}
	log.Printf("MME connected to freeDiameter at %s", freeDiameterAddr)

	// Test: Send MAR to freeDiameter and verify it routes to our HLR
	if err := testIMSAuthViaFreeDiameter(ctx, mmePeer, testIMSI); err != nil {
		t.Fatalf("IMS auth test failed: %v", err)
	}

	log.Println("✓ IMS Cx integration test PASSED")
}

func handlePeer(ctx context.Context, peer *base.Peer, cxHandler *cx.Handler) {
	peer.SetRequestHandler(func(msg *base.Message) bool {
		answer, err := cxHandler.HandleRequest(ctx, msg)
		if err != nil {
			log.Printf("Cx handle error: %v", err)
			return false
		}
		if answer != nil {
			select {
			case peer.SendCh() <- answer:
			case <-peer.Done():
			case <-ctx.Done():
			}
		}
		return true
	})
	peer.Start()
	<-peer.Done()
}

func testIMSAuthViaFreeDiameter(ctx context.Context, peer *base.Peer, imsi string) error {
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

	log.Printf("Sending MAR for %s via freeDiameter", imsi)

	answer, err := peer.SendRequest(ctx, msg, 10*time.Second)
	if err != nil {
		return fmt.Errorf("send MAR: %w", err)
	}

	if answer == nil {
		return fmt.Errorf("no answer received")
	}

	log.Printf("Received MAA: ResultCode=%d", answer.CommandCode)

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