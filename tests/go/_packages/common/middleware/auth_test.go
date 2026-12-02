package middleware

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	"github.com/w7panel/w7panel-zpk/common/service/w7/base"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"github.com/we7coreteam/w7-rangine-go/v2/src/core/err_handler"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestAuthJWTWithoutSessionTable(t *testing.T) {
	oldConfig, oldApp, oldQuery, oldHandler := facade.Config, w7.AppSdk, *dao.Q, err_handler.DefaultHandler
	t.Cleanup(func() {
		facade.Config, w7.AppSdk, *dao.Q = oldConfig, oldApp, oldQuery
		err_handler.SetHandler(oldHandler)
	})
	err_handler.SetHandler(func(error) {})
	facade.Config = viper.New()
	facade.Config.Set("auth.token_ttl_seconds", 3600)
	w7.AppSdk = &base.Base{Appid: "test-app", Secret: "test-secret"}
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "users.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := db.AutoMigrate(&entity.RegistryUser{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	if err := dao.Q.RegistryUser.Create(&entity.RegistryUser{ID: 42, Username: "alice", Role: "tech"}); err != nil {
		t.Fatal(err)
	}
	engine := gin.New()
	engine.POST("/login", func(ctx *gin.Context) {
		token, err := (logic.Login{}).SaveUserInfo(ctx, logic.LoginUser{UserID: 42, ConsoleUid: 7})
		if err != nil {
			t.Fatal(err)
		}
		ctx.String(200, token)
	})
	engine.POST("/private", Auth{}.Process, func(ctx *gin.Context) {
		if (logic.User{}).GetUser(ctx).ID != 42 || (logic.User{}).GetConsoleUid(ctx) != 7 {
			t.Fatal("JWT identity lost in middleware")
		}
		ctx.Status(200)
	})
	engine.POST("/optional", Auth{CanSkip: true}.Process, func(ctx *gin.Context) { ctx.Status(200) })
	login := httptest.NewRecorder()
	engine.ServeHTTP(login, httptest.NewRequest(http.MethodPost, "/login", nil))
	token := login.Body.String()
	for _, test := range []struct {
		path, token string
		status      int
	}{
		{"/private", token, 200}, {"/private", "", 401}, {"/private", "invalid.jwt.token", 401},
		{"/optional", "", 200}, {"/optional", "invalid.jwt.token", 401},
	} {
		request := httptest.NewRequest(http.MethodPost, test.path, nil)
		request.Header.Set(logic.ZpkTokenHeader, test.token)
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		if response.Code != test.status {
			t.Fatalf("%s got %d, want %d", test.path, response.Code, test.status)
		}
		if len(response.Header().Values("Set-Cookie")) != 0 {
			t.Fatal("JWT authentication emitted a cookie")
		}
	}
	if db.Migrator().HasTable("sessions") {
		t.Fatal("JWT authentication created a session table")
	}
	if _, err := dao.Q.RegistryUser.Where(dao.Q.RegistryUser.ID.Eq(42)).Delete(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/private", nil)
	request.Header.Set(logic.ZpkTokenHeader, token)
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	if response.Code != 401 {
		t.Fatal("JWT for a deleted user was accepted")
	}
}
