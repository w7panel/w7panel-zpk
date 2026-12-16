package command

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	registry "github.com/w7panel/w7panel-zpk/app/registry/logic/common"
	"github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	systemlogic "github.com/w7panel/w7panel-zpk/app/system/logic"
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"github.com/we7coreteam/w7-rangine-go/v2/src/console"
	"gorm.io/gen/field"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AssignUnowned struct{ console.Abstract }

func (AssignUnowned) GetName() string { return "respo:assign-unowned" }
func (AssignUnowned) GetDescription() string {
	return "将 user_id 为 0 或 NULL 的制品归属到 w7admin，补齐仓库 pull/push 授权"
}
func (command AssignUnowned) Configure(cmd *cobra.Command) {
	cmd.Args = cobra.NoArgs
	cmd.Flags().String("identifie", "", "仅处理指定制品")
	cmd.Flags().Bool("dry-run", false, "仅预览归属和权限变化")
	cmd.RunE = command.run
}
func (command AssignUnowned) Handle(cmd *cobra.Command, args []string) {
	if err := command.run(cmd, args); err != nil {
		panic(err)
	}
}

func (AssignUnowned) run(cmd *cobra.Command, _ []string) error {
	dry, err := cmd.Flags().GetBool("dry-run")
	if err != nil {
		return err
	}
	name, err := cmd.Flags().GetString("identifie")
	if err != nil {
		return err
	}
	if name != "" {
		name = strings.ReplaceAll(strings.TrimSpace(name), "_", "-")
		if err := formula.ValidateIdentifie(name); err != nil {
			return err
		}
	}
	if !dry && systemlogic.ShouldBlockWrites(facade.GetConfig()) {
		return errors.New("数据库迁移期间禁止写入")
	}
	if strings.TrimSpace(facade.GetConfig().GetString("setting.depot.oci_namespace")) == "" {
		return errors.New("制品 OCI 命名空间未配置")
	}
	ctx := cmd.Context()
	u := dao.Q.RegistryUser
	users, err := u.WithContext(ctx).Select(u.ID, u.Username).Where(u.Username.Eq("w7admin"), u.ID.Gt(0)).Limit(2).Find()
	if err != nil {
		return err
	}
	if len(users) != 1 || users[0].Username != "w7admin" {
		return errors.New("找不到唯一的 w7admin 用户，未修改制品")
	}
	uid := users[0].ID
	mode := "已处理"
	if dry {
		mode = "预览"
	}
	f := dao.Q.Formula
	var lastID int32
	total := 0
	for {
		rows := f.WithContext(ctx).Select(f.ID, f.Name).Where(unownedFormula(f.UserID), f.ID.Gt(lastID))
		if name != "" {
			rows = rows.Where(f.Name.Eq(name))
		}
		batch, err := rows.Order(f.ID).Limit(100).Find()
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			break
		}
		for _, item := range batch {
			lastID = item.ID
			detail, err := assignUnownedFormula(ctx, item, uid, dry)
			if err != nil {
				return fmt.Errorf("处理制品 %s 失败（此前已处理 %d 个）: %w", item.Name, total, err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s %s → w7admin(%d)，%s\n", mode, item.Name, uid, detail)
			total++
		}
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s %d 个 user_id 为 0 或 NULL 的制品\n", mode, total)
	return nil
}

func unownedFormula(userID field.Int32) field.Expr {
	return field.Or(userID.Eq(0), userID.IsNull())
}

func assignUnownedFormula(ctx context.Context, item *entity.Formula, uid int32, dry bool) (string, error) {
	value := commonlogic.GetFormulaOciName(item.Name)
	name, ns := commonlogic.ParseRepositoryNameAndNamespace(value)
	resourceType := string(registry.PermissionResourceTypeRepository)
	detail := value + " 补齐 pull/push"
	err := dao.Q.Transaction(func(tx *dao.Query) error {
		db := tx.Formula.WithContext(ctx).UnderlyingDB().Session(&gorm.Session{NewDB: true, Context: ctx})
		read := db
		if !dry {
			// 仅更新仍无归属的制品，避免覆盖并发转移或重复添加授权。
			f := tx.Formula
			result, err := f.WithContext(ctx).Where(f.ID.Eq(item.ID), f.Name.Eq(item.Name), unownedFormula(f.UserID)).Update(f.UserID, uid)
			if err != nil {
				return err
			}
			if result.RowsAffected != 1 {
				return errors.New("制品归属或名称已变化，请重新检查")
			}
			read = db.Clauses(clause.Locking{Strength: "UPDATE"}).Session(&gorm.Session{})
		}
		var repos []entity.RegistryRepository
		if err := read.Where("resource_type = ? AND namespace = ? AND name = ?", resourceType, ns, name).Limit(2).Find(&repos).Error; err != nil {
			return err
		}
		switch len(repos) {
		case 0:
			// 缺失的资源原本继承命名空间可见性；没有命名空间时保持私有。
			var count int64
			if err := db.Model(&entity.RegistryNamespace{}).Where("name = ?", ns).Count(&count).Error; err != nil {
				return err
			}
			visible := int32(registry.VisibleTypeFollowNamespace)
			if count == 0 {
				visible = registry.VisibleTypePrivate
			}
			detail += fmt.Sprintf("，新建仓库资源 visible_type=%d", visible)
			if !dry {
				repo := entity.RegistryRepository{ResourceType: resourceType, Namespace: ns, Name: name, UserID: uid, VisibleType: visible}
				if err := db.Create(&repo).Error; err != nil {
					return err
				}
			}
		case 1:
			if repos[0].UserID == 0 {
				detail += "，补齐仓库所有者"
				if !dry {
					if err := db.Model(&repos[0]).Update("user_id", uid).Error; err != nil {
						return err
					}
				}
			} else if repos[0].UserID != uid {
				detail += fmt.Sprintf("，保留仓库所有者 %d", repos[0].UserID)
			}
		default:
			return errors.New("同名仓库资源重复")
		}
		var grants []entity.RegistryUserPermission
		if err := read.Where("resource_type = ? AND resource_value = ?", resourceType, value).Find(&grants).Error; err != nil {
			return err
		}
		if len(grants) == 0 {
			detail += "，首次精确授权将停止继承命名空间 push 授权"
		}
		found := false
		for i := range grants {
			grant := &grants[i]
			if grant.UserID != uid {
				continue
			}
			found = true
			var actions accessor.PermissionActionOption
			if grant.Action != nil {
				actions = *grant.Action
			}
			before := len(actions)
			for _, action := range []string{"pull", "push"} {
				if !slices.Contains(actions, action) {
					actions = append(actions, action)
				}
			}
			if !dry && len(actions) != before {
				if err := db.Model(grant).Update("action", actions).Error; err != nil {
					return err
				}
			}
		}
		if !found && !dry {
			return db.Create(&entity.RegistryUserPermission{ResourceType: resourceType, ResourceValue: value, UserID: uid, Action: &accessor.PermissionActionOption{"pull", "push"}}).Error
		}
		return nil
	})
	return detail, err
}
