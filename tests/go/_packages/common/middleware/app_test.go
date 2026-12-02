package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	"github.com/w7panel/w7panel-zpk/common/service/w7/base"
)

func TestAppRejectsUnsignedAndForeignCalls(t *testing.T) {
	original := w7.AppSdk
	t.Cleanup(func() { w7.AppSdk = original })
	signer := &base.Base{Appid: "test-app", Secret: "test-secret"}
	w7.AppSdk = signer
	engine := gin.New()
	engine.POST("/service", App{}.Process, func(ctx *gin.Context) {
		var params struct {
			Name string `json:"name"`
		}
		if err := ctx.ShouldBindJSON(&params); err != nil || params.Name != "example" {
			t.Error("signature middleware consumed or changed the business body")
		}
		ctx.JSON(200, gin.H{"data": "success"})
	})
	for _, test := range []struct {
		name   string
		signer *base.Base
		status int
	}{
		{"unsigned", nil, 401},
		{"other app", &base.Base{Appid: "other-app", Secret: "test-secret"}, 401},
		{"wrong secret", &base.Base{Appid: "test-app", Secret: "wrong-secret"}, 401},
		{"valid", signer, 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/service", strings.NewReader(`{"name":"example"}`))
			request.Header.Set("Content-Type", "application/json")
			if test.signer != nil {
				if err := test.signer.Sign(request); err != nil {
					t.Fatal(err)
				}
			}
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status=%d want=%d body=%s", response.Code, test.status, response.Body.String())
			}
		})
	}
	w7.AppSdk = nil
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/service", strings.NewReader("{}")))
	if response.Code != 503 {
		t.Fatalf("uninitialized credentials status=%d", response.Code)
	}
}
