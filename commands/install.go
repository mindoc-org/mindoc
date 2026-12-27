package commands

import (
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/beego/beego/v2/client/orm"
	"github.com/beego/beego/v2/core/logs"
	"github.com/beego/beego/v2/server/web"
	"github.com/beego/i18n"
	"github.com/mindoc-org/mindoc/conf"
	"github.com/mindoc-org/mindoc/models"
	"github.com/mindoc-org/mindoc/utils"
)

func copyInitialConfig(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(dst)
	}
	return err
}

func Version() {
	if len(os.Args) >= 2 && os.Args[1] == "version" {
		fmt.Println(conf.VERSION)
		os.Exit(0)
	}
}

// 修改用户密码
func ModifyPassword() {
	var account, password string

	//账号和密码需要解析参数后才能获取
	if len(os.Args) >= 2 && os.Args[1] == "password" {
		flagSet := flag.NewFlagSet("MinDoc command: ", flag.ExitOnError)

		flagSet.StringVar(&account, "account", "", "用户账号.")
		flagSet.StringVar(&password, "password", "", "用户密码.")

		if err := flagSet.Parse(os.Args[2:]); err != nil {
			logs.Error("解析参数失败 -> ", err)
			os.Exit(1)
		}

		if len(os.Args) < 2 {
			fmt.Println("Parameter error.")
			os.Exit(1)
		}

		if account == "" {
			fmt.Println("Account cannot be empty.")
			os.Exit(1)
		}
		if password == "" {
			fmt.Println("Password cannot be empty.")
			os.Exit(1)
		}
		member, err := models.NewMember().FindByAccount(account)

		if err != nil {
			fmt.Println("Failed to change password:", err)
			os.Exit(1)
		}
		pwd, err := utils.PasswordHash(password)

		if err != nil {
			fmt.Println("Failed to change password:", err)
			os.Exit(1)
		}
		member.Password = pwd

		member.SessionMigration = ""
		err = member.Update("password", "session_migration")
		if err != nil {
			fmt.Println("Failed to change password:", err)
			os.Exit(1)
		}
		fmt.Println("Successfully modified.")
		os.Exit(0)
	}

}

// 初始化数据
func initialization(install bool) {
	db := orm.NewOrm()
	members, err := db.QueryTable(models.NewMember()).Count()
	if err != nil {
		panic(err)
	}
	// Docker runs bootstrap on every start. A missing members table in a
	// partial restore must never grant a default login to existing data.
	if members == 0 {
		for _, model := range siteModels() {
			n, err := db.QueryTable(model).Count()
			if err != nil {
				log.Fatalf("检查已有数据失败 %T: %v", model, err)
			}
			if n != 0 {
				log.Fatalf("成员表为空，但 %T 中仍有数据。已停止初始化，请核对数据库配置并恢复成员表。", model)
			}
		}
		// Do not put a migration marker into an uninitialised database.
		if !install {
			log.Fatal("数据库为空，请核对数据库配置。新站点请先执行 install。")
		}
	}
	if !install {
		return
	}
	spaces, err := db.QueryTable(models.NewItemsets()).Count()
	if err != nil {
		panic(err)
	}
	lang, _ := web.AppConfig.String("default_lang")
	if members == 0 || spaces == 0 {
		if err := i18n.SetMessage(lang, conf.WorkingDir("conf", "lang", lang+".ini")); err != nil {
			panic(fmt.Errorf("initialize locale error: %s", err))
		}
	}

	if members == 0 {
		createInitialAdmin(lang)
	}
	if err := models.NewOption().Init(); err != nil {
		panic(err)
	}
	if spaces == 0 {
		item := models.NewItemsets()
		item.ItemName = i18n.Tr(lang, "init.default_proj_space")
		item.MemberId = 1
		if err := item.Save(); err != nil {
			panic("初始化项目空间失败 -> " + err.Error())
		}
	}
}

func createInitialAdmin(lang string) {
	member := models.NewMember()

	// create admin user
	logs.Info("creating admin user")
	member.Account = "admin"
	member.Avatar = conf.URLForWithCdnImage("/static/images/headimgurl.jpg")
	member.Password = "123456"
	member.AuthMethod = "local"
	member.Role = conf.MemberSuperRole
	member.Email = "admin@iminho.me"

	if err := member.Add(); err != nil {
		panic("Member.Add => " + err.Error())
	}

	// create demo book
	logs.Info("creating demo book")
	book := models.NewBook()

	book.MemberId = member.MemberId
	book.BookName = i18n.Tr(lang, "init.default_proj_name") //"MinDoc演示项目"
	book.Status = 0
	book.ItemId = 1
	book.Description = i18n.Tr(lang, "init.default_proj_desc") //"这是一个MinDoc演示项目，该项目是由系统初始化时自动创建。"
	book.CommentCount = 0
	book.PrivatelyOwned = 0
	book.CommentStatus = "closed"
	book.Identify = "mindoc"
	book.DocCount = 0
	book.CommentCount = 0
	book.Version = time.Now().Unix()
	book.Cover = conf.GetDefaultCover()
	book.Editor = "markdown"
	book.Theme = "default"

	if err := book.Insert(lang); err != nil {
		panic("初始化项目失败 -> " + err.Error())
	}

}
