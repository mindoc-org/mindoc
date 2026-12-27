-- SQLite dump from an isolated v2.3.0 release build after mindoc install.
BEGIN TRANSACTION;
CREATE TABLE `md_attachment` (
    `attachment_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `book_id` integer NOT NULL DEFAULT 0 ,
    `document_id` integer,
    `file_name` varchar(255) NOT NULL DEFAULT '' ,
    `file_path` varchar(2000) NOT NULL DEFAULT '' ,
    `file_size` real NOT NULL DEFAULT 0 ,
    `http_path` varchar(2000) NOT NULL DEFAULT '' ,
    `file_ext` varchar(50) NOT NULL DEFAULT '' ,
    `create_time` datetime NOT NULL,
    `create_at` integer NOT NULL DEFAULT 0
);
CREATE TABLE `md_blogs` (
    `blog_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `blog_title` varchar(500) NOT NULL DEFAULT '' ,
    `blog_identify` varchar(100) NOT NULL DEFAULT ''  UNIQUE,
    `order_index` integer NOT NULL DEFAULT 0 ,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `blog_type` integer NOT NULL DEFAULT 0 ,
    `document_id` integer NOT NULL DEFAULT 0 ,
    `blog_excerpt` varchar(1500) NOT NULL DEFAULT '' ,
    `blog_content` text,
    `blog_release` text,
    `blog_status` varchar(100) NOT NULL DEFAULT 'publish' ,
    `password` varchar(100) NOT NULL DEFAULT '' ,
    `modify_time` datetime NOT NULL,
    `modify_at` integer NOT NULL DEFAULT 0 ,
    `create_time` datetime NOT NULL,
    `version` integer NOT NULL DEFAULT 0 ,
    UNIQUE (`blog_id`, `blog_identify`)
);
CREATE TABLE `md_books` (
    `book_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `book_name` varchar(500) NOT NULL DEFAULT '' ,
    `item_id` integer NOT NULL DEFAULT 1 ,
    `identify` varchar(100) NOT NULL DEFAULT ''  UNIQUE,
    `auto_release` integer NOT NULL DEFAULT 0 ,
    `is_download` integer NOT NULL DEFAULT 0 ,
    `order_index` integer NOT NULL DEFAULT 0 ,
    `description` varchar(2000) NOT NULL DEFAULT '' ,
    `publisher` varchar(500) NOT NULL DEFAULT '' ,
    `label` varchar(500) NOT NULL DEFAULT '' ,
    `privately_owned` integer NOT NULL DEFAULT 0 ,
    `private_token` varchar(500),
    `book_password` varchar(500),
    `status` integer NOT NULL DEFAULT 0 ,
    `editor` varchar(50) NOT NULL DEFAULT '' ,
    `doc_count` integer NOT NULL DEFAULT 0 ,
    `comment_status` varchar(20) NOT NULL DEFAULT 'open' ,
    `comment_count` integer NOT NULL DEFAULT 0 ,
    `cover` varchar(1000) NOT NULL DEFAULT '' ,
    `theme` varchar(255) NOT NULL DEFAULT 'default' ,
    `create_time` datetime NOT NULL,
    `history_count` integer NOT NULL DEFAULT 0 ,
    `is_enable_share` integer NOT NULL DEFAULT 0 ,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `modify_time` datetime,
    `version` integer NOT NULL DEFAULT 0 ,
    `is_use_first_document` integer NOT NULL DEFAULT 0 ,
    `auto_save` integer NOT NULL DEFAULT 0 ,
    `print_state` integer NOT NULL DEFAULT 1
);
INSERT INTO "md_books" VALUES(1,'MinDoc演示项目',1,'mindoc',0,0,0,'这是一个MinDoc演示项目，该项目是由系统初始化时自动创建。','','',0,'','',0,'markdown',1,'closed',0,'/static/images/book.jpg','default','2026-12-27 03:51:12.067668124+00:00',0,0,1,'2026-12-27 03:51:12.067669422+00:00',1798343472,0,0,0);
CREATE TABLE `md_comments` (
    `comment_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `floor` integer NOT NULL DEFAULT 0 ,
    `book_id` integer NOT NULL DEFAULT 0 ,
    `document_id` integer NOT NULL DEFAULT 0 ,
    `author` varchar(100) NOT NULL DEFAULT '' ,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `ip_address` varchar(100) NOT NULL DEFAULT '' ,
    `comment_date` datetime NOT NULL,
    `content` varchar(2000) NOT NULL DEFAULT '' ,
    `approved` integer NOT NULL DEFAULT 0 ,
    `user_agent` varchar(500) NOT NULL DEFAULT '' ,
    `parent_id` integer NOT NULL DEFAULT 0 ,
    `agree_count` integer NOT NULL DEFAULT 0 ,
    `against_count` integer NOT NULL DEFAULT 0
);
CREATE TABLE `md_dingtalk_accounts` (
    `member_id` integer NOT NULL DEFAULT -1 ,
    `user_db_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `dingtalk_user_id` varchar(100) NOT NULL DEFAULT ''  UNIQUE,
    `create_time` datetime NOT NULL,
    `create_at` integer NOT NULL DEFAULT 0 ,
    `last_login_time` datetime
);
CREATE TABLE `md_document_history` (
    `history_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `action` varchar(255) NOT NULL DEFAULT '' ,
    `action_name` varchar(255) NOT NULL DEFAULT '' ,
    `document_id` integer NOT NULL DEFAULT 0 ,
    `document_name` varchar(500) NOT NULL DEFAULT '' ,
    `parent_id` integer NOT NULL DEFAULT 0 ,
    `markdown` text,
    `content` text,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `modify_time` datetime NOT NULL,
    `modify_at` integer NOT NULL DEFAULT 0 ,
    `version` integer NOT NULL DEFAULT 0 ,
    `is_open` integer NOT NULL DEFAULT 0
);
CREATE TABLE `md_documents` (
    `document_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `document_name` varchar(500) NOT NULL DEFAULT '' ,
    `identify` varchar(100) DEFAULT 'null' ,
    `book_id` integer NOT NULL DEFAULT 0 ,
    `parent_id` integer NOT NULL DEFAULT 0 ,
    `order_sort` integer NOT NULL DEFAULT 0 ,
    `markdown` text,
    `published_markdown` text,
    `markdown_theme` varchar(50) NOT NULL DEFAULT 'theme__light' ,
    `release` text,
    `content` text,
    `create_time` datetime NOT NULL,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `modify_time` datetime NOT NULL,
    `modify_at` integer NOT NULL DEFAULT 0 ,
    `version` integer NOT NULL DEFAULT 0 ,
    `is_open` integer NOT NULL DEFAULT 0 ,
    `view_count` integer NOT NULL DEFAULT 0 ,
    UNIQUE (`book_id`, `identify`)
);
INSERT INTO "md_documents" VALUES(1,'空白文档','mindoc-1ht7vrgenvcrt',1,0,1,'','','','','','2026-12-27 03:51:12.080503801+00:00',1,'2026-12-27 03:51:12.08050443+00:00',0,1798343472,0,0);
CREATE TABLE `md_itemsets` (
    `item_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `item_name` varchar(500) NOT NULL DEFAULT '' ,
    `item_key` varchar(100) NOT NULL DEFAULT ''  UNIQUE,
    `description` text,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `create_time` datetime NOT NULL,
    `modify_time` datetime,
    `modify_at` integer NOT NULL DEFAULT 0
);
INSERT INTO "md_itemsets" VALUES(1,'默认项目空间','AfKDLnuQ5OZeKs3e','',1,'2026-12-27 03:51:12.143982767+00:00','2026-12-27 03:51:12.143983191+00:00',0);
CREATE TABLE `md_label` (
    `label_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `label_name` varchar(50) NOT NULL DEFAULT ''  UNIQUE,
    `book_number` integer NOT NULL DEFAULT 0
);
CREATE TABLE `md_logs` (
    `log_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `category` varchar(255) NOT NULL DEFAULT 'operate' ,
    `content` text NOT NULL,
    `original_data` text NOT NULL,
    `present_data` text NOT NULL,
    `create_time` datetime NOT NULL,
    `user_agent` varchar(500) NOT NULL DEFAULT '' ,
    `ip_address` varchar(255) NOT NULL DEFAULT ''
);
CREATE TABLE `md_member_token` (
    `token_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `token` varchar(150) NOT NULL DEFAULT '' ,
    `email` varchar(255) NOT NULL DEFAULT '' ,
    `is_valid` bool NOT NULL DEFAULT FALSE ,
    `valid_time` datetime,
    `send_time` datetime NOT NULL
);
CREATE TABLE `md_members` (
    `member_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `account` varchar(100) NOT NULL DEFAULT ''  UNIQUE,
    `real_name` varchar(255) NOT NULL DEFAULT '' ,
    `password` varchar(1000) NOT NULL DEFAULT '' ,
    `auth_method` varchar(50) NOT NULL DEFAULT 'local' ,
    `description` varchar(2000) NOT NULL DEFAULT '' ,
    `email` varchar(100) NOT NULL DEFAULT ''  UNIQUE,
    `phone` varchar(255) DEFAULT 'null' ,
    `avatar` varchar(1000) NOT NULL DEFAULT '' ,
    `role` integer NOT NULL DEFAULT 1 ,
    `status` integer NOT NULL DEFAULT 0 ,
    `create_time` datetime NOT NULL,
    `create_at` integer NOT NULL DEFAULT 0 ,
    `last_login_time` datetime
);
INSERT INTO "md_members" VALUES(1,'admin','','dN--JNaAcNujbYl9bvhXA6eRf91Re34KHVE=$17$47ccb24ef9ebdc436c4ef6b12a320d591f2b159f00b1961fee8ebd21$d94a5ea42831fc146f21563488f511458eb322c6cab601c8216dad59a55af7f6','local','','admin@iminho.me','','/static/images/headimgurl.jpg',0,0,'2026-12-27 03:51:12.061260013+00:00',0,NULL);
CREATE TABLE `md_migrations` (
    `migration_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `name` varchar(500) NOT NULL DEFAULT '' ,
    `statements` text,
    `status` varchar(255) NOT NULL DEFAULT 'update' ,
    `create_time` datetime NOT NULL,
    `version` integer NOT NULL DEFAULT 0  UNIQUE
);
INSERT INTO "md_migrations" VALUES(1,'published-search','','update','2026-12-27 03:51:12.480556011+00:00',202612260001);
CREATE TABLE `md_options` (
    `option_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `option_title` varchar(500) NOT NULL DEFAULT '' ,
    `option_name` varchar(80) NOT NULL DEFAULT ''  UNIQUE,
    `option_value` text,
    `remark` text
);
INSERT INTO "md_options" VALUES(1,'是否启用注册','ENABLED_REGISTER','false','');
INSERT INTO "md_options" VALUES(2,'是否启用文档历史','ENABLE_DOCUMENT_HISTORY','true','');
INSERT INTO "md_options" VALUES(3,'是否启用验证码','ENABLED_CAPTCHA','true','');
INSERT INTO "md_options" VALUES(4,'启用匿名访问','ENABLE_ANONYMOUS','false','');
INSERT INTO "md_options" VALUES(5,'站点名称','SITE_NAME','MinDoc文档管理系统','');
INSERT INTO "md_options" VALUES(6,'站点描述','site_description','MinDoc 是一款针对IT团队开发的简单好用的文档管理系统，可以用来储存日常接口文档，数据库字典，手册说明等文档。内置项目管理，用户管理，权限管理等功能，支持Markdown和富文本两种编辑器，能够满足大部分中小团队的文档管理需求。','');
INSERT INTO "md_options" VALUES(7,'域名备案','site_beian','','');
INSERT INTO "md_options" VALUES(8,'站点语言','language','zh-cn','');
CREATE TABLE `md_relationship` (
    `relationship_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `book_id` integer NOT NULL DEFAULT 0 ,
    `role_id` integer NOT NULL DEFAULT 0 ,
    UNIQUE (`member_id`, `book_id`)
);
INSERT INTO "md_relationship" VALUES(1,1,1,0);
CREATE TABLE `md_t_content_reverse_index` (
    `id` varchar(64) NOT NULL PRIMARY KEY,
    `word` varchar(64) NOT NULL DEFAULT '' ,
    `content_type` integer NOT NULL DEFAULT 0 ,
    `content_id` integer NOT NULL DEFAULT 0 ,
    `word_count` integer NOT NULL DEFAULT 0
);
INSERT INTO "md_t_content_reverse_index" VALUES('94e32aaabc545e1312116e0f25654073','文档',1,1,1);
INSERT INTO "md_t_content_reverse_index" VALUES('33fd0f29deb1f8def9aeb8f661f9673b','空白',1,1,1);
CREATE TABLE `md_team_member` (
    `team_member_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `team_id` integer NOT NULL DEFAULT 0 ,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `role_id` integer NOT NULL DEFAULT 0 ,
    UNIQUE (`team_id`, `member_id`)
);
CREATE TABLE `md_team_relationship` (
    `team_relationship_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `book_id` integer NOT NULL DEFAULT 0 ,
    `team_id` integer NOT NULL DEFAULT 0 ,
    `create_time` datetime NOT NULL,
    UNIQUE (`team_id`, `book_id`)
);
CREATE TABLE `md_teams` (
    `team_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `team_name` varchar(255) NOT NULL DEFAULT '' ,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `is_delete` bool NOT NULL DEFAULT false ,
    `create_time` datetime NOT NULL
);
CREATE TABLE `md_templates` (
    `template_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `template_name` varchar(500) NOT NULL DEFAULT '' ,
    `member_id` integer NOT NULL DEFAULT 0 ,
    `book_id` integer NOT NULL DEFAULT 0 ,
    `is_global` integer NOT NULL DEFAULT 0 ,
    `template_content` text,
    `create_time` datetime NOT NULL,
    `modify_time` datetime NOT NULL,
    `modify_at` integer NOT NULL DEFAULT 0 ,
    `version` integer NOT NULL DEFAULT 0
);
CREATE TABLE `md_workweixin_accounts` (
    `member_id` integer NOT NULL DEFAULT -1 ,
    `user_db_id` integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    `workweixin_user_id` varchar(100) NOT NULL DEFAULT ''  UNIQUE,
    `create_time` datetime NOT NULL,
    `create_at` integer NOT NULL DEFAULT 0 ,
    `last_login_time` datetime
);
CREATE INDEX `md_members_role` ON `md_members` (`role`);
CREATE INDEX `md_documents_identify` ON `md_documents` (`identify`);
CREATE INDEX `md_documents_book_id` ON `md_documents` (`book_id`);
CREATE INDEX `md_documents_parent_id` ON `md_documents` (`parent_id`);
CREATE INDEX `md_documents_order_sort` ON `md_documents` (`order_sort`);
CREATE INDEX `md_member_token_token` ON `md_member_token` (`token`);
CREATE INDEX `md_document_history_document_id` ON `md_document_history` (`document_id`);
CREATE INDEX `md_document_history_parent_id` ON `md_document_history` (`parent_id`);
CREATE INDEX `md_blogs_member_id` ON `md_blogs` (`member_id`);
CREATE INDEX `md_templates_member_id` ON `md_templates` (`member_id`);
CREATE INDEX `md_templates_book_id` ON `md_templates` (`book_id`);
CREATE INDEX `md_workweixin_accounts_member_id` ON `md_workweixin_accounts` (`member_id`);
CREATE INDEX `md_dingtalk_accounts_member_id` ON `md_dingtalk_accounts` (`member_id`);
CREATE INDEX `md_t_content_reverse_index_word` ON `md_t_content_reverse_index` (`word`);
DELETE FROM "sqlite_sequence";
INSERT INTO "sqlite_sequence" VALUES('md_members',1);
INSERT INTO "sqlite_sequence" VALUES('md_books',1);
INSERT INTO "sqlite_sequence" VALUES('md_relationship',1);
INSERT INTO "sqlite_sequence" VALUES('md_documents',1);
INSERT INTO "sqlite_sequence" VALUES('md_options',8);
INSERT INTO "sqlite_sequence" VALUES('md_itemsets',1);
INSERT INTO "sqlite_sequence" VALUES('md_migrations',1);
COMMIT;
