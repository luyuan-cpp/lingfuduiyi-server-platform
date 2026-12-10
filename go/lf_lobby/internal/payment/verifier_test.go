package payment

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProductionStrictPaymentVerifiers(t *testing.T) {
	// Mock Steam, Apple, and Google verification endpoints
	steamSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"response": map[string]any{
				"result": "OK",
				"params": map[string]any{"orderid": r.URL.Query().Get("orderid"), "status": "Succeeded"},
			},
		})
	}))
	defer steamSrv.Close()

	appleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, _ := json.Marshal(map[string]any{
			"bundleId":      "com.lingfuduiyi.app",
			"productId":     "ad_free_forever_card",
			"transactionId": "tx_apple_1001",
		})
		jws := "eyJhbGciOiJFUzI1NiJ9." + base64.RawURLEncoding.EncodeToString(claims) + ".sig"
		_ = json.NewEncoder(w).Encode(map[string]any{"signedTransactionInfo": jws})
	}))
	defer appleSrv.Close()

	googleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"purchaseState": 0, "orderId": "GPA.1234-5678"})
	}))
	defer googleSrv.Close()

	v := NewVerifier(Config{
		Env:               "production",
		WeChatPayAppKey:   "wx-prod-key-123456",
		DouyinPaySalt:     "dy-prod-salt-654321",
		PartnerHMACSecret: "partner-secret-abcdef",
		SteamWebAPIKey:    "steam-key",
		SteamAppID:        "1234560",
		SteamEndpoint:     steamSrv.URL,
		AppleBundleID:     "com.lingfuduiyi.app",
		AppleAPIToken:     "apple-jwt",
		AppleEndpoint:     appleSrv.URL,
		GooglePackageName: "com.lingfuduiyi.app",
		GoogleOAuthToken:  "google-oauth",
		GoogleEndpoint:    googleSrv.URL,
	})

	// 1. Production MUST reject unverified/sandbox receipts
	if _, err := v.Verify(context.Background(), VerifyRequest{ReceiptID: "r1", AmountCents: 1200}); err == nil {
		t.Fatal("expected production to reject empty/sandbox provider")
	}

	// 2. WeChat Midas HMAC-SHA256 valid vs forged
	wxSig := SignWeChatReceipt("wx-prod-key-123456", "wx_001", "wechat_minigame:u1", "ad_free_forever_card", 1200)
	if res, err := v.Verify(context.Background(), VerifyRequest{
		Provider: "wechat_minigame", ReceiptID: "wx_001", ReceiptSignature: wxSig,
		PlayerID: "wechat_minigame:u1", ProductID: "ad_free_forever_card", AmountCents: 1200,
	}); err != nil || !res.Verified {
		t.Fatalf("expected valid WeChat receipt, got err=%v res=%+v", err, res)
	}
	if _, err := v.Verify(context.Background(), VerifyRequest{
		Provider: "wechat_minigame", ReceiptID: "wx_001", ReceiptSignature: "deadbeef",
		PlayerID: "wechat_minigame:u1", ProductID: "ad_free_forever_card", AmountCents: 1200,
	}); err == nil {
		t.Fatal("expected forged WeChat signature rejected")
	}

	// 3. Douyin BytePay SHA-256
	dySig := SignDouyinReceipt("dy-prod-salt-654321", "dy_001", "douyin:u2", "light_card_30d", 1800)
	if res, err := v.Verify(context.Background(), VerifyRequest{
		Provider: "douyin_minigame", ReceiptID: "dy_001", ReceiptSignature: dySig,
		PlayerID: "douyin:u2", ProductID: "light_card_30d", AmountCents: 1800,
	}); err != nil || !res.Verified {
		t.Fatalf("expected valid Douyin receipt, got err=%v", err)
	}

	// 4. Partner HMAC (TapTap/WeGame/HarmonyOS/Switch)
	pSig := SignPartnerReceipt("partner-secret-abcdef", "hm_001", "harmony:u3", "dlc_spring_jade_realm", 1200)
	if res, err := v.Verify(context.Background(), VerifyRequest{
		Provider: "harmony", ReceiptID: "hm_001", ReceiptSignature: pSig,
		PlayerID: "harmony:u3", ProductID: "dlc_spring_jade_realm", AmountCents: 1200,
	}); err != nil || !res.Verified {
		t.Fatalf("expected valid Harmony partner receipt, got err=%v", err)
	}

	// 5. Steamworks MicroTxn QueryTxn API
	if res, err := v.Verify(context.Background(), VerifyRequest{
		Provider: "steam", ReceiptID: "steam_order_99", ProductID: "game_pc_base_buyout", AmountCents: 2800,
	}); err != nil || !res.Verified {
		t.Fatalf("expected valid Steam receipt, got err=%v", err)
	}

	// 6. Apple App Store Server API JWS
	if res, err := v.Verify(context.Background(), VerifyRequest{
		Provider: "apple", ReceiptID: "tx_apple_1001", ProductID: "ad_free_forever_card", AmountCents: 1200,
	}); err != nil || !res.Verified {
		t.Fatalf("expected valid Apple receipt, got err=%v", err)
	}

	// 7. Google Play Developer API
	if res, err := v.Verify(context.Background(), VerifyRequest{
		Provider: "google", ReceiptID: "GPA.1234-5678", ReceiptPayload: "tok_abc", ProductID: "ad_free_forever_card", AmountCents: 1200,
	}); err != nil || !res.Verified {
		t.Fatalf("expected valid Google receipt, got err=%v", err)
	}
}
