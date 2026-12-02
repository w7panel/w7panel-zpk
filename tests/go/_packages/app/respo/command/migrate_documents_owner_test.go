package command

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	documentsdk "github.com/w7panel/w7panel-zpk/common/service/w7/document"
)

func TestMigrateDocumentsInitialOwner(t *testing.T) {
	db := namespaceMigrationDB(t)
	if err := db.AutoMigrate(&entity.RegistryUser{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.RegistryUser{ID: 42, Username: "original-owner"}).Error; err != nil {
		t.Fatal(err)
	}
	item := &entity.Formula{Name: "demo", UserID: 42, Title: "Demo", Setting: &accessor.FormulaSettingOption{DocumentRef: "app/demo"}}
	if err := db.Create(item).Error; err != nil {
		t.Fatal(err)
	}
	oldDoc := w7.DocumentSdk
	t.Cleanup(func() { w7.DocumentSdk = oldDoc })
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/doc/openapi/file/list":
			w.Write([]byte(`{"data":{"files":[{"path":"index.md"}]}}`))
			return
		case "/doc/openapi/library/create":
			creates++
			var signed struct {
				Body string `json:"body"`
			}
			json.NewDecoder(r.Body).Decode(&signed)
			var body struct {
				UserID    int32  `json:"user_id"`
				OwnerID   int32  `json:"owner_id"`
				OwnerName string `json:"owner_name"`
				Ref       string `json:"ref"`
			}
			json.Unmarshal([]byte(signed.Body), &body)
			if body.UserID != 42 || body.OwnerID != 42 || body.OwnerName != "original-owner" || body.Ref != "app/demo" {
				t.Errorf("wrong initial owner: %+v", body)
			}
			w.WriteHeader(409)
			w.Write([]byte(`{"error":"exists"}`))
		default:
			t.Errorf("unexpected synchronization request: %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	w7.DocumentSdk = documentsdk.New(server.URL, "test", "secret")
	for i := 0; i < 2; i++ {
		if err := migrateFormulaDocuments(t.Context(), item, map[string]string{}); err != nil {
			t.Fatal(err)
		}
	}
	if creates != 2 {
		t.Fatal("missing create requests")
	}
}
