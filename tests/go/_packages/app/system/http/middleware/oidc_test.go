package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/w7panel/w7panel-zpk/app/system/http/controller"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"github.com/we7coreteam/w7-rangine-go/v2/src/core/err_handler"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPanelUserAPIKeepsExistingUserID(t *testing.T) {
	originalHandler := err_handler.DefaultHandler
	err_handler.SetHandler(func(error) {})
	t.Cleanup(func() { err_handler.SetHandler(originalHandler) })
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		token := r.Form.Get("access_token")
		if token == "expired" {
			w.WriteHeader(401)
			return
		}
		if token == "down" {
			w.WriteHeader(503)
			return
		}
		subject := "stable-subject"
		if token == "reused-name" {
			subject = "another-subject"
		}
		username := "renamed"
		if token == "reused-name" {
			username = "original"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"sub": subject, "preferred_username": username, "role": "founder"})
	}))
	defer panel.Close()
	oldConfig, oldQuery := facade.Config, *dao.Q
	t.Cleanup(func() { facade.Config = oldConfig; *dao.Q = oldQuery })
	facade.Config = viper.New()
	facade.Config.Set("setting.oidc.base_url", panel.URL)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "zpk-users.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := db.AutoMigrate(&entity.RegistryUser{}, &entity.W7panelUser{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	if err := dao.Q.RegistryUser.Create(&entity.RegistryUser{ID: 42, Username: "w7original", Role: "user", ExpireDays: -1}); err != nil {
		t.Fatal(err)
	}
	if err := dao.Q.W7panelUser.Create(&entity.W7panelUser{W7panelUID: "stable-subject", W7panelUsername: "original", UserUID: 42}); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.POST("/zpk/v2/openapi/user/current", OIDC{}.Process, controller.User{}.CurUserInfo)
	for _, item := range []struct {
		token  string
		status int
	}{{"valid", 200}, {"", 401}, {"expired", 401}, {"down", 503}, {"reused-name", 503}} {
		req := httptest.NewRequest(http.MethodPost, "/zpk/v2/openapi/user/current", nil)
		req.Header.Set("X-W7Panel-Access-Token", item.token)
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, req)
		if recorder.Code != item.status {
			t.Fatalf("%s got %d, want %d: %s", item.token, recorder.Code, item.status, recorder.Body.String())
		}
		if item.status == 200 {
			var result struct {
				Data struct {
					User struct {
						ID    int32  `json:"id"`
						Admin bool   `json:"admin"`
						Role  string `json:"role"`
					} `json:"user"`
				} `json:"data"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil || result.Data.User.ID != 42 || !result.Data.User.Admin || result.Data.User.Role != "founder" {
				t.Fatalf("wrong user mapping: %s, %v", recorder.Body.String(), err)
			}
		}
	}
}
