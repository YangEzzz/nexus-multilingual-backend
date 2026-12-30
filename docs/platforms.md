# 项目端管理与发布迁移

## 升级

旧版服务写入时不会维护端关联，因此应安排维护窗口，暂停所有实例的写入和语言文件发布。确认目标库，备份整个数据库并在独立库验证能恢复。以下命令从后端仓库根目录执行。使用受保护的 PostgreSQL 连接配置，例如通过 PGSERVICE 和 .pgpass 指定目标，不要在仓库里保存口令。

```sh
psql -X -v ON_ERROR_STOP=1 -c 'SELECT current_database(), current_user, count(*) FROM terms'
pg_dump -Fc -f nexus-before-platforms.dump
pg_restore --list nexus-before-platforms.dump
psql -X -v ON_ERROR_STOP=1 --single-transaction -f migrations/20261228_platforms.sql
```

SQL 适用于已具备 terms、i18n_projects、locale_releases 和 locale_release_files 的 Nexus 库。空库用配置好目标连接的新版后端运行 `AUTO_MIGRATE=true go run .`，服务先创建基础表，再在同一事务执行嵌入的 SQL。现有配置加载器优先读取 .env-production，运行前必须核对实际连接。日常启动保持 AUTO_MIGRATE=false。不要在迁移期间同时启动旧服务。

每个旧项目获得一个默认端。仅从没有任何关联的历史词条回填 module 和 key。重复迁移不会把拆分出的词条重新关联到默认端。历史发布行只补 platform_id，版本、快照、文件内容和 SHA256 不变。词条 ID、翻译及历史日志不变。旧 terms.module、terms.key 保留为最小端 ID 对应的兼容缓存。所有技术配置写入 term_platforms，空 Key 存为空字符串，部分唯一索引排除它。跨项目组合由复合外键阻止。未指定端时，单端项目自动解析唯一端。

上线前运行以下检查。前两项应为零，最后一项用于比对备份前的总数。核对原公开 URL 和 ETag 后再恢复写入。

```sql
SELECT count(*) FROM terms t WHERE NOT EXISTS
 (SELECT 1 FROM term_platforms r WHERE r.term_id=t.id AND r.project_id=t.project_id);
SELECT count(*) FROM i18n_projects p WHERE NOT EXISTS
 (SELECT 1 FROM project_platforms a WHERE a.project_id=p.id AND a.is_default);
SELECT (SELECT count(*) FROM terms), (SELECT count(*) FROM translations),
 (SELECT count(*) FROM history_logs), (SELECT count(*) FROM locale_release_files);
```

## 回滚

SQL 出错时单事务回滚，修正错误后再运行。已提交后若需回退，停止写入并另存当前库备份。在独立空库恢复升级前备份，例如 `pg_restore --exit-on-error --single-transaction -d nexus_restore nexus-before-platforms.dump`。核对记录总数及公开文件后让旧版服务连接恢复库，保留升级库供比对。新产生的跨端同名 Key、独立版本序号和共享关系不能无损还原到旧表。若已恢复写入，需先核对与补偿增量数据，避免直接切换造成丢失。不要在原库删除新表或强行重建旧唯一索引。

## 接口

项目接口以 `/api/v1/projects/:id` 为前缀，沿用登录、CSRF、角色与响应封装。

- `GET /platforms` 返回按 sort、id 排序的端及关联数 count。首次创建项目自动生成默认端。
- `POST /platforms` 传 name、code、description、sort、enabled。编辑传 id 和完整配置。删除使用 `?delete=true` 并传 id。默认端、有发布历史的端仅可停用。停用保留公开访问，禁止新增关联、导入和发布。
- `GET /terms` 支持 platform_id、missing_key=true。返回 platforms 数组和当前展示的 platform_id。全部端查询按词条计数。新增与批量新增传 platforms 数组，元素包含 platform_id、module、key。普通编辑和批量编辑传当前展示的 platform_id 和该端的 module、key。
- `POST /terms/platforms` 使用原 scope。edit 传完整 links，split 传需拆出的端 ids。两者可带列表原样返回的 previous 进行并发校验。add 和 remove 传目标 platform_id，add 可传 source 端 ID 复用配置。批量加减可先传 preview=true 试执行并回滚，返回 success、skipped、failed、reasons，正式提交时重新校验。
- `POST /terms/import-json` 传 platform_id、language_code、items 或 data。preview=true 预览共享修改数 shared 与涉及端 affected。默认跳过共享修改，shared=split 拆分后更新。相同原文不会触发合并。Excel 沿用批量新增，已有 Key 按新增冲突处理。
- `POST /terms/export/preview` 返回 count 与 missing。json、excel、copy 及预览均在 scope.filter.platform_id 指定目标，显式勾选也适用。缺少 Key 的关联会跳过。
- `GET /locale-release` 和 `POST /locale-release/publish` 从查询参数 platform_id 确定端。旧公开地址 `/api/v1/public/locales/:projectCode/:languageCode.json` 始终读取默认端，其他端附加 `?platform_id=数字ID`。反向代理和 CDN 的缓存键必须包含查询参数。端标识改名不影响链接。拆分和词条状态变更不会更新公开文件。手动发布基于本端上一版合并，仍有关联但尚未重新发布的 Key 保留旧值，已移除或改名的旧 Key 在下次发布时移除。

## 验证

常规检查为 `go test ./...`、`go vet ./...`、`go build ./...`。设置 NEXUS_TEST_DSN 后执行 `go test -count=1 ./internal/repository ./internal/api/routes -run TestPlatform` 可运行 PostgreSQL 集成测试。测试限制 search_path 为 pg_temp 和 pg_catalog，在事务内创建临时表及模拟数据，结束时回滚，不读取业务行。
