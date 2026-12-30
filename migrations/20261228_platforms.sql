SELECT pg_advisory_xact_lock(20261228);
CREATE TABLE IF NOT EXISTS project_platforms (
 id bigserial PRIMARY KEY, project_id bigint NOT NULL REFERENCES i18n_projects(id) ON DELETE CASCADE,
 name varchar(100) NOT NULL, code varchar(100) NOT NULL, description text NOT NULL DEFAULT '',
 sort integer NOT NULL DEFAULT 0, enabled boolean NOT NULL DEFAULT true, is_default boolean NOT NULL DEFAULT false,
 created_at timestamptz DEFAULT now(), updated_at timestamptz DEFAULT now(),
 UNIQUE(project_id,code), UNIQUE(project_id,id)
);
CREATE UNIQUE INDEX IF NOT EXISTS platform_default ON project_platforms(project_id) WHERE is_default;
INSERT INTO project_platforms(project_id,name,code,is_default)
 SELECT id,'默认端','default',true FROM i18n_projects p WHERE NOT EXISTS
 (SELECT FROM project_platforms a WHERE a.project_id=p.id AND a.is_default);
CREATE UNIQUE INDEX IF NOT EXISTS term_project_identity ON terms(project_id,id);
CREATE TABLE IF NOT EXISTS term_platforms (
 project_id bigint NOT NULL, term_id bigint NOT NULL, platform_id bigint NOT NULL,
 module varchar(100) NOT NULL DEFAULT '', key varchar(255) NOT NULL DEFAULT '',
 created_at timestamptz DEFAULT now(), updated_at timestamptz DEFAULT now(),
 PRIMARY KEY(term_id,platform_id),
 FOREIGN KEY(project_id,term_id) REFERENCES terms(project_id,id) ON DELETE CASCADE,
 FOREIGN KEY(project_id,platform_id) REFERENCES project_platforms(project_id,id)
);
CREATE UNIQUE INDEX IF NOT EXISTS platform_key ON term_platforms(platform_id,module,key) WHERE key <> '';
CREATE INDEX IF NOT EXISTS platform_terms ON term_platforms(platform_id);
INSERT INTO term_platforms(project_id,term_id,platform_id,module,key)
 SELECT t.project_id,t.id,p.id,coalesce(t.module,''),coalesce(t.key,'') FROM terms t
 JOIN project_platforms p ON p.project_id=t.project_id AND p.is_default
 WHERE NOT EXISTS (SELECT FROM term_platforms l WHERE l.term_id=t.id);
ALTER TABLE terms DROP CONSTRAINT IF EXISTS idx_project_module_key;
DROP INDEX IF EXISTS idx_project_module_key;
ALTER TABLE locale_releases ADD COLUMN IF NOT EXISTS platform_id bigint;
UPDATE locale_releases r SET platform_id=p.id FROM project_platforms p
 WHERE r.platform_id IS NULL AND r.project_id=p.project_id AND p.is_default;
ALTER TABLE locale_releases ALTER COLUMN platform_id SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS platform_version ON locale_releases(platform_id,version);
ALTER TABLE locale_releases DROP CONSTRAINT IF EXISTS idx_locale_release_version;
DROP INDEX IF EXISTS idx_locale_release_version;
DO $$
BEGIN
 IF NOT EXISTS (SELECT FROM pg_constraint WHERE conrelid = 'locale_releases'::regclass AND conname='release_platform_owner') THEN
  ALTER TABLE locale_releases ADD CONSTRAINT release_platform_owner
   FOREIGN KEY (project_id, platform_id) REFERENCES project_platforms(project_id, id);
 END IF;
END $$;
