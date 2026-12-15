package logic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	userlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	documentsdk "github.com/w7panel/w7panel-zpk/common/service/w7/document"
	"gorm.io/gorm"
)

// FormulaDocument is the artifact-side integration. All document operations go through its SDK.
type FormulaDocument struct{}

// ResolveOwner 仅在制品没有归属用户时选择 ID 最小的 Registry 专用超管。
func (FormulaDocument) ResolveOwner(ctx context.Context, userID int32) (*entity.RegistryUser, error) {
	q := dao.Q.RegistryUser
	users := q.WithContext(ctx).Select(q.ID, q.Username)
	if userID == 0 {
		owner, err := users.Where(q.Type.Eq(userlogic.UserTypeSuperAdminForRegistry), q.ID.Gt(0)).Order(q.ID).Take()
		if err != nil {
			return nil, fmt.Errorf("查询 Registry 超级管理员失败: %w", err)
		}
		return owner, nil
	}
	owner, err := users.Where(q.ID.Eq(userID)).First()
	if err != nil {
		return nil, fmt.Errorf("查询制品所有者 user_id=%d 失败: %w", userID, err)
	}
	return owner, nil
}

func (l FormulaDocument) Initialize(ctx context.Context, formula *entity.Formula) (string, error) {
	depot, err := formulalogic.NewDepot()
	if err != nil {
		return "", err
	}
	item, err := depot.GetFormula(formula.Name, "", nil)
	if err != nil {
		return "", err
	}
	reference := "app/" + formula.Name
	if formula.Setting != nil && formula.Setting.DocumentRef != "" {
		reference = formula.Setting.DocumentRef
	}
	owner, err := l.ResolveOwner(ctx, formula.UserID)
	if err != nil {
		return "", err
	}
	return l.createLibrary(ctx, owner, formula.Name, formula.Title, reference, buildDocumentHomepage(item))
}

func (FormulaDocument) createLibrary(ctx context.Context, owner *entity.RegistryUser, name, title, reference, homepage string) (string, error) {
	if title == "" {
		title = name
	}
	file := documentsdk.FileContent{File: documentsdk.File{Path: "index.md", Title: "首页", Protected: 1}, Content: homepage}
	err := w7.DocumentSdk.Create(ctx, owner.ID, documentsdk.CreateLibrary{
		Ref: reference, Name: title, OwnerID: owner.ID, OwnerName: owner.Username, Protected: 1,
		Files: []documentsdk.FileContent{file},
	})
	if err == nil {
		return reference, nil
	}
	var responseError *documentsdk.ResponseError
	if !errors.As(err, &responseError) || responseError.StatusCode != http.StatusConflict {
		return "", err
	}
	if err := w7.DocumentSdk.SaveFile(ctx, owner.ID, reference, file); err != nil {
		return "", err
	}
	return reference, nil
}

func isDocumentMarkdownPath(filename string) bool {
	return filename != "index.md" && strings.HasSuffix(strings.ToLower(filename), ".md")
}

// Files returns library-relative paths without mixing in artifact assets.
func (l FormulaDocument) Files(ctx context.Context, userID int32, reference string) (map[string]string, error) {
	tree, err := w7.DocumentSdk.Tree(ctx, userID, reference)
	if err != nil {
		var responseError *documentsdk.ResponseError
		if errors.As(err, &responseError) && responseError.StatusCode == http.StatusNotFound {
			return map[string]string{}, nil
		}
		return nil, err
	}
	files := make(map[string]string, len(tree.Files)+1)
	order := make([]string, 0, len(tree.Files))
	for _, file := range tree.Files {
		if !isDocumentMarkdownPath(file.Path) {
			continue
		}
		content, err := w7.DocumentSdk.Read(ctx, userID, reference, file.Path)
		if err != nil {
			return nil, err
		}
		files[file.Path] = content.Content
		order = append(order, file.Path)
	}
	files[".order"] = strings.Join(order, ",")
	return files, nil
}

func (l FormulaDocument) Save(ctx context.Context, userID int32, reference, filename, content string) error {
	if filename != ".order" && !isDocumentMarkdownPath(filename) {
		return errors.New("不支持的制品文档路径")
	}
	if filename == ".order" {
		tree, err := w7.DocumentSdk.Tree(ctx, userID, reference)
		if err != nil {
			return err
		}
		return l.orderDocuments(ctx, userID, reference, content, tree)
	}
	// The artifact editor uses empty content to request deletion.
	if content == "" {
		return w7.DocumentSdk.Delete(ctx, userID, reference, filename)
	}
	title := strings.TrimSuffix(filename, path.Ext(filename))
	return w7.DocumentSdk.Save(ctx, userID, reference, filename, title, content)
}

func (l FormulaDocument) orderDocuments(ctx context.Context, userID int32, reference, content string, tree documentsdk.FileTree) error {
	existing := make(map[string]bool, len(tree.Files))
	order := make([]string, 0, len(tree.Files))
	for _, file := range tree.Files {
		if isDocumentMarkdownPath(file.Path) {
			existing[file.Path] = true
		} else {
			order = append(order, file.Path)
		}
	}
	seen := make(map[string]bool, len(tree.Files))
	if content != "" {
		for _, filename := range strings.Split(content, ",") {
			filename = strings.TrimSpace(filename)
			if !existing[filename] || seen[filename] {
				return errors.New("文档排序包含无效、重复或不可读的路径")
			}
			order = append(order, filename)
			seen[filename] = true
		}
	}
	for _, file := range tree.Files {
		if isDocumentMarkdownPath(file.Path) && !seen[file.Path] {
			order = append(order, file.Path)
		}
	}
	return w7.DocumentSdk.Order(ctx, userID, reference, order)
}

// Reference resolves an authorized artifact's document address without creating a library.
func (FormulaDocument) Reference(ctx context.Context, identifie string, user *entity.RegistryUser) (string, error) {
	query := dao.Q.Formula
	formula, err := query.WithContext(ctx).Where(query.Name.Eq(strings.ReplaceAll(identifie, "_", "-"))).First()
	if err != nil {
		return "", err
	}
	if user == nil || (formula.UserID != user.ID && !(userlogic.User{}).IsAdminUser(user)) {
		return "", errors.New("无制品操作权限")
	}
	if formula.Setting != nil && formula.Setting.DocumentRef != "" {
		return formula.Setting.DocumentRef, nil
	}
	return "app/" + formula.Name, nil
}

func (l FormulaDocument) Ensure(ctx context.Context, identifie string, user *entity.RegistryUser) (string, error) {
	query := dao.Q.Formula
	formula, err := query.WithContext(ctx).Where(query.Name.Eq(strings.ReplaceAll(identifie, "_", "-"))).First()
	if err != nil {
		return "", err
	}
	if formula.UserID != user.ID && !(userlogic.User{}).IsAdminUser(user) {
		return "", errors.New("无制品操作权限")
	}
	if formula.Setting != nil && formula.Setting.DocumentRef != "" {
		return formula.Setting.DocumentRef, nil
	}
	reference, err := l.Initialize(ctx, formula)
	if err != nil {
		return "", err
	}
	if err := saveDocumentReference(ctx, formula.ID, reference); err != nil {
		return "", err
	}
	return reference, nil
}

func saveDocumentReference(ctx context.Context, formulaID int32, reference string) error {
	query := dao.Q.Formula
	// Read the latest settings before adding the document reference.
	formula, err := query.WithContext(ctx).Where(query.ID.Eq(formulaID)).First()
	if err != nil {
		return err
	}
	setting := accessor.FormulaSettingOption{}
	if formula.Setting != nil {
		setting = *formula.Setting
	}
	setting.DocumentRef = reference
	_, err = query.WithContext(ctx).Where(query.ID.Eq(formula.ID)).Select(query.Setting).Updates(entity.Formula{Setting: &setting})
	return err
}

// SyncHomepage updates the homepage, creating a missing library and linking it when needed.
func (l FormulaDocument) SyncHomepage(ctx context.Context, item *formulalogic.Formula) error {
	reference := "app/" + item.Name
	linked := item.Setting != nil && item.Setting.DocumentRef != ""
	if linked {
		reference = item.Setting.DocumentRef
	}
	file := documentsdk.FileContent{
		File: documentsdk.File{Path: "index.md", Title: "首页", Protected: 1}, Content: buildDocumentHomepage(item),
	}
	owner, err := l.ResolveOwner(ctx, item.UserId)
	// 历史制品的所有者可能已删除，首页同步沿用无归属制品的超管选择规则。
	if item.UserId != 0 && errors.Is(err, gorm.ErrRecordNotFound) {
		owner, err = l.ResolveOwner(ctx, 0)
		if err != nil {
			return fmt.Errorf("制品所有者 user_id=%d 不存在，回退失败: %w", item.UserId, err)
		}
	}
	if err != nil {
		return err
	}
	if linked {
		err := w7.DocumentSdk.SaveFile(ctx, owner.ID, reference, file)
		var responseError *documentsdk.ResponseError
		if !errors.As(err, &responseError) || responseError.StatusCode != http.StatusNotFound {
			return err
		}
	}
	if _, err := l.createLibrary(ctx, owner, item.Name, item.Title, reference, file.Content); err != nil {
		return err
	}
	if !linked {
		if err := saveDocumentReference(ctx, item.ID, reference); err != nil {
			return err
		}
		if item.Setting == nil {
			item.Setting = &accessor.FormulaSettingOption{}
		}
		item.Setting.DocumentRef = reference
	}
	return nil
}
