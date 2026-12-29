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
	permission := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"allowed":false}}`))
	}))
	t.Cleanup(permission.Close)
	w7.PermissionSdk = permissionsdk.New(permission.URL, "fixture", "fixture")
	for _, tc := range []struct {
		authorization  string
		validChallenge bool
	}{
		{"", true},
		{"Bearer ", true},
		{"Basic fixture", true},
		{"", false},
	} {
		registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v2/app/demo_app/tags/list" || r.Header.Get("Authorization") != "" {
				t.Error("unexpected registry probe")
			}
			if tc.validChallenge {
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
		if tc.authorization != "" {
			ctx.Request.Header.Set("Authorization", tc.authorization)
		}
		if checkFormulaPullPermission(ctx, "demo-app", nil) {
			t.Fatal("denied permission allowed")
		}
		if tc.validChallenge {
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
		public        bool
		allowed       bool
		localCalls    int
		registryCalls int
	}{
		{"anonymous public", nil, "", true, true, 1, 0},
		{"anonymous private", nil, "", false, false, 1, 1},
		{"local reader", &entity.RegistryUser{ID: 7}, "", false, true, 1, 0},
		{"local denied", &entity.RegistryUser{ID: 8}, "", false, false, 1, 1},
		{"administrator", &entity.RegistryUser{ID: 9, Role: commonlogic.UserRoleFounder}, "", false, true, 0, 0},
		{"public with legacy panel bearer", nil, "legacy-cd-token", true, true, 1, 0},
		{"public with signed-in legacy panel", &entity.RegistryUser{ID: 8}, "legacy-cd-token", true, true, 1, 0},
		{"private with legacy panel bearer", nil, "legacy-cd-token", false, false, 1, 1},
		{"local reader with invalid bearer", &entity.RegistryUser{ID: 7}, "invalid-token", false, false, 1, 1},
		{"local denied with valid bearer", &entity.RegistryUser{ID: 8}, "valid-token", false, true, 1, 1},
		{"external valid token", nil, "valid-token", false, true, 1, 1},
		{"external invalid token", nil, "invalid-token", false, false, 1, 1},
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
					UserID   int32                  `json:"user_id"`
					Token    string                 `json:"token"`
					Resource permissionsdk.Resource `json:"resource"`
					Action   string                 `json:"action"`
				}
				if err := json.Unmarshal([]byte(envelope["body"]), &params); err != nil {
					t.Error(err)
				}
				userID := int32(0)
				if tc.token == "" && tc.user != nil {
					userID = tc.user.ID
				}
				if params.UserID != userID || params.Token != "" || r.Header.Get("Authorization") != "" {
					t.Error("local identity mixed with registry token")
				}
				if r.URL.Path != "/zpk/v2/openapi/resource/check" || params.Resource.Type != "repository" || params.Resource.Value != "app/demo_app" || params.Action != "pull" {
					t.Errorf("unexpected permission request: path=%s params=%+v", r.URL.Path, params)
				}
				w.Header().Set("Content-Type", "application/json")
				// 用户 7 有私有仓库的本地读权限，匿名请求只能读取公有仓库。
				allowed := tc.public || params.UserID == 7
				json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]bool{"allowed": allowed}})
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
			if tc.allowed && (ctx.IsAborted() || recorder.Header().Get("WWW-Authenticate") != "") {
				t.Fatalf("allowed request received a challenge or was aborted: status=%d", recorder.Code)
			}
			if !tc.allowed && (recorder.Code != http.StatusUnauthorized || recorder.Header().Get("WWW-Authenticate") == "") {
				t.Fatalf("missing registry challenge: status=%d", recorder.Code)
			}
			if localCalls != tc.localCalls || registryCalls != tc.registryCalls {
				t.Fatalf("unexpected calls: permission=%d registry=%d", localCalls, registryCalls)
			}
		})
	}
}

func TestFormulaAnonymousPullPermissionFailure(t *testing.T) {
	oldSDK, oldConfig := w7.PermissionSdk, facade.Config
	t.Cleanup(func() { w7.PermissionSdk = oldSDK; facade.Config = oldConfig })
	permission := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"permission unavailable"}`))
	}))
	t.Cleanup(permission.Close)
	w7.PermissionSdk = permissionsdk.New(permission.URL, "fixture", "fixture")
	registryCalls := 0
	registry := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		registryCalls++
		if r.Header.Get("Authorization") == "Bearer valid-token" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="https://public.example.com/auth",service="docker-registry",scope="repository:app/demo_app:pull"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(registry.Close)
	facade.Config = viper.New()
	facade.Config.Set("setting.depot.oci_namespace", "app")
	facade.Config.Set("registry_cli.default.url", registry.URL)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/zpk/respo/info/demo-app", nil)
	if checkFormulaPullPermission(ctx, "demo-app", nil) || recorder.Code != http.StatusServiceUnavailable || registryCalls != 0 || recorder.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("permission failure must stop the request: status=%d registry calls=%d headers=%v", recorder.Code, registryCalls, recorder.Header())
	}

	recorder = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/zpk/respo/info/demo-app", nil)
	ctx.Request.Header.Set("Authorization", "Bearer valid-token")
	if !checkFormulaPullPermission(ctx, "demo-app", nil) || registryCalls != 1 {
		t.Fatalf("Registry must still verify valid bearer: status=%d registry calls=%d", recorder.Code, registryCalls)
	}

	recorder = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/zpk/respo/info/demo-app", nil)
	ctx.Request.Header.Set("Authorization", "Bearer legacy-cd-token")
	if checkFormulaPullPermission(ctx, "demo-app", nil) || recorder.Code != http.StatusUnauthorized || registryCalls != 2 || recorder.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("permission failure must not grant public access: status=%d registry calls=%d", recorder.Code, registryCalls)
	}
}
