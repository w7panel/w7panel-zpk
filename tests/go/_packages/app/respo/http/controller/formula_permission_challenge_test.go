package controller

import (
	"encoding/json"
	"github.com/w7panel/w7panel-zpk/common/entity"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	permissionsdk "github.com/w7panel/w7panel-zpk/common/service/w7/permission"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFormulaPermissionForwardsRegistryChallenge(t *testing.T) {
	oldSDK, oldConfig := w7.PermissionSdk, facade.Config
	t.Cleanup(func() { w7.PermissionSdk = oldSDK; facade.Config = oldConfig })
	const challenge = `Bearer realm="http://public.example.com/custom/auth",service="from-registry",scope="repository:app/demo_app:pull"`
	// External requests must not call the permission SDK.
	w7.PermissionSdk = nil
	for _, valid := range []bool{true, false} {
		registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v2/app/demo_app/tags/list" || r.Header.Get("Authorization") != "" {
				t.Error("unexpected registry probe")
			}
			if valid {
				w.Header().Set("WWW-Authenticate", challenge)
			}
			w.WriteHeader(401)
		}))
		facade.Config = viper.New()
		facade.Config.Set("setting.depot.oci_namespace", "app")
		facade.Config.Set("registry_cli.default.url", registry.URL)
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/zpk/respo/info/demo-app", nil)
		if checkFormulaPullPermission(ctx, "demo-app", nil) {
			t.Fatal("denied permission allowed")
		}
		if valid {
			if recorder.Code != 401 || recorder.Header().Get("WWW-Authenticate") != challenge {
				t.Fatalf("challenge not forwarded: %d %v", recorder.Code, recorder.Header())
			}
		} else if recorder.Code != 503 || recorder.Header().Get("WWW-Authenticate") != "" {
			t.Fatal("invalid challenge must fail closed")
		}
		registry.Close()
	}
}

func TestFormulaPullLocalAndRegistryIdentities(t *testing.T) {
	oldSDK, oldConfig := w7.PermissionSdk, facade.Config
	t.Cleanup(func() { w7.PermissionSdk = oldSDK; facade.Config = oldConfig })
	for _, tc := range []struct {
		name          string
		user          *entity.RegistryUser
		token         string
		localAllowed  bool
		allowed       bool
		localCalls    int
		registryCalls int
	}{
		{"local reader", &entity.RegistryUser{ID: 7}, "", true, true, 1, 0},
		{"local denied", &entity.RegistryUser{ID: 8}, "", false, false, 1, 1},
		{"administrator", &entity.RegistryUser{ID: 9, Role: commonlogic.UserRoleFounder}, "", false, true, 0, 0},
		{"external valid token", nil, "valid-token", false, true, 0, 1},
		{"external invalid token", nil, "invalid-token", false, false, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			localCalls, registryCalls := 0, 0
			permission := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				localCalls++
				var envelope map[string]string
				if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil {
					t.Error(err)
				}
				var params struct {
					UserID int32  `json:"user_id"`
					Token  string `json:"token"`
				}
				if err := json.Unmarshal([]byte(envelope["body"]), &params); err != nil {
					t.Error(err)
				}
				if tc.user == nil || params.UserID != tc.user.ID || params.Token != "" {
					t.Error("local identity mixed with registry token")
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]bool{"allowed": tc.localAllowed}})
			}))
			defer permission.Close()
			w7.PermissionSdk = permissionsdk.New(permission.URL, "fixture", "fixture")
			registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				registryCalls++
				if r.URL.Path != "/v2/app/demo_app/tags/list" || r.URL.Query().Get("n") != "1" {
					t.Error("wrong registry operation")
				}
				want := ""
				if tc.token != "" {
					want = "Bearer " + tc.token
				}
				if r.Header.Get("Authorization") != want {
					t.Error("registry token not forwarded")
				}
				if tc.token == "valid-token" {
					w.WriteHeader(200)
					return
				}
				w.Header().Set("WWW-Authenticate", `Bearer realm="https://public.example.com/auth",service="docker-registry",scope="repository:app/demo_app:pull"`)
				w.WriteHeader(401)
			}))
			defer registry.Close()
			facade.Config = viper.New()
			facade.Config.Set("setting.depot.oci_namespace", "app")
			facade.Config.Set("registry_cli.default.url", registry.URL)
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest("GET", "/zpk/respo/info/demo-app", nil)
			if tc.token != "" {
				ctx.Request.Header.Set("Authorization", "Bearer "+tc.token)
			}
			if got := checkFormulaPullPermission(ctx, "demo-app", tc.user); got != tc.allowed {
				t.Fatalf("allowed=%v want=%v status=%d", got, tc.allowed, recorder.Code)
			}
			if localCalls != tc.localCalls || registryCalls != tc.registryCalls {
				t.Fatalf("unexpected calls: permission=%d registry=%d", localCalls, registryCalls)
			}
		})
	}
}
